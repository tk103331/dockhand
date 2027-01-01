package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/registry"

	"dockhand/internal/docker"
)

// A completed task from the old daemon must not overwrite the UI after the
// user switches connections, and queued work must not reach the old engine.
func TestSwitchDaemonDiscardsPreviousTasksAndResetsActions(t *testing.T) {
	sched := &manualScheduler{}
	rows := viewTestContainers()
	var oldRemoved, oldConnected bool
	oldEngine := &fakeEngine{
		host: "unix:///old.sock",
		remove: func(context.Context, string, docker.RemoveOptions) error {
			oldRemoved = true
			return nil
		},
		netConnect: func(context.Context, string, string) error {
			oldConnected = true
			return nil
		},
	}
	newEngine := &fakeEngine{host: "unix:///new.sock"}
	opts := Options{
		Engine:    oldEngine,
		Version:   "0.1.0",
		RuntimeOS: "darwin",
		Async:     sched.async,
		Post:      sched.post,
		NewEngine: func(host string) docker.Engine {
			if host != newEngine.host {
				t.Errorf("new engine host = %q", host)
			}
			return newEngine
		},
	}
	a := New(opts)
	t.Cleanup(a.markClosed)

	// Start a batch remove and let the engine work finish, leaving its UI
	// update queued on the old connection.
	a.containers.Set(rows)
	a.selectedContainers.Set(map[string]bool{rows[0].ID: true})
	a.runBatch(pageContainers, actionRemove, []string{rows[0].ID})
	if len(sched.jobs) != 1 || !a.bulkBusy.Get() {
		t.Fatalf("batch job not queued: jobs=%d busy=%v", len(sched.jobs), a.bulkBusy.Get())
	}
	sched.runJob(0)
	if !oldRemoved || len(sched.posts) != 1 {
		t.Fatalf("old batch did not queue its update: removed=%v posts=%d", oldRemoved, len(sched.posts))
	}
	oldPost := sched.posts[0]
	sched.posts = nil

	// Queue a network connect that has not run yet.
	a.netConnectTarget.Set("web")
	jobBeforeConnect := len(sched.jobs)
	a.connectToNetwork("net-1")
	if len(sched.jobs) != jobBeforeConnect+1 || !a.netConnectBusy.Get() {
		t.Fatalf("network connect not queued: jobs=%d busy=%v", len(sched.jobs), a.netConnectBusy.Get())
	}
	oldConnectJob := sched.jobs[jobBeforeConnect]

	a.switchHost("unix:///new.sock")

	if a.engine != newEngine {
		t.Fatal("engine was not replaced")
	}
	if !strings.Contains(a.notice.Get().text, "unix:///new.sock") {
		t.Fatalf("notice was not reset for the new daemon: %+v", a.notice.Get())
	}
	if a.bulkBusy.Get() || a.netConnectBusy.Get() || a.netConnectTarget.Get() != "" {
		t.Fatalf("old actions remain active: bulk=%v netBusy=%v target=%q",
			a.bulkBusy.Get(), a.netConnectBusy.Get(), a.netConnectTarget.Get())
	}
	if len(a.selectedContainers.Get()) != 0 || len(a.pending.Get()) != 0 {
		t.Fatalf("old selection or pending state leaked: selected=%v pending=%v",
			a.selectedContainers.Get(), a.pending.Get())
	}

	switchedNotice := a.notice.Get()
	jobsAfterSwitch := len(sched.jobs)
	postsAfterSwitch := len(sched.posts)

	oldPost()
	if len(sched.jobs) != jobsAfterSwitch || len(sched.posts) != postsAfterSwitch {
		t.Fatal("old task still scheduled UI work after the switch")
	}
	if a.notice.Get().text != switchedNotice.text {
		t.Fatalf("old task overwrote the new notice: %+v", a.notice.Get())
	}

	oldConnectJob()
	if oldConnected {
		t.Fatal("queued task ran against the old engine after the switch")
	}
	if len(sched.jobs) != jobsAfterSwitch || len(sched.posts) != postsAfterSwitch {
		t.Fatal("canceled queued task scheduled UI work")
	}
}

