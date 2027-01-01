package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

	"dockhand/internal/docker"
)

func sampleInspect(running bool) container.InspectResponse {
	state := container.StateExited
	if running {
		state = container.StateRunning
	}
	return container.InspectResponse{
		ID:      "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Name:    "/web",
		Image:   "sha256:abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		Created: "2026-01-02T03:04:05Z",
		State:   &container.State{Status: state, Running: running},
		Config: &container.Config{
			Image: "nginx:latest",
			Tty:   true,
			Env:   []string{"A=1", "B=2", "C=3"},
		},
		Mounts: []container.MountPoint{
			{Type: "volume", Name: "webdata", Source: "/var/lib/docker/volumes/webdata/_data", Destination: "/data"},
		},
		NetworkSettings: &container.NetworkSettings{
			Ports: network.PortMap{
				network.MustParsePort("80/tcp"): {{HostPort: "8080"}},
			},
		},
	}
}

const execContainerID = "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func quietLogsEngine() *fakeEngine {
	return detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("")), nil
	})
}

func detailEngine(logs func(ctx context.Context, id string, opts docker.LogOptions) (io.ReadCloser, error)) *fakeEngine {
	return &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{ID: "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Names: []string{"/web"}, Image: "nginx:latest", State: container.StateRunning, Status: "Up 2 hours"}}, nil
		},
		inspect: func(context.Context, string) (container.InspectResponse, error) { return sampleInspect(true), nil },
		logs:    logs,
	}
}

// newDetailApp builds an App whose background jobs and UI posts are queued
// behind a mutex (threadedScheduler) and returns a pumper that runs them on the
// test goroutine. The Stats tab starts a real ticker goroutine; queuing
// posts instead of running them inline keeps that ticker from writing app state
// concurrently with the test, and markClosed stops it at cleanup.
func newDetailApp(t *testing.T, engine *fakeEngine) (*App, *ui.Tester, *pumper) {
	t.Helper()
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	t.Cleanup(a.markClosed)
	return a, tt, newPumper(sched)
}

func openDetail(t *testing.T, a *App, tt *ui.Tester, p *pumper) {
	t.Helper()
	a.RefreshContainers()
	p.until(t, "containers loaded", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()
	click(t, tt, "web")
	p.until(t, "detail loaded", func() bool {
		return a.detail.InspectState.Get() != LoadLoading
	})
	tt.Frame()
	if a.Page() != pageDetail {
		t.Fatalf("page = %q, want detail; texts: %v", a.Page(), tt.Texts())
	}
}

func openLogs(t *testing.T, a *App, tt *ui.Tester, p *pumper) {
	t.Helper()
	click(t, tt, "Logs")
	p.until(t, "logs loaded", func() bool { return a.detail.LogsState.Get() == LoadLoaded || a.detail.LogsState.Get() == LoadError })
	tt.Frame()
}

func TestDetailShowsInspectSummaryAndLogs(t *testing.T) {
	var gotOpts docker.LogOptions
	var gotID string
	engine := detailEngine(func(_ context.Context, id string, opts docker.LogOptions) (io.ReadCloser, error) {
		gotID, gotOpts = id, opts
		return io.NopCloser(strings.NewReader("line one\nline two\n")), nil
	})
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)

	if a.detail.Tab.Get() != tabOverview || a.detail.LogsState.Get() != LoadIdle || a.detail.stats.cancel != nil || a.detail.shell.cancel != nil {
		t.Fatal("Overview started hidden tab work")
	}
	for _, want := range []string{
		"Back", "web", "Inspect", "ID",
		"c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"Image", "nginx:latest", "Created", "2026-01-02 03:04:05 UTC",
		"State", "running", "Uptime", "Ports", "8080->80/tcp",
		"Environment", "3 variables", "Mounts", "volume webdata → /data",
		"Overview", "Logs", "Stats", "Shell",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	openLogs(t, a, tt, p)
	if tt.HasText("Inspect") {
		t.Fatal("Overview still mounted on Logs")
	}
	if gotID != "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("Logs id = %q", gotID)
	}
	if !gotOpts.Follow || gotOpts.Stdout || gotOpts.Stderr || gotOpts.Tail != defaultLogTail {
		t.Fatalf("Logs opts = %+v", gotOpts)
	}
	for _, want := range []string{
		"Logs", "line one", "line two", "Stop following", "Reload logs",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Back returns to the list and reloads it.
	click(t, tt, "Back")
	p.until(t, "containers reloaded", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()
	if a.Page() != pageContainers || !tt.HasText("2 containers") && !tt.HasText("1 container") {
		t.Fatalf("after Back: page=%q texts=%v", a.Page(), tt.Texts())
	}
	if !tt.HasText("nginx:latest") {
		t.Fatalf("container list not restored: %v", tt.Texts())
	}
}

func TestDetailLogsEmpty(t *testing.T) {
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("")), nil
	})
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	openLogs(t, a, tt, p)
	if !tt.HasText("No logs to show.") {
		t.Fatalf("empty logs state: %v", tt.Texts())
	}
	if a.detail.LogsState.Get() != LoadLoaded {
		t.Fatalf("logs state = %v", a.detail.LogsState.Get())
	}
	click(t, tt, "Stop following")
	click(t, tt, "Overview")
	click(t, tt, "Logs")
	if !tt.HasText("No logs to show.") || !tt.HasText("Follow") {
		t.Fatalf("paused empty logs: %v", tt.Texts())
	}
}

