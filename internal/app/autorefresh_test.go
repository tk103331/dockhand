package app

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
)

func TestAutoRefreshTicksListPagesAndRespectsPauseAndDialogs(t *testing.T) {
	var listCalls, imageCalls atomic.Int64
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			listCalls.Add(1)
			return viewTestContainers(), nil
		},
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			imageCalls.Add(1)
			return sampleImages(), nil
		},
	}
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.refreshInterval = 5 * time.Millisecond
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	p := newPumper(sched)
	a.RefreshContainers()
	p.until(t, "containers loaded", func() bool { return a.ContainersState() == LoadLoaded && listCalls.Load() >= 1 })
	tt.Frame()

	baseline := runtime.NumGoroutine()
	a.startAutoRefresh()
	p.until(t, "auto refresh containers", func() bool { return listCalls.Load() >= 3 })
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("state while auto-refreshing = %v, want LoadLoaded", a.ContainersState())
	}
	tt.Frame()
	if !tt.HasText("web") {
		t.Fatal("loaded list vanished during auto-refresh")
	}

	// A confirmation dialog pauses auto-refresh.
	a.confirm.Set(&Confirm{Title: "Confirm?", Body: "Paused", Buttons: []string{"Cancel", "OK"}})
	tt.Frame()
	n := listCalls.Load()
	p.forDuration(30 * time.Millisecond)
	if listCalls.Load() != n {
		t.Fatalf("auto refresh ran while a confirm dialog was open: %d -> %d", n, listCalls.Load())
	}
	a.confirm.Set(nil)
	tt.Frame()

	// The Run container modal also pauses it.
	click(t, tt, "Run container")
	if !a.create.Open.Get() {
		t.Fatal("create dialog did not open")
	}
	n = listCalls.Load()
	p.forDuration(30 * time.Millisecond)
	if listCalls.Load() != n {
		t.Fatalf("auto refresh ran while the create dialog was open: %d -> %d", n, listCalls.Load())
	}
	click(t, tt, "Cancel")

	// The status bar toggle pauses and resumes it.
	click(t, tt, "Auto-refresh")
	if a.autoRefresh.Get() {
		t.Fatal("Auto-refresh toggle did not turn off")
	}
	n = listCalls.Load()
	p.forDuration(30 * time.Millisecond)
	if listCalls.Load() != n {
		t.Fatalf("auto refresh ran while paused by the toggle: %d -> %d", n, listCalls.Load())
	}
	click(t, tt, "Auto-refresh")
	if !a.autoRefresh.Get() {
		t.Fatal("Auto-refresh toggle did not turn on")
	}
	p.until(t, "auto refresh after resume", func() bool { return listCalls.Load() > n })

	// The images page auto-refreshes its own list.
	click(t, tt, "Images")
	p.until(t, "images loaded", func() bool { return a.ImageState() == LoadLoaded && imageCalls.Load() >= 1 })
	tt.Frame()
	img := imageCalls.Load()
	p.until(t, "auto refresh images", func() bool { return imageCalls.Load() >= img+2 })
	if a.ImageState() != LoadLoaded {
		t.Fatalf("image state while auto-refreshing = %v", a.ImageState())
	}

	// Closing the window stops the ticker and leaks no goroutine.
	a.markClosed()
	p.forDuration(25 * time.Millisecond)
	closedList := listCalls.Load()
	closedImages := imageCalls.Load()
	p.forDuration(30 * time.Millisecond)
	if listCalls.Load() != closedList || imageCalls.Load() != closedImages {
		t.Fatalf("auto refresh ran after close: list %d->%d images %d->%d",
			closedList, listCalls.Load(), closedImages, imageCalls.Load())
	}
	waitGoroutines(t, baseline)
}

