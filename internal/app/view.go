package app

import (
	"strconv"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/input"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
)

// view builds the window: a sidebar, the active page and the status bar,
// with the confirmation and modal dialogs on top.
func (a *App) view() {
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background))
	root.Children(func() {
		ui.Row().Style(style.Grow(1), style.Basis(0)).Children(func() {
			a.sidebar()
			ui.Box().Style(style.Width(1), style.Height(style.Fill), style.NoShrink(true), style.Background(style.Palette.Border))
			ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(style.Fill)).Children(func() {
				a.mainPane()
			})
		})
		a.statusBar()
	})
	ui.DynamicOn(a.lang.Get, func(string) {
		a.confirmDialog()
		a.createDialog()
		a.renameDialog()
		a.commitDialog()
		a.updateDialog()
		a.volumeCreateDialog()
		a.networkCreateDialog()
		a.imageTagDialog()
		a.pullDialog()
		a.endpointDialog()
		a.commandPaletteDialog()
	})

	// Global keyboard shortcuts: Cmd/Ctrl+K quick jump, Cmd/Ctrl+N run container,
	// Cmd/Ctrl+R refresh, Cmd/Ctrl+1..8 switch pages, Escape back.
	ui.Shortcut(ui.Cmd, ui.KeyK, a.openCommandPalette)
	ui.Shortcut(ui.Cmd, ui.KeyN, func() {
		if !a.hasOpenDialog() {
			a.openCreateForm()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyR, a.refreshActiveView)
	ui.Shortcut(ui.Cmd, ui.Key1, func() { a.shortcutNavigate(pageContainers) })
	ui.Shortcut(ui.Cmd, ui.Key2, func() { a.shortcutNavigate(pageCompose) })
	ui.Shortcut(ui.Cmd, ui.Key3, func() { a.shortcutNavigate(pageImages) })
	ui.Shortcut(ui.Cmd, ui.Key4, func() { a.shortcutNavigate(pageVolumes) })
	ui.Shortcut(ui.Cmd, ui.Key5, func() { a.shortcutNavigate(pageBuilds) })
	ui.Shortcut(ui.Cmd, ui.Key6, func() { a.shortcutNavigate(pageNetworks) })
	ui.Shortcut(ui.Cmd, ui.Key7, func() { a.shortcutNavigate(pageEvents) })
	ui.Shortcut(ui.Cmd, ui.Key8, func() { a.shortcutNavigate(pageStorage) })
	ui.Shortcut(0, ui.KeyEscape, a.escapeBack)
}

func (a *App) shortcutNavigate(p Page) {
	if a.hasOpenDialog() {
		return
	}
	a.navigate(p)
}

func (a *App) hasOpenDialog() bool {
	return a.confirm.Get() != nil ||
		a.create.Open.Get() ||
		a.rename.Open.Get() ||
		a.commit.Open.Get() ||
		a.update.Open.Get() ||
		a.volCreate.Open.Get() ||
		a.netCreate.Open.Get() ||
		a.imgTag.Open.Get() ||
		a.pullDlgOpen.Get() ||
		a.endpointDlg.Open.Get() ||
		a.palette.Open.Get()
}

func (a *App) refreshActiveView() {
	if a.hasOpenDialog() {
		return
	}
	a.RefreshStatus()
	switch a.page.Get() {
	case pageDetail:
		a.refreshDetail()
	case pageImageDetail:
		a.refreshImageDetail()
	case pageNetworkDetail:
		a.refreshNetworkDetail()
	default:
		a.refreshPage(a.page.Get())
	}
}

func (a *App) escapeBack() {
	if a.hasOpenDialog() {
		return
	}
	switch a.page.Get() {
	case pageDetail:
		a.backToContainers()
	case pageImageDetail:
		a.backToImages()
	case pageVolumeDetail:
		a.backToVolumes()
	case pageNetworkDetail:
		a.backToNetworks()
	}
}

type pageLang struct {
	page Page
	lang string
}

// mainPane draws the active page below the sidebar. DynamicOn tracks both
// active page and UI language so switching EN/中文 re-renders every view cleanly.
func (a *App) mainPane() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(14, 18), style.Gap(8)).Children(func() {
		a.noticeView()
		ui.DynamicOn(func() pageLang {
			return pageLang{page: a.page.Get(), lang: a.lang.Get()}
		}, func(pl pageLang) {
			switch pl.page {
			case pageCompose:
				a.composeView()
			case pageDetail:
				a.detailView()
			case pageImages:
				a.imagesView()
			case pageImageDetail:
				a.imageDetailView()
			case pageVolumes:
				a.volumesView()
			case pageVolumeDetail:
				a.volumeDetailView()
			case pageBuilds:
				a.buildsView()
			case pageNetworks:
				a.networksView()
			case pageNetworkDetail:
				a.networkDetailView()
			case pageEvents:
				a.eventsView()
			case pageStorage:
				a.storageView()
			default:
				a.containersView()
			}
		})
	})
}