// TestDetailLogsNilStreamDoesNotPanic is the regression test for the
// contract-violating (nil, nil) from Engine.Logs: it must be treated as an
// empty stream rather than panicking bufio.NewScanner.
func TestDetailLogsNilStreamDoesNotPanic(t *testing.T) {
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return nil, nil
	})
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	openLogs(t, a, tt, p)
	if a.detail.LogsState.Get() != LoadLoaded {
		t.Fatalf("logs state = %v, want LoadLoaded", a.detail.LogsState.Get())
	}
	if !tt.HasText("No logs to show.") {
		t.Fatalf("empty logs state not shown: %v", tt.Texts())
	}
}

func TestDetailLogsErrorAndRetry(t *testing.T) {
	fail := true
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		if fail {
			return nil, &docker.Error{Op: "Logs", Kind: docker.KindConflict, Host: "unix:///var/run/docker.sock", Message: "Docker refused the request: container is not running"}
		}
		return io.NopCloser(strings.NewReader("recovered line\n")), nil
	})
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	openLogs(t, a, tt, p)
	if !tt.HasText("Docker refused the request: container is not running") || !tt.HasText("Retry logs") {
		t.Fatalf("logs error not shown: %v", tt.Texts())
	}
	if !tt.HasText("web") || a.detail.InspectState.Get() != LoadLoaded || a.detail.Inspect.Get().Config.Image != "nginx:latest" {
		t.Fatalf("logs error lost the container details: %v", tt.Texts())
	}
	fail = false
	click(t, tt, "Retry logs")
	p.until(t, "logs reloaded", func() bool { return a.detail.LogsState.Get() == LoadLoaded })
	tt.Frame()
	if !tt.HasText("recovered line") || tt.HasText("Retry logs") {
		t.Fatalf("after Retry logs: %v", tt.Texts())
	}
	click(t, tt, "Overview")
	if !tt.HasText("nginx:latest") {
		t.Fatal("inspect summary missing after log retry")
	}
}

