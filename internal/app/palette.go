package app

import (
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
)

type paletteItem struct {
	ID       string
	Category string
	Title    string
	Subtitle string
	Glyph    string
	Run      func()
}

type paletteState struct {
	Open      *ui.Signal[bool]
	Query     *ui.Signal[string]
	ActiveIdx *ui.Signal[int]
}

func newPaletteState() paletteState {
	return paletteState{
		Open:      ui.NewSignal(false),
		Query:     ui.NewSignal(""),
		ActiveIdx: ui.NewSignal(0),
	}
}

func (a *App) openCommandPalette() {
	if a.hasOpenDialog() {
		return
	}
	a.palette.Query.Set("")
	a.palette.ActiveIdx.Set(0)
	a.palette.Open.Set(true)
	a.invalidate()
}

func (a *App) closeCommandPalette() {
	a.palette.Open.Set(false)
	a.palette.Query.Set("")
	a.palette.ActiveIdx.Set(0)
	a.invalidate()
}

func (a *App) buildPaletteItems(query string) []paletteItem {
	lang := a.lang.Peek()
	q := strings.ToLower(strings.TrimSpace(query))
	var items []paletteItem
	add := func(it paletteItem) {
		origCat, origTitle, origSub := it.Category, it.Title, it.Subtitle
		it.Category = tr(lang, it.Category)
		it.Title = tr(lang, it.Title)
		it.Subtitle = tr(lang, it.Subtitle)
		if q != "" {
			// Match both localized display strings and canonical English keywords.
			hay := strings.ToLower(it.Category + " " + it.Title + " " + it.Subtitle + " " + origCat + " " + origTitle + " " + origSub)
			for _, tok := range strings.Fields(q) {
				if !strings.Contains(hay, tok) {
					return
				}
			}
		}
		items = append(items, it)
	}

	// Loaded containers: quick open, logs, shell.
	for _, ct := range a.containers.Get() {
		c := ct
		name := displayContainerName(c)
		state := tr(lang, string(c.State))
		add(paletteItem{
			ID:       "ctr:" + c.ID,
			Category: "Container",
			Title:    name,
			Subtitle: c.Image + " · " + state,
			Glyph:    "box",
			Run:      func() { a.openContainer(c.ID, name) },
		})
		add(paletteItem{
			ID:       "ctr-logs:" + c.ID,
			Category: "Logs",
			Title:    name + " — " + tr(lang, "Logs"),
			Subtitle: "Open container logs",
			Glyph:    "scroll-text",
			Run:      func() { a.openContainerTab(c.ID, name, tabLogs) },
		})
		if c.State == container.StateRunning {
			add(paletteItem{
				ID:       "ctr-shell:" + c.ID,
				Category: "Shell",
				Title:    name + " — " + tr(lang, "Shell"),
				Subtitle: "Open interactive terminal",
				Glyph:    "terminal",
				Run:      func() { a.openContainerTab(c.ID, name, tabShell) },
			})
		}
	}

	// Compose stacks.
	for _, proj := range composeProjectsOf(a.containers.Get()) {
		p := proj
		sub := fmt.Sprintf("%d/%d running", p.Running, len(p.Members))
		if lang == langZH {
			sub = fmt.Sprintf("%d/%d 运行中", p.Running, len(p.Members))
		}
		add(paletteItem{
			ID:       "compose:" + p.Name,
			Category: "Compose",
			Title:    p.Name,
			Subtitle: sub,
			Glyph:    "boxes",
			Run: func() {
				a.openCompose(p.Name)
			},
		})
	}

	// Loaded images.
	for _, r := range imageRowsOf(a.images.Get()) {
		row := r
		add(paletteItem{
			ID:       "img:" + row.ref,
			Category: "Image",
			Title:    row.ref,
			Subtitle: formatBytes(row.img.Size),
			Glyph:    "layers",
			Run:      func() { a.openImage(row) },
		})
	}

	// Loaded volumes.
	for _, v := range a.volumes.Get() {
		vol := v
		add(paletteItem{
			ID:       "vol:" + vol.Name,
			Category: "Volume",
			Title:    vol.Name,
			Subtitle: vol.Driver + " · " + volumeSizeLabel(vol),
			Glyph:    "database",
			Run:      func() { a.openVolume(vol) },
		})
	}

	// Loaded networks.
	for _, n := range a.networks.Get() {
		net := n
		add(paletteItem{
			ID:       "net:" + net.ID,
			Category: "Network",
			Title:    net.Name,
			Subtitle: net.Driver + " · " + net.Scope,
			Glyph:    "network",
			Run:      func() { a.openNetwork(net.ID, net.Name) },
		})
	}

	// Quick actions.
	add(paletteItem{
		ID:       "act:run-container",
		Category: "Action",
		Title:    "Run container",
		Subtitle: "Create and start a new container",
		Glyph:    "plus",
		Run:      a.openCreateForm,
	})
	add(paletteItem{
		ID:       "act:pull-image",
		Category: "Action",
		Title:    "Pull / Search image",
		Subtitle: "Pull an image or search Docker Hub",
		Glyph:    "download",
		Run:      a.openPullDialog,
	})
	add(paletteItem{
		ID:       "act:switch-daemon",
		Category: "Action",
		Title:    "Switch Docker daemon",
		Subtitle: "Switch context, OrbStack, Kiri or custom endpoint",
		Glyph:    "arrow-left-right",
		Run:      a.openEndpointSwitcher,
	})
	add(paletteItem{
		ID:       "act:toggle-theme",
		Category: "Action",
		Title:    "Toggle theme",
		Subtitle: "Cycle System / Light / Dark appearance",
		Glyph:    "sun",
		Run:      a.cycleTheme,
	})
	add(paletteItem{
		ID:       "act:toggle-lang",
		Category: "Action",
		Title:    "Toggle language",
		Subtitle: "Switch between English and 简体中文",
		Glyph:    "languages",
		Run:      a.toggleLang,
	})
	add(paletteItem{
		ID:       "act:refresh",
		Category: "Action",
		Title:    "Refresh current view",
		Subtitle: "Reload daemon status and active page",
		Glyph:    "refresh-cw",
		Run:      a.refreshActiveView,
	})

	// Navigation pages.
	pages := []struct {
		p     Page
		title string
		glyph string
	}{
		{pageContainers, "Go to Containers", "box"},
		{pageCompose, "Go to Compose", "boxes"},
		{pageImages, "Go to Images", "layers"},
		{pageVolumes, "Go to Volumes", "database"},
		{pageBuilds, "Go to Builds", "hammer"},
		{pageNetworks, "Go to Networks", "network"},
		{pageEvents, "Go to Events", "activity"},
		{pageStorage, "Go to System", "hard-drive"},
	}
	for _, pg := range pages {
		target := pg.p
		add(paletteItem{
			ID:       "nav:" + string(target),
			Category: "Navigate",
			Title:    pg.title,
			Subtitle: "Switch sidebar page",
			Glyph:    pg.glyph,
			Run:      func() { a.navigate(target) },
		})
	}

	const maxPaletteItems = 40
	if len(items) > maxPaletteItems {
		items = items[:maxPaletteItems]
	}
	return items
}