// cycleTheme cycles System → Light → Dark appearance, inspired by Kiri's
// sidebar theme toggle.
func (a *App) cycleTheme() {
	next := mygo.ThemeLight
	switch a.themeSource.Get() {
	case mygo.ThemeSystem:
		next = mygo.ThemeLight
	case mygo.ThemeLight:
		next = mygo.ThemeDark
	default:
		next = mygo.ThemeSystem
	}
	a.themeSource.Set(next)
	if a.win != nil {
		mygo.Theme.SetSource(next)
	}
	a.persistSettings()
}

func themeGlyphAndLabel(src mygo.ThemeSource) (glyph, label, tip string) {
	switch src {
	case mygo.ThemeLight:
		return "sun", "Light", "Theme: Light (click for Dark)"
	case mygo.ThemeDark:
		return "moon", "Dark", "Theme: Dark (click for System)"
	default:
		return "monitor", "Auto", "Theme: System (click for Light)"
	}
}

// SidebarItem accepts live count badges and Sidebar reports selection
// changes so navigate can clean up streams when switching pages.
func (a *App) sidebar() {
	side := ui.Column().Style(style.Width(196), style.NoShrink(true), style.Height(style.Fill), style.Padding(12, 10, 8, 10), style.Gap(8), style.Background(style.Palette.Surface))
	side.Children(func() {
		// Brand header: uses the exact app icon (resources/icon.png) so the
		// Dock icon, tray icon, README logo and in-app logo stay identical.
		ui.Row().Style(style.Padding(2, 6, 4, 6), style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
			if a.logoBitmap != nil {
				ui.Image(a.logoBitmap).Style(style.Size(26, 26), style.NoShrink(true))
			} else {
				ui.Icon(icon.Must("box")).Style(style.Size(22, 22), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			}
			typography.Heading("Dockhand", 4).Style(style.SingleLine(true), style.FontWeight(700))
			ui.Spacer()
			button.IconButton("Quick Jump", "search", a.openCommandPalette).Key("sidebar-search").
				Style(style.Size(24), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted)).
				Tooltip("Quick Jump (⌘K / Ctrl+K)")
		})
		// The detail pages keep their own selection values ("detail", etc.), which
		// no sidebar item matches, so clicking "Containers" to go back fires
		// OnChange (a click on an already-selected item is otherwise a no-op).
		ui.Column().Style(style.Grow(1), style.Basis(0), style.Width(style.Fill), style.MinHeight(0)).Children(func() {
			ui.DynamicOn(a.lang.Get, func(lang string) {
				sb := ui.Sidebar(a.sidebarSel, func() {
					ui.SidebarSection("Docker", nil, func() {
						ui.SidebarItem(string(pageContainers), icon.Must("box"), tr(lang, "Containers")).Children(func() {
							a.sidebarCount(a.containersState, func() int { return len(a.containers.Get()) })
						})
						ui.SidebarItem(string(pageCompose), icon.Must("boxes"), tr(lang, "Compose")).Children(func() {
							a.sidebarCount(a.containersState, func() int { return len(composeProjectsOf(a.containers.Get())) })
						})
						ui.SidebarItem(string(pageImages), icon.Must("layers"), tr(lang, "Images")).Children(func() {
							a.sidebarCount(a.imagesState, func() int { return len(imageRowsOf(a.images.Get())) })
						})
						ui.SidebarItem(string(pageVolumes), icon.Must("database"), tr(lang, "Volumes")).Children(func() {
							a.sidebarCount(a.volumesState, func() int { return len(a.volumes.Get()) })
						})
						ui.SidebarItem(string(pageBuilds), icon.Must("hammer"), tr(lang, "Builds")).Children(func() {
							a.sidebarCount(a.buildsState, func() int { return len(a.builds.Get()) })
						})
						ui.SidebarItem(string(pageNetworks), icon.Must("network"), tr(lang, "Networks")).Children(func() {
							a.sidebarCount(a.networksState, func() int { return len(a.networks.Get()) })
						})
						ui.SidebarItem(string(pageEvents), icon.Must("activity"), tr(lang, "Events"))
						ui.SidebarItem(string(pageStorage), icon.Must("hard-drive"), tr(lang, "Storage"))
					})
				}).Style(style.Grow(1), style.Width(style.Fill)).Label("Views")
				sb.OnChange(func() {
					a.navigate(Page(a.sidebarSel.Get()))
				})
			})
		})

		// Sidebar footer: language and theme switches sit below the navigation
		// list so the brand title at the top never truncates.
		ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 4, 0, 4), style.Gap(4), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Dynamic(func() {
				langLabel := "EN"
				langTip := "Switch language to 简体中文"
				if a.lang.Get() == langZH {
					langLabel = "中文"
					langTip = "Switch language to English"
				}
				button.IconLabel(langLabel, "languages", a.toggleLang).Key("lang-toggle").Label("Toggle language").
					Style(style.Height(26), style.Padding(2, 6), style.FontSize(11.5), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted)).
					Tooltip(langTip)
			})
			ui.Spacer()
			ui.Dynamic(func() {
				lang := a.lang.Get()
				glyph, label, tip := themeGlyphAndLabel(a.themeSource.Get())
				button.IconLabel(tr(lang, label), glyph, a.cycleTheme).Key("theme-toggle").Label("Toggle theme").
					Style(style.Height(26), style.Padding(2, 6), style.FontSize(11.5), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted)).
					Tooltip(tip)
			})
		})
	})
}