func TestSwitchDaemonInvalidatesHubSearch(t *testing.T) {
	sched := &manualScheduler{}
	searched := 0
	oldEngine := &fakeEngine{
		host: "unix:///old.sock",
		imageSearch: func(_ context.Context, term string, _ int) ([]registry.SearchResult, error) {
			searched++
			return []registry.SearchResult{{Name: term, IsOfficial: true}}, nil
		},
	}
	opts := Options{
		Engine:    oldEngine,
		Version:   "0.1.0",
		RuntimeOS: "darwin",
		Async:     sched.async,
		Post:      sched.post,
		NewEngine: func(host string) docker.Engine {
			return &fakeEngine{host: host}
		},
	}
	a := New(opts)
	t.Cleanup(a.markClosed)
	a.pullRef.Set("redis")
	a.searchHub()
	if len(sched.jobs) != 1 {
		t.Fatalf("search job not queued: %d", len(sched.jobs))
	}
	oldSearch := sched.jobs[0]

	a.switchHost("unix:///new.sock")
	oldSearch()
	sched.runPosts()
	if searched != 1 {
		t.Fatalf("old engine search calls = %d", searched)
	}
	if a.hubSearch.State.Get() != LoadIdle || len(a.hubSearch.Results.Get()) != 0 || a.hubSearch.Open.Get() {
		t.Fatalf("stale search results reached the new connection: state=%v results=%v open=%v",
			a.hubSearch.State.Get(), a.hubSearch.Results.Get(), a.hubSearch.Open.Get())
	}
}

func TestBatchFailureKeepsFailedSelectionAndShowsDetails(t *testing.T) {
	rows := append(viewTestContainers(), container.Summary{
		ID:     "hidden-container",
		Names:  []string{"/hidden"},
		Image:  "alpine:latest",
		State:  container.StateExited,
		Status: "Exited (0)",
	})
	failID, okID, hiddenID := rows[0].ID, rows[1].ID, rows[2].ID
	engine := &fakeEngine{
		remove: func(_ context.Context, id string, _ docker.RemoveOptions) error {
			if id == failID {
				return errors.New("container is in use")
			}
			return nil
		},
		list: func(context.Context, bool) ([]container.Summary, error) { return rows, nil },
	}
	a := New(syncOpts(engine))
	t.Cleanup(a.markClosed)
	a.page.Set(pageContainers)
	a.containers.Set(rows)
	a.containersState.Set(LoadLoaded)
	a.selectedContainers.Set(map[string]bool{failID: true, okID: true, hiddenID: true})

	a.runBatch(pageContainers, actionRemove, []string{failID, okID})

	sel := a.selectedContainers.Get()
	if !sel[failID] || sel[okID] || !sel[hiddenID] {
		t.Fatalf("selection after partial failure = %v", sel)
	}
	n := a.notice.Get()
	if !n.err {
		t.Fatal("partial failure was not reported as an error")
	}
	wantText := fmt.Sprintf(tr(langEN, "%s · %d succeeded, %d failed"), tr(langEN, actionRemove), 1, 1)
	if n.text != wantText {
		t.Fatalf("notice = %q, want %q", n.text, wantText)
	}
	if !strings.Contains(n.details, "web") || !strings.Contains(n.details, "container is in use") {
		t.Fatalf("failure details = %q", n.details)
	}

	tt := ui.NewTester(a.view, 960, 620)
	tt.Frame()
	click(t, tt, "Details")
	if a.noticeDetails.Get() == nil {
		t.Fatal("details dialog did not open")
	}
	if !tt.HasText("Operation details") || !tt.HasText("container is in use") {
		t.Fatalf("details dialog content missing: %v", tt.Texts())
	}
	click(t, tt, "Copy details")
	if got := tt.Clipboard(); got != n.text+"\n\n"+n.details {
		t.Fatalf("copied details = %q", got)
	}
}