func (a *App) commandPaletteDialog() {
	lang := a.lang.Peek()
	size := ui.Current().Size()
	f := &a.palette
	ui.Dialog(f.Open, func(panel ui.Element) {
		panel.Label(tr(lang, "Quick Jump")).Style(s.Width(640), s.MaxWidth(720), s.Padding(16, 18), s.Gap(10))
		ui.Watch(f.Query.Get, func(_, _ string) {
			f.ActiveIdx.Set(0)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
			pageHeading(tr(lang, "Quick Jump"), "search")
			ui.Spacer()
			hint := "↑↓ Navigate · ↵ Open · ESC"
			if lang == langZH {
				hint = "↑↓ 选择 · ↵ 打开 · ESC"
			}
			typography.Caption(hint).Style(s.Font("monospace"), s.FontSize(10.5))
			button.IconButton(tr(lang, "Close"), "x", a.closeCommandPalette).Key("palette-close").
				Style(s.Size(24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted))
		})
		inputEl := ui.TextInput(f.Query).
			Placeholder(tr(lang, "Search containers, logs, shells, images, volumes, commands…")).
			OnSubmit(func() {
				items := a.buildPaletteItems(f.Query.Get())
				if len(items) == 0 {
					return
				}
				idx := f.ActiveIdx.Peek()
				if idx < 0 || idx >= len(items) {
					idx = 0
				}
				fn := items[idx].Run
				a.closeCommandPalette()
				if fn != nil {
					fn()
				}
			}).
			Key("palette-query").Label("Quick Jump").AutoFocus().
			Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		inputEl.OnKey(func(k ui.KeyEvent) bool {
			items := a.buildPaletteItems(f.Query.Peek())
			if len(items) == 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown:
				next := f.ActiveIdx.Peek() + 1
				if next >= len(items) {
					next = 0
				}
				f.ActiveIdx.Set(next)
				return true
			case ui.KeyUp:
				prev := f.ActiveIdx.Peek() - 1
				if prev < 0 {
					prev = len(items) - 1
				}
				f.ActiveIdx.Set(prev)
				return true
			}
			return false
		})

		ui.Dynamic(func() {
			items := a.buildPaletteItems(f.Query.Get())
			if len(items) == 0 {
				typography.Caption(tr(lang, "No matching containers, resources, or commands.")).Style(s.Padding(8, 4))
				return
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(func() float32 { return min(380, size.Get().Height-154) })).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					for i, it := range items {
						idx := i
						item := it
						active := func() bool { return f.ActiveIdx.Get() == idx }
						row := ui.ButtonBase().OnClick(func() {
							a.closeCommandPalette()
							if item.Run != nil {
								item.Run()
							}
						}).Key("pal:"+item.ID).Label(item.Title).
							Style(
								s.Width(s.Fill), s.Padding(7, 10), s.Radius(7), s.Gap(10),
								s.Justify(s.Start), s.Align(s.Center),
								s.BorderWidth(1), s.Hover(s.Background(s.Palette.Accent.Alpha(0.08))),
								s.Dynamic(func() s.Attr {
									if active() {
										return s.Of(s.Background(s.Palette.Accent.Alpha(0.14)), s.BorderColor(s.Palette.Accent.Alpha(0.35)))
									}
									return s.Of(s.Background(s.Transparent), s.BorderColor(s.Transparent))
								}),
							).Tooltip(item.Title + " — " + item.Subtitle).Children(func() {
							ui.Icon(icon.Must(item.Glyph)).Style(s.Size(15, 15), s.TextColor(s.Palette.Accent), s.NoShrink(true))
							ui.Text(item.Title).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(func() s.Color {
								if active() {
									return s.Palette.Accent
								}
								return s.Palette.Text
							}), s.TextAlign(s.Start), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
							if item.Subtitle != "" {
								ui.Text(item.Subtitle).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.SingleLine(true), s.Ellipsis("…"), s.MaxWidth(210), s.NoShrink(true))
							}
							display.Badge(item.Category, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.Padding(1, 6), s.AlignSelf(s.Center), s.NoShrink(true))
						})
						// Reveal keyboard selection without remounting the scroll view.
						ui.Watch(active, func(selected, _ bool) {
							if selected {
								row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
							}
						})
					}
				})
			})
		})
	})
}