// sidebarCount shows a badge with the list's size once it has loaded and is
// non-empty.
func (a *App) sidebarCount(state *ui.Signal[LoadState], count func() int) {
	// Avoid replaying Badge's entrance animation on unchanged refreshes.
	ui.DynamicOn(func() int {
		if state.Get() != LoadLoaded {
			return 0
		}
		return count()
	}, func(n int) {
		if n > 0 {
			display.Badge(strconv.Itoa(n), display.BadgeOptions{Variant: display.BadgeNeutral})
		}
	})
}

// statusBar shows the daemon connection state, its Docker and API version,
// the endpoint and the app version.
func (a *App) statusBar() {
	bar := ui.Row().Style(style.Height(36), style.NoShrink(true), style.Padding(0, 10), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0))
	bar.Children(func() {
		ui.Dynamic(func() {
			lang := a.lang.Get()
			switch a.daemonState.Get() {
			case DaemonUnreachable:
				display.Badge(tr(lang, "Daemon unreachable"), display.BadgeOptions{Variant: display.BadgeDanger}).Style(style.AlignSelf(style.Center))
			case DaemonConnected:
				display.StatusBadge(tr(lang, "Connected"), true).Style(style.AlignSelf(style.Center))
				meta := "Docker"
				if a.daemonVersion.Get() != "" {
					meta = "Docker " + a.daemonVersion.Get()
				}
				if a.daemonAPI.Get() != "" {
					meta += " · API " + a.daemonAPI.Get()
				}
				typography.Caption(meta).Style(style.SingleLine(true), style.NoShrink(true))
			default:
				display.StatusBadge(tr(lang, "Connecting…"), false).Style(style.AlignSelf(style.Center))
			}
			if host := a.Host(); host != "" {
				if engineLabel := friendlyDaemonName(host, a.systemInfo.Get().OperatingSystem); engineLabel != "" {
					display.Badge(engineLabel, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(style.AlignSelf(style.Center), style.Padding(1, 6))
				}
				ui.Text(tr(lang, "Docker daemon")+": "+host).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(host)
			}
		})
		button.IconButton("Switch daemon", "arrow-left-right", a.openEndpointSwitcher).Key("switch-daemon").Style(style.Size(22), style.BorderWidth(0), style.Background(style.Transparent)).Tooltip("Switch Docker daemon or context")
		ui.Spacer()
		ui.Dynamic(func() {
			lang := a.lang.Get()
			choice.Toggle(tr(lang, "Auto-refresh"), a.autoRefresh).Key("auto-refresh").OnChange(a.persistSettings).Style(style.NoShrink(true))
		})
		typography.Caption("Dockhand v" + a.version).Style(style.SingleLine(true))
	})
}

