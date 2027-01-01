package app

import (
	"reflect"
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
	click(t, tt, "Clear")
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

// MyGO beta.15's Tester exposes labels and roles but not automation keys.
// Read the keyed node's own label so a key on an editor's parent can't pass.
func requireControlKey(t *testing.T, tt *ui.Tester, key, label string, role ui.AccessRole) {
	t.Helper()
	engine := reflect.ValueOf(tt).Elem().FieldByName("e").Elem()
	keys := engine.FieldByName("keys").MapRange()
	for keys.Next() {
		if keys.Value().Elem().String() != key {
			continue
		}
		node := engine.FieldByName("ext").Index(int(keys.Key().Uint())).Elem()
		if node.IsValid() && node.FieldByName("label").String() == label && node.FieldByName("role").Uint() == uint64(role) {
			return
		}
	}
	t.Errorf("key %q does not name the %q control", key, label)
}

func TestLogControlKeysAcrossResize(t *testing.T) {
	a := New(syncOpts(nil))
	a.page.Set(pageDetail)
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	click(t, tt, "Logs")
	for _, width := range []float32{950, 949, 950} {
		tt.Resize(width, 720)
		a.detail.LogsFollow.Set(true)
		tt.Frame()
		requireControlKey(t, tt, "logs-stop", "Stop following", ui.RoleButton)
		requireControlKey(t, tt, "logs-reload", "Reload logs", ui.RoleButton)
		a.detail.LogsFollow.Set(false)
		tt.Frame()
		requireControlKey(t, tt, "logs-follow", "Follow", ui.RoleButton)
	}
}

func TestCompactLogControlsAndShellError(t *testing.T) {
	a := New(syncOpts(nil))
	a.page.Set(pageDetail)
	d := &a.detail
	d.ID.Set("id")
	d.Inspect.Set(sampleInspect(true))
	d.InspectState.Set(LoadLoaded)
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	click(t, tt, "Logs")
	d.LogsState.Set(LoadLoaded)
	d.Logs.Set([]string{"retained line"})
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
	click(t, tt, "Shell")
	if !tt.HasText("Docker is not configured: no engine is available.") || !tt.HasText("Retry shell") {
		t.Fatalf("missing shell error: %v", tt.Texts())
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
	requireControlKey(t, tt, "create-name", "Name (optional)", ui.RoleTextField)
	requireControlKey(t, tt, "create-command", "Command", ui.RoleTextField)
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
	click(t, tt, "Pull image")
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
	if !tt.HasExactText("Downloading") {
		t.Fatal("missing download status before navigation")
	}
	a.navigate(pageContainers)
	tt.Frame()
	a.navigate(pageImages)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleProgress, "Pull progress"); ok || tt.HasText("Pulling alpine") || tt.HasText("Downloading") || !tt.HasText("Pull image") {
		t.Fatalf("unexpected pull state on return: %v", tt.Texts())
	}
}

func TestCPUHistoryHoverAndMulticoreScale(t *testing.T) {
	a := New(syncOpts(nil))
	st := &a.detail.stats
	st.State.Set(LoadLoaded)
	st.Points.Set([]float64{5, 125.25, 10})
	tt := ui.NewTester(a.statsSection, 320, 320)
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
	st.Points.Set([]float64{5, 125.25, 10, 20, 30})
	tt.Frame()
	if !tt.HasText("3 / 5 · 10.00%") {
		t.Fatalf("stationary pointer lost its sample after polling: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{})
	tt.Frame()
	if tt.HasText("3 / 5 ·") {
		t.Fatal("sample readout remained after pointer left the plot")
	}
}

func TestCPUHistoryHoverClearsWhenPollErrorMovesPlot(t *testing.T) {
	a := New(syncOpts(nil))
	st := &a.detail.stats
	st.State.Set(LoadLoaded)
	st.Points.Set([]float64{5, 12, 10})
	tt := ui.NewTester(a.statsSection, 320, 320)
	tt.Frame()
	before, ok := tt.Find("CPU samples")
	if !ok {
		t.Fatal("missing CPU plot")
	}
	pointer := ui.Point{X: before.X + before.W/2, Y: before.Y + before.H/2}
	tt.MoveTo(pointer)
	tt.Frame()
	const readout = "2 / 3 · 12.00%"
	if !tt.HasText(readout) {
		t.Fatalf("missing hovered sample: %v", tt.Texts())
	}

	st.State.Set(LoadError)
	st.Err.Set("Stats request failed\nDocker did not respond\nConnection timed out")
	tt.Frame()
	tt.Frame()
	after, ok := tt.Find("CPU samples")
	if !ok || after.Contains(pointer) {
		t.Fatalf("expected plot to move away from pointer: before=%v after=%v", before, after)
	}
	if tt.HasText(readout) {
		t.Error("sample readout remained after the error moved the plot")
	}
	tt.MoveTo(ui.Point{})
	tt.Frame()
	if tt.HasText(readout) {
		t.Error("sample readout remained after moving outside the stats panel")
	}
}

func TestToolbarResponsiveLabel(t *testing.T) {
	tt := ui.NewTester(func() { toolbarButton("Export", "download", func() {}).Key("export") }, 760, 300)
	for _, width := range []float32{760, 1400, 760} {
		tt.Resize(width, 300)
		tt.Frame()
		requireControlKey(t, tt, "export", "Export", ui.RoleButton)
		r, ok := tt.Find("Export")
		if !ok || (r.W > 28) != (width == 1400) {
			t.Fatalf("toolbar at %v: %+v", width, r)
		}
	}
}
