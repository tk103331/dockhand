package app

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// TestLiveAppStatsExecAndEvents drives the native app against the local
// Docker daemon (DOCKHAND_LIVE=1): the live stats poller and one-shot exec on
// a running mydb-local-* container, then the events view subscription. It is
// read-only against those containers.
func TestLiveAppStatsExecAndEvents(t *testing.T) {
	if os.Getenv("DOCKHAND_LIVE") != "1" {
		t.Skip("set DOCKHAND_LIVE=1 to test against the local Docker daemon")
	}
	engine := docker.New(docker.Options{})
	defer func() { _ = engine.Close() }()
	listCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	cs, err := engine.ListContainers(listCtx, true)
	cancel()
	if err != nil {
		t.Fatalf("ListContainers: %v", err)
	}
	target := ""
	for _, ct := range cs {
		if ct.State != "running" || len(ct.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(ct.Names[0], "/")
		if !strings.HasPrefix(name, "mydb-local-") {
			continue
		}
		if target == "" || name == "mydb-local-redis" {
			target = name
		}
		if name == "mydb-local-redis" {
			break
		}
	}
	if target == "" {
		t.Skip("no running mydb-local-* container")
	}

	posts := make(chan func(), 512)
	a := New(Options{
		Engine:    engine,
		Version:   "0.1.0",
		RuntimeOS: "darwin",
		Async:     func(fn func()) { go fn() },
		Post: func(fn func()) {
			select {
			case posts <- fn:
			case <-time.After(2 * time.Second):
			}
		},
	})
	a.statsInterval = 250 * time.Millisecond
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	drain := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !cond() {
			select {
			case fn := <-posts:
				fn()
			case <-time.After(5 * time.Millisecond):
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	a.RefreshContainers()
	drain("containers loaded", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()
	if err := tt.Click(target); err != nil {
		t.Fatalf("Click(%s): %v", target, err)
	}
	tt.Frame()
	drain("inspect and two stats samples", func() bool {
		return a.detail.InspectState.Get() == LoadLoaded && a.detail.stats.State.Get() == LoadLoaded && len(a.detail.stats.Points.Get()) >= 2
	})
	tt.Frame()
	sm := a.detail.stats.Sample.Get()
	t.Logf("live stats %s: cpu=%.2f%% mem=%d/%d rx=%d tx=%d pids=%d blk=%d/%d",
		target, sm.CPUPercent, sm.MemoryUsage, sm.MemoryLimit, sm.NetworkRx, sm.NetworkTx, sm.PIDs, sm.BlockRead, sm.BlockWrite)
	if sm.MemoryLimit == 0 || sm.PIDs == 0 {
		t.Fatalf("stats sample looks empty: %+v", sm)
	}
	for _, want := range []string{"Stats", "CPU", "Memory", "Network", "PIDs", "Block I/O"} {
		if !tt.HasText(want) {
			t.Errorf("stats view missing %q; texts: %v", want, tt.Texts())
		}
	}

	click(t, tt, "Command")
	tt.Type("echo hi")
	tt.Frame()
	click(t, tt, "Run")
	drain("exec result", func() bool { return a.detail.exec.HasResult.Get() || a.detail.exec.Err.Get() != "" })
	tt.Frame()
	if a.detail.exec.Err.Get() != "" {
		t.Fatalf("exec error: %s", a.detail.exec.Err.Get())
	}
	t.Logf("live exec %s echo hi: exit=%d output=%q", target, a.detail.exec.ExitCode.Get(), a.detail.exec.Output.Get())
	if a.detail.exec.ExitCode.Get() != 0 || strings.TrimSpace(a.detail.exec.Output.Get()) != "hi" {
		t.Fatalf("exec = %+v, want exit 0 and output hi", a.detail.exec)
	}
	if !tt.HasText("Exit code 0") || !tt.HasText("hi") {
		t.Fatalf("exec output not rendered: %v", tt.Texts())
	}

	a.navigate(pageEvents)
	drain("events subscribed", func() bool { return a.eventsState.Get() == LoadLoaded && a.eventsStreaming.Get() })
	tt.Frame()
	if !tt.HasText("Events") || !tt.HasText("Pause") {
		t.Fatalf("events view not rendered: %v", tt.Texts())
	}
	a.navigate(pageImages)
	drain("images loaded after leaving events", func() bool { return a.ImageState() == LoadLoaded && !a.eventsStreaming.Get() })
	if a.eventsStreaming.Get() || a.eventsCancel != nil {
		t.Fatal("events stream not canceled on navigate away")
	}
	a.markClosed()
	t.Log("live app stats, exec and events checks passed")
}
