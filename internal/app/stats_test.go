package app

import (
	"context"
	"io"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

func sampleStats() docker.StatsSample {
	return docker.StatsSample{
		CPUPercent:  12.5,
		MemoryUsage: 1024,
		MemoryLimit: 4096,
		NetworkRx:   2048,
		NetworkTx:   4096,
		PIDs:        3,
		BlockRead:   512,
		BlockWrite:  1024,
	}
}

func TestDetailStatsPollsAndRenders(t *testing.T) {
	var calls atomic.Int64
	const id = execContainerID
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("")), nil
	})
	engine.stats = func(_ context.Context, gotID string) (docker.StatsSample, error) {
		if gotID != id {
			t.Errorf("Stats id = %q, want %q", gotID, id)
		}
		calls.Add(1)
		return sampleStats(), nil
	}
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.statsInterval = 5 * time.Millisecond
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	p := newPumper(sched)
	a.RefreshContainers()
	p.until(t, "containers loaded", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()

	baseline := runtime.NumGoroutine()
	if err := tt.Click("web"); err != nil {
		t.Fatalf("Click(web): %v", err)
	}
	tt.Frame()
	click(t, tt, "Stats")
	p.until(t, "two stats samples", func() bool {
		return a.detail.InspectState.Get() == LoadLoaded && a.detail.stats.State.Get() == LoadLoaded && len(a.detail.stats.Points.Get()) >= 2
	})
	tt.Frame()
	if calls.Load() < 2 {
		t.Fatalf("Stats calls = %d, want at least 2", calls.Load())
	}
	for _, want := range []string{
		"Stats", "CPU", "12.50%", "Memory", "1.0 kB / 4.0 kB",
		"Network", "rx 2.0 kB · tx 4.0 kB", "PIDs", "3",
		"Block I/O", "read 512 B · write 1.0 kB", "CPU history",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}

	poll := a.detail.stats.ctx
	click(t, tt, "Overview")
	if poll.Err() == nil || a.detail.stats.cancel != nil || tt.HasText("Memory") {
		t.Fatal("Stats remained active on Overview")
	}
	points := len(a.detail.stats.Points.Get())
	p.forDuration(20 * time.Millisecond)
	n := calls.Load()
	p.forDuration(30 * time.Millisecond)
	if calls.Load() != n || len(a.detail.stats.Points.Get()) != points {
		t.Fatal("stats changed while hidden")
	}
	a.detail.Tab.Set(tabStats)
	tt.Frame()
	p.until(t, "stats resumed with history", func() bool { return len(a.detail.stats.Points.Get()) > points })
	// Navigating away stops the ticker and its goroutine.
	click(t, tt, "Images")
	p.until(t, "images loaded", func() bool { return a.ImageState() == LoadLoaded })
	waitGoroutines(t, baseline)
}

