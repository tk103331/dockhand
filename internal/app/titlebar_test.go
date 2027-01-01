package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestWindowOptionsUsesCustomTitleBar(t *testing.T) {
	a := New(syncOpts(nil))
	opts := a.windowOptions()
	if opts.TitleBarStyle != mygo.TitleBarHiddenInset {
		t.Fatalf("TitleBarStyle = %q, want %q", opts.TitleBarStyle, mygo.TitleBarHiddenInset)
	}
	if opts.TitleBarHeight != titleBarHeight {
		t.Fatalf("TitleBarHeight = %d, want %d", opts.TitleBarHeight, titleBarHeight)
	}
	if opts.Content == nil {
		t.Fatal("Content is nil")
	}
}

func TestCustomTitleBarMetricsDragAndControls(t *testing.T) {
	opts := syncOpts(&fakeEngine{host: "unix:///var/run/docker.sock"})
	opts.RuntimeOS = "darwin"
	a := New(opts)
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	tt.Frame()

	// Default (zero TitleBar, e.g. fullscreen): minimum height is titleBarHeight.
	barRect, ok := tt.Find("Title bar")
	if !ok {
		t.Fatal("missing Title bar element")
	}
	if barRect.H != titleBarHeight {
		t.Fatalf("default title bar height = %v, want %v", barRect.H, titleBarHeight)
	}
	if !tt.HasText("⌘K") {
		t.Fatalf("darwin title bar missing ⌘K shortcut hint: %v", tt.Texts())
	}

	// macOS traffic lights inset on the left: brand shifts right to clear controls.
	tt.SetTitleBar(ui.TitleBar{Height: 40, Left: 78, Bottom: 26, ControlsLeft: 14})
	brandBefore, ok := tt.Find("Dockhand")
	if !ok || brandBefore.X < 78 {
		t.Fatalf("brand did not clear macOS traffic lights: rect=%+v ok=%v", brandBefore, ok)
	}

	// Taller platform title bar height expands the bar smoothly.
	tt.SetTitleBar(ui.TitleBar{Height: 52, Left: 84, Bottom: 32, ControlsLeft: 16})
	barRect, _ = tt.Find("Title bar")
	if barRect.H != 52 {
		t.Fatalf("expanded title bar height = %v, want 52", barRect.H)
	}

	// Windows caption buttons on the right: right-side buttons stay clear of them.
	tt.SetTitleBar(ui.TitleBar{Height: 40, Right: 138, Bottom: 40})
	themeBtn, ok := tt.Find("Toggle theme")
	if !ok {
		t.Fatal("missing Toggle theme button in title bar")
	}
	if themeBtn.X+themeBtn.W > 1160-138 {
		t.Fatalf("Toggle theme overlaps Windows caption buttons: rect=%+v limit=%d", themeBtn, 1160-138)
	}

	// Returning to fullscreen (zero TitleBar) collapses insets and keeps minimum height.
	tt.SetTitleBar(ui.TitleBar{})
	barRect, _ = tt.Find("Title bar")
	if barRect.H != titleBarHeight {
		t.Fatalf("fullscreen title bar height = %v, want %v", barRect.H, titleBarHeight)
	}

	// Empty area of the title bar is a window drag region; buttons are not.
	searchBtn, ok := tt.Find("Quick Jump")
	if !ok {
		t.Fatal("missing Quick Jump button in title bar")
	}
	langBtn, ok := tt.Find("Toggle language")
	if !ok {
		t.Fatal("missing Toggle language button in title bar")
	}
	themeBtn, ok = tt.Find("Toggle theme")
	if !ok {
		t.Fatal("missing Toggle theme button in title bar")
	}
	emptyDragPt := ui.Point{X: searchBtn.X - 30, Y: barRect.Y + barRect.H/2}
	if !tt.DragRegionAt(emptyDragPt) {
		t.Fatalf("empty title bar point %v is not a drag region", emptyDragPt)
	}
	if tt.DragRegionAt(searchBtn.Center()) {
		t.Fatal("Quick Jump button should not be a window drag region")
	}
	if tt.DragRegionAt(langBtn.Center()) {
		t.Fatal("Toggle language button should not be a window drag region")
	}
	if tt.DragRegionAt(themeBtn.Center()) {
		t.Fatal("Toggle theme button should not be a window drag region")
	}

	// Clicking empty title bar starts a window drag; clicking controls runs their actions.
	tt.ClickAt(emptyDragPt)
	if tt.WindowDrags() != 1 {
		t.Fatalf("WindowDrags = %d, want 1", tt.WindowDrags())
	}

	// Clicking Toggle language switches EN -> ZH and updates menu labels without dragging.
	tt.ClickAt(langBtn.Center())
	tt.Frame()
	if tt.WindowDrags() != 1 {
		t.Fatalf("clicking Toggle language triggered drag: drags=%d", tt.WindowDrags())
	}
	if a.lang.Get() != langZH {
		t.Fatalf("lang = %q, want %q", a.lang.Get(), langZH)
	}
	for _, want := range []string{"Compose", "存储卷", "系统"} {
		if !tt.HasText(want) {
			t.Errorf("ZH menu missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Clicking Toggle theme cycles theme without dragging.
	beforeTheme := a.themeSource.Get()
	themeBtn, _ = tt.Find("Toggle theme")
	tt.ClickAt(themeBtn.Center())
	tt.Frame()
	if tt.WindowDrags() != 1 || a.themeSource.Get() == beforeTheme {
		t.Fatalf("Toggle theme failed: drags=%d before=%v after=%v", tt.WindowDrags(), beforeTheme, a.themeSource.Get())
	}

	// Clicking Quick Jump opens the command palette without dragging.
	searchBtn, ok = tt.Find("快速跳转")
	if !ok {
		t.Fatal("missing localized Quick Jump button in title bar")
	}
	tt.ClickAt(searchBtn.Center())
	tt.Frame()
	if tt.WindowDrags() != 1 || !a.palette.Open.Get() {
		t.Fatalf("Quick Jump click failed: drags=%d open=%v", tt.WindowDrags(), a.palette.Open.Get())
	}
}

func TestCustomTitleBarNonDarwinCompactWindowsInset(t *testing.T) {
	opts := syncOpts(&fakeEngine{host: "unix:///var/run/docker.sock"})
	opts.RuntimeOS = "windows"
	a := New(opts)
	tt := ui.NewTester(a.view, 760, 520)
	t.Cleanup(a.markClosed)
	tt.SetTitleBar(ui.TitleBar{Height: 40, Right: 138, Bottom: 40})

	if !tt.HasText("Ctrl+K") {
		t.Fatalf("non-darwin title bar missing Ctrl+K hint: %v", tt.Texts())
	}
	for _, name := range []string{"Quick Jump", "Toggle language", "Toggle theme"} {
		b, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || b.Offscreen || b.Bounds.X+b.Bounds.W > 760-138 {
			t.Errorf("compact title bar button %q invalid: ok=%v node=%+v", name, ok, b)
		}
	}
}
