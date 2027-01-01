package app

import (
	"context"
	"fmt"
	"math"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

func TestStatsClientDeltaCPUAndStoppedGuard(t *testing.T) {
	var n atomic.Int32
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		stats: func(context.Context, string) (docker.StatsSample, error) {
			if n.Add(1) == 1 {
				return docker.StatsSample{
					CPUPercent:     0,
					MemoryUsage:    4096,
					MemoryLimit:    16384,
					CPUTotalUsage:  1000,
					CPUSystemUsage: 10000,
					OnlineCPUs:     2,
					PIDs:           4,
				}, nil
			}
			return docker.StatsSample{
				CPUPercent:     0,
				MemoryUsage:    4096,
				MemoryLimit:    16384,
				CPUTotalUsage:  1500,
				CPUSystemUsage: 12000,
				OnlineCPUs:     2,
				PIDs:           4,
			}, nil
		},
	}
	a := New(syncOpts(engine))
	a.page.Set(pageDetail)
	a.detail = newDetailState()
	a.detail.ID.Set("c1")
	a.detail.Tab.Set(tabStats)
	a.detail.Inspect.Set(sampleInspect(true))
	a.detail.InspectState.Set(LoadLoaded)

	a.tickStats()
	a.tickStats()
	// cpuDelta=500 / sysDelta=2000 * 2 CPUs * 100 = 50%.
	if got := a.detail.stats.Sample.Get().CPUPercent; math.Abs(got-50) > 1e-6 {
		t.Fatalf("client-delta CPUPercent = %v, want 50", got)
	}

	// Stopped container shows a clear message instead of polling fake zeros.
	a.detail.Inspect.Set(sampleInspect(false))
	a.startStatsPoll()
	if a.detail.stats.State.Get() != LoadError || a.detail.stats.Err.Get() != "Start the container to monitor its resource usage." {
		t.Fatalf("stopped stats state = %v err = %q", a.detail.stats.State.Get(), a.detail.stats.Err.Get())
	}
}

func TestFilePreviewResizableSplitAndSelectableText(t *testing.T) {
	a := New(syncOpts(&fakeEngine{host: "unix:///var/run/docker.sock"}))
	a.page.Set(pageDetail)
	a.detail.ID.Set("c1")
	a.detail.Name.Set("web")
	a.detail.Inspect.Set(sampleInspect(true))
	a.detail.InspectState.Set(LoadLoaded)
	a.detail.Tab.Set(tabFiles)
	a.detail.files.State.Set(LoadLoaded)
	a.detail.files.Entries.Set([]fileEntry{{Name: "app.conf", Size: 24}})
	a.detail.files.Selected.Set("/app.conf")
	a.detail.files.PreviewLoad.Set(LoadLoaded)
	a.detail.files.Preview.Set("line one\nline two")

	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	tt.Frame()

	div, ok := tt.AccessByRole(ui.RoleSplitter, "Divider")
	if !ok || div.Offscreen {
		t.Fatalf("missing resizable file preview splitter: ok=%v node=%+v", ok, div)
	}
	before := a.filePreviewPercent.Get()
	from := div.Bounds.Center()
	to := ui.Point{X: from.X - 80, Y: from.Y}
	tt.Drag(from, to)
	tt.Frame()
	if after := a.filePreviewPercent.Get(); after <= before {
		t.Fatalf("dragging splitter left should widen preview pane: before=%v after=%v", before, after)
	}

	// Verify file preview content is present and selectable without copying line numbers.
	line1, ok := tt.Find("line one")
	if !ok {
		t.Fatalf("missing preview text; texts: %v", tt.Texts())
	}
	line2, ok := tt.Find("line two")
	if !ok {
		t.Fatalf("missing second preview line")
	}
	tt.Drag(ui.Point{X: line1.X + 2, Y: line1.Y + line1.H/2}, ui.Point{X: line2.X + line2.W - 2, Y: line2.Y + line2.H/2})
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "line one\nline two" {
		t.Fatalf("copied preview text = %q, want %q", got, "line one\nline two")
	}
}

func TestLogsTextSelectionCopiesLines(t *testing.T) {
	a := New(syncOpts(&fakeEngine{host: "unix:///var/run/docker.sock"}))
	a.page.Set(pageDetail)
	a.detail.ID.Set("c1")
	a.detail.Name.Set("web")
	a.detail.Inspect.Set(sampleInspect(true))
	a.detail.InspectState.Set(LoadLoaded)
	a.detail.Tab.Set(tabLogs)
	a.detail.LogsState.Set(LoadLoaded)
	a.detail.Logs.Set([]string{"hello world", "second log line"})

	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	tt.Frame()

	r1, ok := tt.Find("hello world")
	if !ok {
		t.Fatalf("missing first log line; texts: %v", tt.Texts())
	}
	r2, ok := tt.Find("second log line")
	if !ok {
		t.Fatalf("missing second log line")
	}
	tt.Drag(ui.Point{X: r1.X + 2, Y: r1.Y + r1.H/2}, ui.Point{X: r2.X + r2.W - 2, Y: r2.Y + r2.H/2})
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); got != "hello world\nsecond log line" {
		t.Fatalf("copied log text = %q, want %q", got, "hello world\nsecond log line")
	}
}

