package app

import (
	"testing"

	"github.com/ELY-Open-Source/CrychicUI/sound"
	"github.com/egoist/mygo/ui"
)

func TestSearchFocusAcrossResizeAndClear(t *testing.T) {
	a := New(syncOpts(&fakeEngine{}))
	a.containers.Set(viewTestContainers())
	a.containersState.Set(LoadLoaded)
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	if sound.Enabled() {
		t.Fatal("CrychicUI audio enabled at startup")
	}
	click(t, tt, "Filter containers")
	tt.Type("post")
	tt.Frame()
	tt.Resize(760, 520)
	tt.Frame()
	tt.Type("gres")
	tt.Frame()
	if a.containerFilter.Get() != "postgres" || !tt.HasText("1 of 2 containers") {
		t.Fatalf("filter lost during resize: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.containerFilter.Get() != "" || !tt.HasText("web") {
		t.Fatal("Escape did not restore both rows")
	}
	tt.Type("web")
	tt.Frame()
	click(t, tt, "Clear search")
	if a.containerFilter.Get() != "" || !tt.HasText("db") {
		t.Fatal("clear button did not restore both rows")
	}
}

func TestCompactActionsKeepTheirTargets(t *testing.T) {
	a := New(syncOpts(&fakeEngine{}))
	a.containers.Set(viewTestContainers())
	a.containersState.Set(LoadLoaded)
	a.images.Set(sampleImages())
	a.imagesState.Set(LoadLoaded)
	tt := ui.NewTesterWith(a.view, 760, 520, ui.TesterOptions{Dark: true})
	tt.Frame()
	for _, name := range []string{"Start", "Stop", "Restart", "Remove"} {
		b, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || b.Offscreen || b.Bounds.W < 24 {
			t.Errorf("compact %s button unavailable: %+v", name, b)
		}
	}
	click(t, tt, "Remove")
	if !tt.HasText(`Remove container "web"?`) {
		t.Fatalf("wrong removal: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.confirm.Get() != nil || a.notice.Get().text != "" {
		t.Fatal("Escape should only cancel removal")
	}
	a.page.Set(pageImages)
	tt.Frame()
	click(t, tt, "Remove")
	if !tt.HasText(`Remove image "nginx:latest"?`) {
		t.Fatalf("wrong target after navigation: %v", tt.Texts())
	}
	click(t, tt, "Cancel")
}

func TestCompactLogControlsAndExecFocus(t *testing.T) {
	a := New(syncOpts(nil))
	a.page.Set(pageDetail)
	d := &a.detail
	d.ID.Set("id")
	d.Inspect.Set(sampleInspect(true))
	d.InspectState.Set(LoadLoaded)
	d.LogsState.Set(LoadLoaded)
	d.Logs.Set([]string{"retained line"})
	d.stats.State.Set(LoadLoaded)
	d.stats.Points.Set([]float64{10, 110})
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	click(t, tt, "Stop following")
	if d.LogsFollow.Get() || !tt.HasText("retained line") {
		t.Fatal("stopping follow must keep the displayed log")
	}
	click(t, tt, "Follow")
	if !d.LogsFollow.Get() || d.LogsState.Get() != LoadError {
		t.Fatal("Follow should request fresh logs")
	}
	seq := d.LogsSeq
	click(t, tt, "Reload logs")
	if d.LogsSeq <= seq {
		t.Fatal("compact reload did not request logs")
	}
	click(t, tt, "Command")
	tt.Type("ec")
	tt.Resize(1040, 720)
	tt.Frame()
	tt.Type("ho")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d.exec.Cmd.Get() != "echo" || d.exec.Err.Get() != "Docker is not configured: no engine is available." {
		t.Fatalf("command lost focus or Enter submission: %v", tt.Texts())
	}
}

func TestRunModalCloseAndReopen(t *testing.T) {
	a := New(syncOpts(nil))
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	click(t, tt, "Run container")
	tt.Type("alpine")
	tt.Frame()
	if a.create.Image.Get() != "alpine" {
		t.Fatal("image did not receive initial focus")
	}
	a.create.Running.Set(true)
	tt.Frame()
	click(t, tt, "Close")
	if !a.create.Open.Get() || !tt.HasText("Creating…") {
		t.Fatal("close icon dismissed a pending create")
	}
	a.create.Running.Set(false)
	tt.Frame()
	click(t, tt, "Close")
	if a.create.Open.Get() || tt.HasText("Create container") {
		t.Fatal("close icon did not dismiss the form")
	}
	click(t, tt, "Run container")
	tt.Type("redis")
	tt.Frame()
	if a.create.Image.Get() != "redis" {
		t.Fatal("form did not reopen empty and focused")
	}
}

func TestPullProgressWaitsForLayerTotal(t *testing.T) {
	sched := &manualScheduler{}
	a := New(Options{Engine: &fakeEngine{}, Async: sched.async, Post: sched.post})
	defer a.markClosed()
	a.page.Set(pageImages)
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	click(t, tt, "Image reference")
	tt.Type("alpine")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !a.pullRunning.Get() || !tt.HasText("Pulling alpine") {
		t.Fatal("Enter did not submit the pull")
	}
	if _, ok := tt.AccessByRole(ui.RoleProgress, "Pull progress"); ok {
		t.Fatal("unknown total displayed as a measured fraction")
	}
	a.pullProgress.Set(.5)
	a.appendPullStatus("Downloading")
	tt.Frame()
	if bar, ok := tt.AccessByRole(ui.RoleProgress, "Pull progress"); !ok || bar.Offscreen {
		t.Fatal("missing determinate pull progress")
	}
	a.navigate(pageContainers)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleProgress, "Pull progress"); ok {
		t.Fatal("canceled progress still displayed")
	}
}

func TestCPUHistoryHoverAndMulticoreScale(t *testing.T) {
	tt := ui.NewTester(func() { cpuChart([]float64{5, 125.25, 10}) }, 320, 120)
	tt.Frame()
	r, ok := tt.Find("CPU samples")
	if !ok || !tt.HasText("200%") {
		t.Fatalf("missing multicore plot: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if !tt.HasText("2 / 3 · 125.25%") {
		t.Fatalf("wrong hovered sample: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{})
	tt.Frame()
	if tt.HasText("125.25%") {
		t.Fatal("sample readout remained after pointer left the plot")
	}
}