func TestBatchFailureIsTranslated(t *testing.T) {
	rows := viewTestContainers()
	a := New(syncOpts(&fakeEngine{
		remove: func(context.Context, string, docker.RemoveOptions) error { return errors.New("busy") },
		list:   func(context.Context, bool) ([]container.Summary, error) { return rows, nil },
	}))
	t.Cleanup(a.markClosed)
	a.lang.Set(langZH)
	a.containers.Set(rows)
	a.containersState.Set(LoadLoaded)
	a.selectedContainers.Set(map[string]bool{rows[0].ID: true})
	a.runBatch(pageContainers, actionRemove, []string{rows[0].ID})
	n := a.notice.Get()
	if !strings.Contains(n.text, "删除") || !strings.Contains(n.text, "成功 0 项") || !strings.Contains(n.text, "失败 1 项") {
		t.Fatalf("Chinese failure notice = %q", n.text)
	}
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	if !tt.HasExactText("操作详情") && !tt.HasText("详情") {
		t.Fatalf("translated details button missing: %v", tt.Texts())
	}
}

func TestSaveExportPreservesExistingFileOnFailure(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "report.txt")
	if err := os.WriteFile(dst, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertNoExportTemps := func() {
		t.Helper()
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".dockhand-export-") {
				t.Fatalf("temporary export file left behind: %s", e.Name())
			}
		}
	}

	// An interrupted transfer must not truncate the previous file.
	failing := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(errors.New("connection reset")))
	if _, err := saveExport(context.Background(), dst, failing); err == nil {
		t.Fatal("expected the interrupted export to fail")
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "original" {
		t.Fatalf("destination after failed export = %q, %v", got, err)
	}
	assertNoExportTemps()

	// A canceled daemon task must also leave the old file untouched.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := saveExport(ctx, dst, strings.NewReader("new content")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled export err = %v", err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "original" {
		t.Fatalf("destination after canceled export = %q, %v", got, err)
	}
	assertNoExportTemps()

	// Only a complete export replaces the destination.
	n, err := saveExport(context.Background(), dst, strings.NewReader("replacement"))
	if err != nil || n != int64(len("replacement")) {
		t.Fatalf("successful export = %d, %v", n, err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "replacement" {
		t.Fatalf("destination after successful export = %q, %v", got, err)
	}
	assertNoExportTemps()
}

func TestListScrollSurvivesRefreshAndResetsOnFilter(t *testing.T) {
	rows := make([]container.Summary, 40)
	for i := range rows {
		rows[i] = container.Summary{
			ID:     fmt.Sprintf("container-%02d", i),
			Names:  []string{fmt.Sprintf("/service-%02d", i)},
			Image:  "nginx:latest",
			State:  container.StateRunning,
			Status: "Up 2 hours",
		}
	}
	a := New(syncOpts(&fakeEngine{}))
	t.Cleanup(a.markClosed)
	a.containers.Set(rows)
	a.containersState.Set(LoadLoaded)
	tt := ui.NewTester(a.view, 1160, 560)
	tt.Frame()
	tt.Frame()

	scroll := a.listScroll[pageContainers]
	if scroll.MaxY() <= 0 {
		t.Fatalf("container list is not scrollable: maxY=%v", scroll.MaxY())
	}
	scroll.ScrollTo(0, 180)
	tt.Frame()
	tt.Frame()
	before := scroll.Y()
	if before < 100 {
		t.Fatalf("scroll position was not applied: %v", before)
	}

	// Auto-refresh replaces the list with the same rows; the viewport stays.
	refreshed := append([]container.Summary(nil), rows...)
	refreshed[0].Status = "Up 3 hours"
	a.containers.Set(refreshed)
	tt.Frame()
	if got := scroll.Y(); got < before-1 || got > before+1 {
		t.Fatalf("scroll position changed across refresh: %v -> %v", before, got)
	}

	// A new query starts at the first matching row.
	a.containerFilter.Set("service-00")
	tt.Frame()
	if got := scroll.Y(); got != 0 {
		t.Fatalf("scroll position after filter = %v, want 0", got)
	}
}

func TestEventActorActivationOpensResource(t *testing.T) {
	a := New(syncOpts(quietLogsEngine()))
	t.Cleanup(a.markClosed)
	rows := viewTestContainers()
	a.containers.Set(rows)
	a.openEventActor(docker.Event{Type: "container", ActorID: rows[0].ID, ActorName: "web"})
	if a.page.Get() != pageDetail || a.detail.ID.Get() != rows[0].ID {
		t.Fatalf("container event opened page=%v id=%q", a.page.Get(), a.detail.ID.Get())
	}
}