func TestAutoRefreshTickSkipsNonListPagesAndDialogs(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///x",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.page.Set(pageDetail)
	a.autoRefreshTick()
	if len(sched.jobs) != 0 {
		t.Fatalf("ticked on detail page: jobs = %d", len(sched.jobs))
	}
	a.page.Set(pageContainers)
	a.autoRefresh.Set(false)
	a.autoRefreshTick()
	if len(sched.jobs) != 0 {
		t.Fatalf("ticked while toggle off: jobs = %d", len(sched.jobs))
	}
	a.autoRefresh.Set(true)
	a.confirm.Set(&Confirm{Title: "Confirm?"})
	a.autoRefreshTick()
	if len(sched.jobs) != 0 {
		t.Fatalf("ticked while confirm dialog open: jobs = %d", len(sched.jobs))
	}
	a.confirm.Set(nil)
	a.create.Open.Set(true)
	a.autoRefreshTick()
	if len(sched.jobs) != 0 {
		t.Fatalf("ticked while create dialog open: jobs = %d", len(sched.jobs))
	}
	a.create.Open.Set(false)
	a.autoRefreshTick()
	if len(sched.jobs) != 1 {
		t.Fatalf("did not tick on containers page: jobs = %d", len(sched.jobs))
	}
	a.markClosed()
	a.autoRefreshTick()
	if len(sched.jobs) != 1 {
		t.Fatalf("ticked after close: jobs = %d", len(sched.jobs))
	}
}

func TestQuietRefreshKeepsLoadedTable(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host:       "unix:///x",
		list:       func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.RefreshContainers()
	sched.runJob(0)
	sched.runPosts()
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("containers state = %v", a.ContainersState())
	}
	a.refreshContainers(true)
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("quiet refresh changed container state to %v", a.ContainersState())
	}
	sched.runJob(1)
	sched.runPosts()
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("after quiet refresh state = %v", a.ContainersState())
	}
	a.RefreshContainers()
	if a.ContainersState() != LoadLoading {
		t.Fatalf("manual refresh state = %v, want LoadLoading", a.ContainersState())
	}
	sched.runJob(2)
	sched.runPosts()

	a.navigate(pageImages)
	sched.runJob(3)
	sched.runPosts()
	if a.ImageState() != LoadLoaded {
		t.Fatalf("images state = %v", a.ImageState())
	}
	a.refreshImages(true)
	if a.ImageState() != LoadLoaded {
		t.Fatalf("quiet refresh changed image state to %v", a.ImageState())
	}
	sched.runJob(4)
	sched.runPosts()
	if a.ImageState() != LoadLoaded {
		t.Fatalf("after quiet image refresh state = %v", a.ImageState())
	}
}

func TestAutoRefreshSkipsWhileListBusy(t *testing.T) {
	sched := &manualScheduler{}
	release := make(chan struct{})
	var calls atomic.Int64
	engine := &fakeEngine{
		host: "unix:///x",
		list: func(_ context.Context, _ bool) ([]container.Summary, error) {
			calls.Add(1)
			<-release
			return viewTestContainers(), nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.page.Set(pageContainers)
	a.RefreshContainers()
	if len(sched.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(sched.jobs))
	}
	a.autoRefreshTick() // must be skipped while the list is busy
	if len(sched.jobs) != 1 {
		t.Fatalf("auto-refresh ticked while the list was busy: jobs = %d", len(sched.jobs))
	}
	close(release)
	sched.runJob(0)
	sched.runPosts()
	if a.containersBusy {
		t.Fatal("busy flag not cleared after the list completed")
	}
	a.autoRefreshTick()
	if len(sched.jobs) != 2 {
		t.Fatalf("tick after completion did not refresh: jobs = %d", len(sched.jobs))
	}
}

func TestAutoRefreshSkipsWhileImagesBusy(t *testing.T) {
	sched := &manualScheduler{}
	release := make(chan struct{})
	var calls atomic.Int64
	engine := &fakeEngine{
		host: "unix:///x",
		listImages: func(_ context.Context, _ bool) ([]image.Summary, error) {
			calls.Add(1)
			<-release
			return sampleImages(), nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.page.Set(pageImages)
	a.RefreshImages()
	if len(sched.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(sched.jobs))
	}
	a.autoRefreshTick()
	if len(sched.jobs) != 1 {
		t.Fatalf("auto-refresh ticked while images were busy: jobs = %d", len(sched.jobs))
	}
	close(release)
	sched.runJob(0)
	sched.runPosts()
	if a.imagesBusy {
		t.Fatal("busy flag not cleared after images completed")
	}
	a.autoRefreshTick()
	if len(sched.jobs) != 2 {
		t.Fatalf("tick after completion did not refresh images: jobs = %d", len(sched.jobs))
	}
}