func TestDetailInspectUnreachableAndRetry(t *testing.T) {
	const host = "unix:///tmp/dockhand-detail.sock"
	fail := true
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("log line\n")), nil
	})
	engine.host = host
	engine.inspect = func(context.Context, string) (container.InspectResponse, error) {
		if fail {
			return container.InspectResponse{}, &docker.Error{Op: "Inspect", Kind: docker.KindUnavailable, Host: host, Message: "Cannot reach the Docker daemon at " + host + ".", Err: errors.New("no such file")}
		}
		return sampleInspect(true), nil
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	for _, want := range []string{"Docker daemon unreachable", "Daemon endpoint: " + host, "Socket: /tmp/dockhand-detail.sock", "Retry"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	fail = false
	click(t, tt, "Retry")
	p.until(t, "detail reloaded", func() bool {
		return a.detail.InspectState.Get() == LoadLoaded && a.detail.LogsState.Get() != LoadLoading
	})
	tt.Frame()
	for _, want := range []string{"nginx:latest", "3 variables", "Connected"} {
		if !tt.HasText(want) {
			t.Errorf("after retry missing %q; texts: %v", want, tt.Texts())
		}
	}
	openLogs(t, a, tt, p)
	if !tt.HasText("log line") {
		t.Fatal("missing log after retry")
	}
}

func TestDetailActionStopRefreshesInspect(t *testing.T) {
	var mu sync.Mutex
	running := true
	var stopped string
	inspectCalls := 0
	logCalls := 0
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		logCalls++
		return io.NopCloser(strings.NewReader("log line\n")), nil
	})
	engine.inspect = func(context.Context, string) (container.InspectResponse, error) {
		mu.Lock()
		defer mu.Unlock()
		inspectCalls++
		return sampleInspect(running), nil
	}
	engine.stop = func(_ context.Context, id string, _ *int) error {
		stopped = id
		mu.Lock()
		running = false
		mu.Unlock()
		return nil
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	openLogs(t, a, tt, p)
	beforeLogs := logCalls
	click(t, tt, "Stop")
	p.until(t, "detail refreshed", func() bool {
		return a.notice.Get().text != "" && a.detail.InspectState.Get() == LoadLoaded && a.detail.LogsState.Get() != LoadLoading
	})
	tt.Frame()
	if stopped != "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("Stop id = %q", stopped)
	}
	if a.notice.Get().text != "Stopped web." || !tt.HasText("Stopped web.") {
		t.Fatalf("notice = %q texts=%v", a.notice.Get().text, tt.Texts())
	}
	if inspectCalls < 2 || logCalls <= beforeLogs {
		t.Fatalf("detail not refreshed: inspectCalls=%d logCalls=%d->%d", inspectCalls, beforeLogs, logCalls)
	}
	if !tt.HasText("Start") || tt.HasText("Restart") {
		t.Fatalf("stopped detail should offer Start only: %v", tt.Texts())
	}
	if a.page.Get() != pageDetail {
		t.Fatalf("page = %q after detail action", a.page.Get())
	}
}