// noticeView shows the outcome of the last action until it is dismissed or
// another navigation happens.
func (a *App) noticeView() {
	ui.Dynamic(func() {
		n := a.notice.Get()
		if n.text == "" {
			return
		}

		mark := "circle-check"
		color := style.Palette.Success
		if n.err {
			mark = "circle-alert"
			color = style.Palette.Danger
		}
		row := ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(6, 10), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(color.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(color.Alpha(0.35)))
		row.Children(func() {
			ui.Icon(icon.Must(mark)).Style(style.Size(16, 16), style.TextColor(color))
			ui.Text(n.text).Style(style.FontSize(12.5), style.Grow(1), style.Basis(0))
			button.Ghost(tr(a.lang.Peek(), "Dismiss"), func() {
				a.notice.Set(notice{})
			}).Style(style.Height(22), style.Padding(2, 8), style.FontSize(11.5))
		})
	})
}

// errorState renders a load failure with the daemon endpoint, the resolved
// socket path and a Retry button.
func (a *App) errorState(title, msg string, unreachable bool, retry func()) {
	lang := a.lang.Peek()
	if unreachable {
		title = "Docker daemon unreachable"
	}
	layout.Panel(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(icon.Must("triangle-alert")).Style(style.Size(18, 18), style.TextColor(style.Palette.Danger))
			typography.Heading(tr(lang, title), 4).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true))
		})
		if msg != "" {
			ui.Text(msg).Style(style.FontSize(12.5), style.MaxWidth(640), style.LineHeight(1.35))
		}
		if host := a.Host(); host != "" {
			ui.Text(tr(lang, "Daemon endpoint: ")+host).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(host)
			if path := socketPath(host); path != host {
				ui.Text(tr(lang, "Socket: ")+path).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(path)
			}
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			button.Solid(tr(lang, "Retry"), retry)
		})
	}).Style(style.Width(style.Fill), style.MaxWidth(700), style.NoShrink(true))
}

// stateText keeps the state readable even without color.
func (a *App) stateText(state container.ContainerState) {
	label := string(state)
	variant := display.BadgeNeutral
	switch label {
	case "running":
		variant = display.BadgeSuccess
	case "paused", "restarting":
		variant = display.BadgeWarning
	case "dead":
		variant = display.BadgeDanger
	case "":
		label = "unknown"
	}
	display.Badge(tr(a.lang.Peek(), label), display.BadgeOptions{Variant: variant}).Style(style.AlignSelf(style.Center), style.Padding(1, 6))
}

// compactWindow changes only when the window crosses the layout breakpoint.
func compactWindow() *ui.Memo[bool] {
	size := ui.Current().Size()
	return ui.NewMemo(func() bool { return size.Get().Width < 950 })
}

// listToolbar keeps the search field mounted across refreshes and filter edits.
func (a *App) listToolbar(title string, filter *ui.Signal[string], state *ui.Signal[LoadState], refresh, actions func()) {
	lang := a.lang.Peek()
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		typography.Heading(tr(lang, title), 3).Style(style.SingleLine(true), style.NoShrink(true))
		ui.Spacer()
		if filter != nil {
			ph := tr(lang, "Filter "+strings.ToLower(title))
			input.SearchInput(filter, input.SearchInputOptions{Placeholder: ph}).Style(style.Width(200), style.MinWidth(120))
		}
		if actions != nil {
			actions()
		}
		button.RefreshButton(tr(lang, "Refresh"), func() bool { return state.Get() == LoadLoading }, refresh)
	})
}

// sectionHeading pairs the card title with its Lucide symbol.
func (a *App) sectionHeading(title, glyph string) {
	ui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
		ui.Icon(icon.Must(glyph)).Style(style.Size(16, 16), style.TextColor(style.Palette.Accent))
		typography.Heading(tr(a.lang.Peek(), title), 5).Style(style.SingleLine(true))
	})
}