func TestStatsStaleResultDiscarded(t *testing.T) {
	var calls atomic.Int64
	engine := &fakeEngine{
		host: "unix:///x",
		stats: func(context.Context, string) (docker.StatsSample, error) {
			if calls.Add(1) == 1 {
				return docker.StatsSample{CPUPercent: 99}, nil
			}
			return docker.StatsSample{CPUPercent: 5}, nil
		},
	}
	sched := &manualScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.openContainer("c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "web")
	defer a.markClosed()
	if len(sched.jobs) != 1 {
		t.Fatalf("jobs after open = %d, want 1 (inspect)", len(sched.jobs))
	}
	a.detail.Tab.Set(tabStats)
	a.tickStats() // job 1: older request
	a.stopStatsPoll()
	a.tickStats() // job 2: newer request
	if len(sched.jobs) != 3 {
		t.Fatalf("jobs = %d, want 3", len(sched.jobs))
	}
	sched.runJob(1) // stale sample finishes late
	sched.runPosts()
	if a.detail.stats.State.Get() == LoadLoaded || len(a.detail.stats.Points.Get()) != 0 {
		t.Fatalf("stale stats applied: state=%v points=%v", a.detail.stats.State.Get(), a.detail.stats.Points.Get())
	}
	sched.runJob(2)
	sched.runPosts()
	if a.detail.stats.State.Get() != LoadLoaded || len(a.detail.stats.Points.Get()) != 1 || a.detail.stats.Points.Get()[0] != 5 {
		t.Fatalf("new stats not applied: state=%v points=%v", a.detail.stats.State.Get(), a.detail.stats.Points.Get())
	}
}

func TestStatsTickerStopsOnWindowClose(t *testing.T) {
	var calls atomic.Int64
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("")), nil
	})
	engine.stats = func(context.Context, string) (docker.StatsSample, error) {
		calls.Add(1)
		return sampleStats(), nil
	}
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.statsInterval = 5 * time.Millisecond
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	p := newPumper(sched)
	a.RefreshContainers()
	p.until(t, "containers loaded", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()
	baseline := runtime.NumGoroutine()
	if err := tt.Click("web"); err != nil {
		t.Fatalf("Click(web): %v", err)
	}
	tt.Frame()
	click(t, tt, "Stats")
	p.until(t, "stats loaded", func() bool { return a.detail.stats.State.Get() == LoadLoaded })
	a.markClosed()
	p.forDuration(20 * time.Millisecond)
	n := calls.Load()
	p.forDuration(30 * time.Millisecond)
	if calls.Load() != n {
		t.Fatalf("stats polled after close: %d -> %d", n, calls.Load())
	}
	waitGoroutines(t, baseline)
}

func TestStatsRequestCanceledWithPoller(t *testing.T) {
	sched := &manualScheduler{}
	var statsCtx context.Context
	engine := &fakeEngine{
		host: "unix:///x",
		stats: func(ctx context.Context, _ string) (docker.StatsSample, error) {
			statsCtx = ctx
			<-ctx.Done()
			return docker.StatsSample{}, ctx.Err()
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.timeout = time.Hour // prove the poller, not the deadline, aborts the request
	a.page.Set(pageDetail)
	a.detail = newDetailState()
	a.detail.Tab.Set(tabStats)
	a.detail.ID.Set("c1")
	a.startStatsPoll()
	defer a.markClosed()
	a.tickStats()
	if !a.detail.stats.InFlight {
		t.Fatal("stats request not marked in flight")
	}
	a.stopStatsPoll()
	sched.runJob(0)
	sched.runPosts()
	if statsCtx == nil || statsCtx.Err() == nil {
		t.Fatal("stats request context not canceled when the poller stopped")
	}
}

func TestStatsStaleResultDoesNotClearNewerInFlight(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///x",
		stats: func(context.Context, string) (docker.StatsSample, error) {
			return docker.StatsSample{CPUPercent: 42}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	defer a.markClosed()

	a.page.Set(pageDetail)
	a.detail = newDetailState()
	a.detail.Tab.Set(tabStats)
	a.detail.ID.Set("cA")
	a.tickStats() // job 0: seq 1, InFlight=true
	a.stopStatsPoll()
	a.detail = newDetailState()
	a.detail.Tab.Set(tabStats)
	a.detail.ID.Set("cB") // reuse the sequence space across containers
	a.tickStats()         // job 1: seq 1 again, InFlight=true

	// A's stale result (same seq, different container) must not clear B's
	// InFlight flag.
	sched.runJob(0)
	sched.runPosts()
	if !a.detail.stats.InFlight {
		t.Fatal("stale stats result cleared the newer request's InFlight flag")
	}
	sched.runJob(1)
	sched.runPosts()
	if a.detail.stats.InFlight || a.detail.stats.Sample.Get().CPUPercent != 42 {
		t.Fatalf("B stats not applied: %+v", a.detail.stats)
	}
}

func TestCPUAxisMaxScalesBeyond100(t *testing.T) {
	if got := cpuAxisMax([]float64{10, 20, 50}); got != 100 {
		t.Fatalf("cpuAxisMax below 100 = %v, want 100", got)
	}
	if got := cpuAxisMax([]float64{50, 250}); got != 300 {
		t.Fatalf("cpuAxisMax(250) = %v, want 300", got)
	}
	if got := cpuAxisMax([]float64{400}); got != 400 {
		t.Fatalf("cpuAxisMax(400) = %v, want 400", got)
	}
}
