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
	p.until(t, "two stats samples", func() bool {
		return a.detail.InspectState == LoadLoaded && a.detail.stats.State == LoadLoaded && len(a.detail.stats.Points) >= 2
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
	a.tickStats() // job 1: older request
	a.stopStatsPoll()
	a.tickStats() // job 2: newer request
	if len(sched.jobs) != 3 {
		t.Fatalf("jobs = %d, want 3", len(sched.jobs))
	}
	sched.runJob(1) // stale sample finishes late
	sched.runPosts()
	if a.detail.stats.State == LoadLoaded || len(a.detail.stats.Points) != 0 {
		t.Fatalf("stale stats applied: state=%v points=%v", a.detail.stats.State, a.detail.stats.Points)
	}
	sched.runJob(2)
	sched.runPosts()
	if a.detail.stats.State != LoadLoaded || len(a.detail.stats.Points) != 1 || a.detail.stats.Points[0] != 5 {
		t.Fatalf("new stats not applied: state=%v points=%v", a.detail.stats.State, a.detail.stats.Points)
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
	p.until(t, "stats loaded", func() bool { return a.detail.stats.State == LoadLoaded })
	a.markClosed()
	p.forDuration(20 * time.Millisecond)
	n := calls.Load()
	p.forDuration(30 * time.Millisecond)
	if calls.Load() != n {
		t.Fatalf("stats polled after close: %d -> %d", n, calls.Load())
	}
	waitGoroutines(t, baseline)
}