// tableControlBar renders a single compact, fixed-height bar directly above a
// data table combining Select All, count/size metadata, and inline bulk actions
// so selecting rows never jumps the table vertically.
func (a *App) tableControlBar(
	selectKey string,
	visibleKeys []string,
	selected *ui.Signal[map[string]bool],
	countLabel string,
	extraMeta string,
	selectedCount func() int,
	bulkBusy *ui.Signal[bool],
	busyText string,
	bulkActions func(),
) {
	lang := a.lang.Peek()
	ui.Dynamic(func() {
		n := 0
		if selectedCount != nil {
			n = selectedCount()
		}
		busy := bulkBusy != nil && bulkBusy.Get()
		bg := style.Palette.Surface
		border := style.Palette.Border
		if n > 0 {
			bg = style.Palette.Accent.Alpha(0.10)
			border = style.Palette.Accent.Alpha(0.32)
		}
		ui.Row().Style(
			style.Width(style.Fill), style.MinHeight(38), style.NoShrink(true),
			style.Padding(6, 10), style.Radius(8), style.Gap(8),
			style.Align(style.Center),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
		).Children(func() {
			if len(visibleKeys) > 0 && selected != nil {
				a.selectAllControl(selectKey, visibleKeys, selected)
				ui.Box().Style(style.Width(1), style.Height(14), style.AlignSelf(style.Center), style.NoShrink(true), style.Background(style.Palette.Border))
			}
			typography.Caption(countLabel).Style(style.AlignSelf(style.Center), style.NoShrink(true))
			if extraMeta != "" {
				typography.Caption(extraMeta).Style(style.AlignSelf(style.Center), style.NoShrink(true))
			}
			ui.Spacer()
			if n > 0 {
				display.Badge(trSelected(lang, n), display.BadgeOptions{Variant: display.BadgeNeutral}).Style(style.AlignSelf(style.Center), style.NoShrink(true))
				if busy {
					typography.Caption(tr(lang, busyText)).Style(style.AlignSelf(style.Center), style.NoShrink(true))
				} else if bulkActions != nil {
					bulkActions()
				}
			}
		})
	})
}

// selectAllControl renders a tri-state "Select all" / "Deselect all" toggle
// for the currently visible selectable row keys in a table.
func (a *App) selectAllControl(key string, visibleKeys []string, selected *ui.Signal[map[string]bool]) {
	if len(visibleKeys) == 0 {
		return
	}
	lang := a.lang.Peek()
	keys := append([]string(nil), visibleKeys...)
	ui.Dynamic(func() {
		sel := selected.Get()
		matched := 0
		for _, k := range keys {
			if sel[k] {
				matched++
			}
		}
		allSelected := matched == len(keys)
		glyph := "square"
		col := style.Palette.TextMuted
		label := tr(lang, "Select all")
		if allSelected {
			glyph = "square-check"
			col = style.Palette.Accent
			label = tr(lang, "Deselect all")
		} else if matched > 0 {
			glyph = "square-minus"
			col = style.Palette.Accent
		}
		button.IconLabel(label, glyph, func() {
			if allSelected {
				updateMap(selected, func(m map[string]bool) {
					for _, k := range keys {
						delete(m, k)
					}
				})
			} else {
				updateMap(selected, func(m map[string]bool) {
					for _, k := range keys {
						m[k] = true
					}
				})
			}
		}).Key(key).Style(
			style.Height(26), style.AlignSelf(style.Center), style.Padding(2, 6), style.Gap(5),
			style.FontSize(11.5), style.BorderWidth(0),
			style.Background(style.Transparent), style.TextColor(col),
		)
	})
}

// containerName returns the container's first name without Docker's leading slash.
func containerName(ct container.Summary) string {
	if len(ct.Names) == 0 {
		return ""
	}
	return strings.TrimPrefix(ct.Names[0], "/")
}

// displayContainerName is the container's name, or its short ID when it has none.
func displayContainerName(ct container.Summary) string {
	if name := containerName(ct); name != "" {
		return name
	}
	return shortID(ct.ID)
}

// shortID returns the first 12 characters of an ID.
func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