func TestTablesSupportRowSelectionHighlight(t *testing.T) {
	a := New(syncOpts(&fakeEngine{host: "unix:///var/run/docker.sock"}))
	a.containers.Set(viewTestContainers())
	a.containersState.Set(LoadLoaded)

	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	tt.Frame()

	cell, ok := tt.Find("postgres:16")
	if !ok {
		t.Fatalf("missing container image cell; texts: %v", tt.Texts())
	}
	tt.ClickAt(cell.Center())
	tt.Frame()
	wantID := viewTestContainers()[1].ID
	if got := a.activeContainerRow.Get(); got != wantID {
		t.Fatalf("activeContainerRow = %q, want %q", got, wantID)
	}
}

func TestSidebarCountsAutoUpdateAcrossResources(t *testing.T) {
	var ctrsCount atomic.Int32
	ctrsCount.Store(2)
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			if ctrsCount.Load() == 2 {
				return viewTestContainers(), nil
			}
			return viewTestContainers()[:1], nil
		},
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			return sampleImages(), nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) {
			return sampleVolumes(), nil
		},
		listNetworks: func(context.Context) ([]network.Summary, error) {
			return sampleNetworks(), nil
		},
		diskUsage: func(context.Context) (docker.DiskUsageSummary, error) {
			return docker.DiskUsageSummary{
				BuildCacheItems: []build.CacheRecord{{ID: "b1"}, {ID: "b2"}, {ID: "b3"}},
			}, nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)

	// One sidebarRefreshTick populates all sidebar badges (including builds on tick 1).
	a.sidebarRefreshTick()
	tt.Frame()
	if len(a.Containers()) != 2 || len(a.Images()) != 2 || len(a.Volumes()) != 2 || len(a.Networks()) != 2 || len(a.builds.Get()) != 3 {
		t.Fatalf("unexpected counts after first sidebar tick: c=%d i=%d v=%d n=%d b=%d",
			len(a.Containers()), len(a.Images()), len(a.Volumes()), len(a.Networks()), len(a.builds.Get()))
	}
	if !tt.HasExactText("3") {
		t.Fatalf("missing builds badge '3' in sidebar; texts: %v", tt.Texts())
	}

	// Next tick picks up container count change automatically.
	ctrsCount.Store(1)
	a.sidebarRefreshTick()
	tt.Frame()
	if len(a.Containers()) != 1 {
		t.Fatalf("containers count did not auto-update: got %d, want 1", len(a.Containers()))
	}

	// Paused auto-refresh stops sidebar count updates.
	a.autoRefresh.Set(false)
	ctrsCount.Store(2)
	a.sidebarRefreshTick()
	if len(a.Containers()) != 1 {
		t.Fatalf("sidebar tick ran while auto-refresh was off: got %d", len(a.Containers()))
	}
}

func TestContainerPreviewKeepsTreeScroll(t *testing.T) {
	a := New(syncOpts(nil))
	t.Cleanup(a.markClosed)
	f := &a.detail.files
	entries := make([]fileEntry, 100)
	for i := range entries {
		entries[i].Name = fmt.Sprintf("file-%02d", i)
	}
	f.Entries.Set(entries)
	f.State.Set(LoadLoaded)
	tt := ui.NewTester(a.filesSection, 960, 400)
	tt.Frame()
	first, ok := tt.Find("file-00")
	if !ok {
		t.Fatal("first file missing")
	}
	tt.Scroll(first.Center(), 0, 5000)
	tt.Frame()
	before, ok := tt.Find("file-98")
	if !ok {
		t.Fatal("could not scroll to end of tree")
	}
	f.Selected.Set("/file-98")
	f.PreviewLoad.Set(LoadLoading)
	tt.Frame()
	f.Preview.Set("hello")
	f.PreviewLoad.Set(LoadLoaded)
	tt.Frame()
	if after, ok := tt.Find("file-98"); !ok || after.Y != before.Y || !tt.HasText("hello") {
		t.Fatalf("preview shifted tree: before=%v after=%v", before, after)
	}
}

func TestTitleBarShowsAvailableUpdate(t *testing.T) {
	checks := 0
	opts := syncOpts(nil)
	opts.CheckForUpdates = func() { checks++ }
	a := New(opts)
	t.Cleanup(a.markClosed)
	tt := ui.NewTester(a.titleBar, 1160, 80)
	tt.Frame()

	const label = "Update 0.5.0 available"
	if _, ok := tt.Find(label); ok {
		t.Fatal("update button shown before an update is available")
	}
	a.SetAvailableUpdate("0.5.0")
	tt.Frame()
	click(t, tt, label)
	if checks != 1 {
		t.Fatalf("update button invoked updater %d times", checks)
	}
	a.SetAvailableUpdate("")
	tt.Frame()
	if _, ok := tt.Find(label); ok {
		t.Fatal("update button remained after the updater cleared the release")
	}
}