// TestDetailLogsStreamAndStopFollowing streams lines through a pipe with
// background jobs running on their own goroutines.
func TestDetailLogsStreamAndStopFollowing(t *testing.T) {
	pr, pw := io.Pipe()
	var mu sync.Mutex
	logCalls := 0
	var followOpts []docker.LogOptions
	engine := detailEngine(func(_ context.Context, _ string, opts docker.LogOptions) (io.ReadCloser, error) {
		mu.Lock()
		defer mu.Unlock()
		logCalls++
		followOpts = append(followOpts, opts)
		if logCalls == 1 {
			return pr, nil
		}
		return io.NopCloser(strings.NewReader("fresh line\n")), nil
	})
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	t.Cleanup(a.markClosed)
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()

	a.RefreshContainers()
	if sched.jobCount() != 1 {
		t.Fatalf("jobs after refresh = %d", sched.jobCount())
	}
	sched.runJob(0)
	sched.waitFor(t, "containers loaded", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()

	if err := tt.Click("web"); err != nil {
		t.Fatalf("click web: %v", err)
	}
	tt.Frame()
	// Select Logs before inspect completes. It must wait for the TTY setting.
	click(t, tt, "Logs")
	if sched.jobCount() != 2 {
		t.Fatal("logs started before inspect")
	}
	sched.runJob(1)
	sched.waitFor(t, "inspect loaded", func() bool { return a.detail.InspectState.Get() == LoadLoaded })
	if sched.jobCount() != 3 {
		t.Fatalf("jobs after inspect = %d, want 3 (list, inspect, logs)", sched.jobCount())
	}
	sched.runJob(2)
	tt.Frame()
	if !tt.HasText("Loading logs…") {
		t.Fatalf("expected loading logs text, got %v", tt.Texts())
	}

	if _, err := pw.Write([]byte("first line\n")); err != nil {
		t.Fatalf("write first line: %v", err)
	}
	sched.waitFor(t, "first line", func() bool { return len(a.detail.Logs.Get()) == 1 && a.detail.LogsState.Get() == LoadLoaded })
	tt.Frame()
	if !tt.HasText("first line") || tt.HasText("Loading logs…") {
		t.Fatalf("first line not rendered: %v", tt.Texts())
	}

	if _, err := pw.Write([]byte("second line\n")); err != nil {
		t.Fatalf("write second line: %v", err)
	}
	sched.waitFor(t, "second line", func() bool { return len(a.detail.Logs.Get()) == 2 })
	tt.Frame()
	if !tt.HasText("second line") || !tt.HasText("first line") {
		t.Fatalf("streamed lines not rendered: %v", tt.Texts())
	}

	// Stop following keeps the lines and switches the control to Follow.
	click(t, tt, "Stop following")
	if a.detail.LogsFollow.Get() || !tt.HasText("Follow") || tt.HasText("Stop following") {
		t.Fatalf("stop following: follow=%v texts=%v", a.detail.LogsFollow.Get(), tt.Texts())
	}
	if !tt.HasText("first line") || !tt.HasText("second line") {
		t.Fatalf("lines lost after stop following: %v", tt.Texts())
	}
	if a.detail.LogsStreaming.Get() {
		t.Fatal("still streaming after Stop following")
	}

	// Follow re-opens the stream with the current tail.
	click(t, tt, "Follow")
	if !a.detail.LogsFollow.Get() || !tt.HasText("Stop following") {
		t.Fatalf("follow did not restart: follow=%v texts=%v", a.detail.LogsFollow.Get(), tt.Texts())
	}
	sched.runJob(3)
	sched.waitFor(t, "fresh line", func() bool { return len(a.detail.Logs.Get()) == 1 && a.detail.Logs.Get()[0] == "fresh line" })
	tt.Frame()
	if !tt.HasText("fresh line") || tt.HasText("first line") {
		t.Fatalf("reloaded logs not rendered: %v", tt.Texts())
	}
	mu.Lock()
	defer mu.Unlock()
	if len(followOpts) != 2 || !followOpts[0].Follow || !followOpts[1].Follow || followOpts[0].Tail != "200" {
		t.Fatalf("log options = %+v", followOpts)
	}
	_ = pw.Close()
}

func TestLogsStopAndResumeAcrossTabs(t *testing.T) {
	type request struct {
		ctx  context.Context
		opts docker.LogOptions
	}
	requests := make(chan request, 3)
	engine := detailEngine(func(ctx context.Context, _ string, opts docker.LogOptions) (io.ReadCloser, error) {
		requests <- request{ctx, opts}
		if opts.Follow {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return io.NopCloser(strings.NewReader("snapshot\n")), nil
	})
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	a.detail.LogsTail.Set("500")
	for range 2 {
		click(t, tt, "Logs")
		p.until(t, "following logs", func() bool { return len(requests) > 0 })
		req := <-requests
		if !req.opts.Follow || req.opts.Tail != "500" || !a.detail.LogsStreaming.Get() {
			t.Fatalf("logs request = %+v", req.opts)
		}
		click(t, tt, "Overview")
		if req.ctx.Err() == nil || a.detail.LogsStreaming.Get() || tt.HasText("Stop following") {
			t.Fatal("logs still active on Overview")
		}
	}
	a.detail.LogsFollow.Set(false)
	openLogs(t, a, tt, p)
	if !tt.HasText("snapshot") || len(requests) != 1 || (<-requests).opts.Follow {
		t.Fatal("expected a single paused snapshot")
	}
	click(t, tt, "Overview")
	click(t, tt, "Logs")
	if !tt.HasText("snapshot") || !tt.HasText("Follow") || a.detail.LogsStreaming.Get() {
		t.Fatal("lost paused snapshot on re-entry")
	}
}

func TestDetailLogsTailOption(t *testing.T) {
	var tailSeen string
	engine := detailEngine(func(_ context.Context, _ string, opts docker.LogOptions) (io.ReadCloser, error) {
		tailSeen = opts.Tail
		return io.NopCloser(strings.NewReader("x\n")), nil
	})
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	openLogs(t, a, tt, p)
	if tailSeen != "200" {
		t.Fatalf("default tail = %q", tailSeen)
	}
	click(t, tt, "Log options")
	click(t, tt, "200")
	if !tt.HasText("500") {
		t.Fatalf("tail select popup did not open; texts: %v", tt.Texts())
	}
	click(t, tt, "500")
	p.until(t, "logs reloaded", func() bool { return a.detail.LogsState.Get() == LoadLoaded })
	if a.detail.LogsTail.Get() != "500" || tailSeen != "500" {
		t.Fatalf("tail = %q, seen = %q; texts: %v", a.detail.LogsTail.Get(), tailSeen, tt.Texts())
	}
}

func TestDetailRemoveFailureKeepsError(t *testing.T) {
	engine := quietLogsEngine()
	engine.remove = func(context.Context, string, docker.RemoveOptions) error {
		return &docker.Error{Op: "Remove", Kind: docker.KindConflict, Message: "removal refused"}
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	p.until(t, "removal finished", func() bool { return len(a.pending.Get()) == 0 })
	tt.Frame()
	if a.Page() != pageDetail || !a.notice.Get().err || !tt.HasText("Could not remove web: removal refused") || !tt.HasText("Inspect") {
		t.Fatalf("failed removal: page=%q texts=%v", a.Page(), tt.Texts())
	}
}

func TestDetailRemoveNotFoundHidesActions(t *testing.T) {
	engine := quietLogsEngine()
	engine.remove = func(context.Context, string, docker.RemoveOptions) error {
		return &docker.Error{Op: "Remove", Kind: docker.KindNotFound, Message: "gone externally"}
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	p.until(t, "removal finished", func() bool { return len(a.pending.Get()) == 0 })
	tt.Frame()
	tt.Frame()
	if a.Page() != pageDetail || !a.notice.Get().err || !tt.HasText("Could not remove web: gone externally") {
		t.Fatalf("missing removal error: page=%q texts=%v", a.Page(), tt.Texts())
	}
	if a.detail.InspectState.Get() != LoadError || a.detail.InspectErrKind.Get() != docker.KindNotFound || !tt.HasText("Could not inspect container") {
		t.Errorf("expected not-found detail, got %v", tt.Texts())
	}
	for _, action := range []string{"Start", "Stop", "Restart", "Remove"} {
		if _, ok := tt.Find(action); ok {
			t.Errorf("%s still visible for a missing container", action)
		}
	}
}

// TestDetailRemoveReturnsToList is the regression test for removing the
// container that is open in the detail view: it must return to the list
// instead of re-inspecting a deleted container and stranding the user on a
// not-found error.
func TestDetailRemoveReturnsToList(t *testing.T) {
	removed := false
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("log line\n")), nil
	})
	engine.remove = func(_ context.Context, id string, _ docker.RemoveOptions) error {
		removed = true
		return nil
	}
	engine.inspect = func(context.Context, string) (container.InspectResponse, error) {
		if removed {
			return container.InspectResponse{}, &docker.Error{Op: "Inspect", Kind: docker.KindNotFound, Host: "unix:///var/run/docker.sock", Message: "No such container: web"}
		}
		return sampleInspect(true), nil
	}
	engine.list = func(context.Context, bool) ([]container.Summary, error) {
		if removed {
			return nil, nil
		}
		return []container.Summary{{ID: "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Names: []string{"/web"}, Image: "nginx:latest", State: container.StateRunning, Status: "Up 2 hours"}}, nil
	}

	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)

	click(t, tt, "Remove")
	if a.confirm.Get() == nil {
		t.Fatal("Remove did not open a confirmation")
	}
	click(t, tt, "Remove") // confirm the removal
	p.until(t, "removed and returned to list", func() bool {
		return a.page.Get() == pageContainers && a.ContainersState() == LoadLoaded
	})
	tt.Frame()

	if !removed {
		t.Fatal("Remove was not called")
	}
	if a.page.Get() != pageContainers {
		t.Fatalf("page = %q after removing the open container, want containers; texts: %v", a.page.Get(), tt.Texts())
	}
	if tt.HasText("Could not inspect container") {
		t.Fatalf("stranded on a broken detail page after removal: %v", tt.Texts())
	}
}
