package app

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
)

// view builds the window: a custom title bar, a sidebar, the active page and
// the status bar, with the confirmation and modal dialogs on top.
func (a *App) view() {
	a.watchListQueries()
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background))
	root.Children(func() {
		a.titleBar()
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
		a.noticeDetailsDialog()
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
	return a.noticeDetails.Get() != nil || a.confirm.Get() != nil ||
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
	case pageComposeDetail:
		a.refreshComposeDetail()
	case pageImageDetail:
		a.refreshImageDetail()
	case pageVolumeDetail:
		a.refreshVolumeDetail()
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
	case pageBuilds:
		a.selectedBuildID.Set("")
	case pageDetail:
		a.backToContainers()
	case pageComposeDetail:
		a.backToCompose()
	case pageImageDetail:
		a.backToImages()
	case pageVolumeDetail:
		a.backToVolumes()
	case pageNetworkDetail:
		a.backToNetworks()
	}
}

type pageLang struct {
	revision int
	page     Page
	lang     string
}

// mainPane draws the active page below the sidebar. DynamicOn tracks both
// active page and UI language so switching EN/中文 re-renders every view cleanly.
func (a *App) mainPane() {
	compact := compactWindow()
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Dynamic(func() style.Attr {
		if compact.Get() {
			return style.Padding(10, 12)
		}
		return style.Padding(14, 18)
	}), style.Gap(8)).Children(func() {
		a.noticeView()
		ui.DynamicOn(func() pageLang {
			return pageLang{page: a.page.Get(), lang: a.lang.Get(), revision: a.detailRevision.Get()}
		}, func(pl pageLang) {
			switch pl.page {
			case pageCompose:
				a.composeView()
			case pageComposeDetail:
				a.composeDetailView()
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

// titleBar draws Dockhand's custom window title bar under the system window
// controls (traffic lights on macOS, caption buttons on Windows/Linux). Empty
// regions drag the window and double-click zooms/maximizes it, while the
// embedded controls keep their clicks.
func (a *App) titleBar() {
	c := ui.Current()
	bar := c.TitleBar()
	active := c.WindowActive()
	compact := compactWindow()

	shortcutHint := "Ctrl+K"
	if a.runtimeOS == "darwin" {
		shortcutHint = "⌘K"
	}

	ui.Row().Key("title-bar").Label("Title bar").DragWindow().Style(style.Dynamic(func() style.Attr {
		b := bar.Get()
		h := max(b.Height, float32(titleBarHeight))
		return style.Of(
			style.Width(style.Fill),
			style.Height(style.Length(h)),
			style.NoShrink(true),
			style.Padding(0, b.Right+12, 0, b.Left+12),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(style.Palette.Surface),
			style.BorderColor(style.Palette.Border),
			style.BorderWidth(0, 0, 1, 0),
		)
	})).Children(func() {
		// Brand cluster: uses the exact app icon (resources/icon.png) so the
		// Dock icon, tray icon, README logo and title bar stay identical.
		ui.Row().Style(style.Align(style.Center), style.Gap(7), style.NoShrink(true)).Children(func() {
			if a.logoBitmap != nil {
				ui.Image(a.logoBitmap).Style(style.Size(20, 20), style.NoShrink(true))
			} else {
				ui.Icon(icon.Must("box")).Style(style.Size(18, 18), style.TextColor(style.Palette.Accent), style.NoShrink(true))
			}
			ui.Text("Dockhand").Style(style.Dynamic(func() style.Attr {
				col := style.Palette.Text
				if !active.Get() {
					col = style.Palette.TextMuted
				}
				return style.Of(
					style.FontSize(13.5),
					style.FontWeight(700),
					style.SingleLine(true),
					style.NoShrink(true),
					style.TextColor(col),
				)
			}))
		})

		ui.Spacer()

		// Centered Quick Jump trigger pill.
		ui.Row().Key("titlebar-search").Role(ui.RoleButton).Focusable().
			Label(a.t("Quick Jump")).
			Tooltip(func() string { return tr(a.lang.Get(), "Quick Jump") + " (" + shortcutHint + ")" }).
			OnClick(a.openCommandPalette).
			Style(style.Dynamic(func() style.Attr {
				w := float32(260)
				if compact.Get() {
					w = 180
				}
				return style.Of(
					style.Width(style.Length(w)),
					style.Height(26),
					style.NoShrink(true),
					style.Padding(0, 8),
					style.Gap(6),
					style.Align(style.Center),
					style.Radius(6),
					style.BorderWidth(1),
					style.BorderColor(style.Palette.Border),
					style.Background(style.Palette.Background),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(style.Palette.SurfaceHover)),
				)
			})).
			Children(func() {
				ui.Icon(icon.Must("search")).Style(style.Size(13, 13), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
				ui.Text(func() string { return tr(a.lang.Get(), "Quick Jump") + "…" }).Style(
					style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.Basis(0),
				)
				ui.Text(shortcutHint).Style(
					style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true),
				)
			})

		ui.Spacer()

		// Right-side utility controls: language and theme switches.
		ui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
			ui.Dynamic(func() {
				langLabel := "EN"
				langTip := "Switch language to 简体中文"
				if a.lang.Get() == langZH {
					langLabel = "中文"
					langTip = "Switch language to English"
				}
				button.IconLabel(langLabel, "languages", a.toggleLang).Key("lang-toggle").Label("Toggle language").
					Style(
						style.Height(26), style.Padding(2, 7), style.Radius(6), style.FontSize(11.5),
						style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted),
						style.Hover(style.Background(style.Palette.SurfaceHover)),
					).
					Tooltip(langTip)
			})
			ui.Dynamic(func() {
				lang := a.lang.Get()
				glyph, label, tip := themeGlyphAndLabel(a.themeSource.Get())
				button.IconLabel(tr(lang, label), glyph, a.cycleTheme).Key("theme-toggle").Label("Toggle theme").
					Style(
						style.Height(26), style.Padding(2, 7), style.Radius(6), style.FontSize(11.5),
						style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted),
						style.Hover(style.Background(style.Palette.SurfaceHover)),
					).
					Tooltip(tr(lang, tip))
			})
		})
	})
}

// SidebarItem accepts live count badges and Sidebar reports selection
// changes so navigate can clean up streams when switching pages.
func (a *App) sidebar() {
	compact := compactWindow()
	side := ui.Column().Style(style.Width(func() style.Length {
		if compact.Get() {
			return 176
		}
		return 184
	}), style.NoShrink(true), style.Height(style.Fill), style.Padding(10, 5), style.Gap(8), style.Background(style.Palette.Surface))
	side.Children(func() {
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
						ui.SidebarItem(string(pageStorage), icon.Must("hard-drive"), tr(lang, "System"))
					})
				}).Style(style.Grow(1), style.Width(style.Fill)).Label("Views")
				sb.OnChange(func() {
					a.navigate(Page(a.sidebarSel.Get()))
				})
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
			ui.Text(strconv.Itoa(n)).Style(style.FontFeatures("tnum"), style.FontSize(11), style.FontWeight(550), style.TextColor(style.Palette.TextMuted), style.Background(style.Palette.TextMuted.Alpha(0.09)), style.Radius(6), style.Padding(2, 6), style.SingleLine(true))
		}
	})
}

// statusBar shows the daemon connection state, its Docker and API version,
// the endpoint and the app version.
func (a *App) statusBar() {
	bar := ui.Row().Style(style.Height(36), style.NoShrink(true), style.Padding(0, 10), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0))
	bar.Children(func() {
		ui.Row().Style(style.Grow(1), style.Basis(0), style.Align(style.Center), style.Gap(8)).Children(func() {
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
					ui.Text(tr(lang, "Docker daemon")+": "+host).Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(host)
				}
			})
		})
		button.IconButton("Switch daemon", "arrow-left-right", a.openEndpointSwitcher).Key("switch-daemon").Style(style.Size(22), style.BorderWidth(0), style.Background(style.Transparent)).Tooltip(a.t("Switch Docker daemon"))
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
		lang := a.lang.Get()

		mark := "circle-check"
		color := style.Palette.Success
		if n.err {
			mark = "circle-alert"
			color = style.Palette.Danger
		}
		row := ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(6, 10), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(color.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(color.Alpha(0.35)))
		row.Children(func() {
			ui.Icon(icon.Must(mark)).Style(style.Size(16, 16), style.TextColor(color))
			ui.Text(n.text).Selectable().Style(style.FontSize(12.5), style.Grow(1), style.Basis(0), style.SingleLine(true), style.Ellipsis("…")).Tooltip(n.text)
			if n.err || n.details != "" {
				button.Outline(tr(lang, "Details"), func() { a.noticeDetails.Set(&n) }).Key("notice-details").Style(style.Height(24), style.Padding(2, 8), style.FontSize(12), style.NoShrink(true))
			}
			button.Ghost(tr(lang, "Dismiss"), func() {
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
			ui.Text(tr(lang, msg)).Selectable().Style(style.FontSize(12.5), style.Width(style.Fill), style.LineHeight(1.35))
		}
		if host := a.Host(); host != "" {
			ui.Text(tr(lang, "Daemon endpoint: ")+host).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(host)
			if path := socketPath(host); path != host {
				ui.Text(tr(lang, "Socket: ")+path).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(path)
			}
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			button.Solid(tr(lang, "Retry"), retry)
			if unreachable {
				button.Outline(tr(lang, "Switch daemon"), a.openEndpointSwitcher)
			}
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
	statusTag(tr(a.lang.Peek(), label), variant)
}

// Use a steady label in live tables. The color is a secondary cue.
func statusTag(label string, variant display.BadgeVariant) {
	color := style.Palette.TextMuted
	switch variant {
	case display.BadgeSuccess:
		color = style.Palette.Success
	case display.BadgeDanger:
		color = style.Palette.Danger
	case display.BadgeWarning:
		color = style.Palette.Warning
	}
	ui.Row().Style(style.Align(style.Center), style.Gap(4), style.Radius(5), style.Padding(3, 5), style.Background(color.Alpha(0.11)), style.MaxWidth(style.Fill)).Children(func() {
		ui.Box().Style(style.Size(6), style.NoShrink(true), style.Radius(3), style.Background(color))
		ui.Text(label).Style(style.FontWeight(550), style.FontSize(11.5), style.SingleLine(true), style.Ellipsis("…")).Tooltip(label)
	})
}

// compactWindow changes only when the window crosses the layout breakpoint.
func compactWindow() *ui.Memo[bool] {
	size := ui.Current().Size()
	return ui.NewMemo(func() bool { return size.Get().Width < 950 })
}

// The full resource tables need about 750 DIP plus the sidebar and gutters.
func compactTable() *ui.Memo[bool] {
	size := ui.Current().Size()
	return ui.NewMemo(func() bool { return size.Get().Width < 1000 })
}

// Register Find with the mounted field so changing tabs also changes its target.
func filterField(query *ui.Signal[string], placeholder string) ui.Element {
	field := ui.SearchField(query)
	field.Placeholder(placeholder)
	field.Label(placeholder).KeyShortcuts(ui.Cmd, ui.KeyF).Tooltip(placeholder + "  " + ui.ShortcutText(ui.Cmd, ui.KeyF))
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		field.Focus()
		field.SetTextSelection(0, utf8.RuneCountInString(query.Peek()))
	})
	return field.Element.Style(style.Height(30), style.FontSize(12.5), style.Radius(7))
}

// Allow room for a full UTC timestamp, including table cell padding.
const tableTimeWidth float32 = 182

func tableTimestamp(text string) {
	ui.Text(text).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(text)
}

// Copy the original identifier even when the table displays an abbreviated name.
func copyNameAction(lang, key, name string) {
	c := ui.Current()
	copied := ui.NewSignal(false)
	stop := func() {}
	ui.OnCleanup(func() { stop() })
	label := tr(lang, "Copy name")
	ui.Dynamic(func() {
		glyph := "copy"
		if copied.Get() {
			glyph = "check"
		}
		button.IconButton(label, glyph, func() {
			c.WriteClipboard(name)
			copied.Set(true)
			stop()
			stop = c.After(1500*time.Millisecond, func() { copied.Set(false) })
		}).Key(key).Tooltip(label+"\n"+name).Style(style.Size(26, 25), style.NoShrink(true), style.Background(style.Transparent), style.BorderWidth(0))
	})
}

// Empty lists keep the same bounds as a populated table.
func listEmpty(glyph, title, body, action string, run func()) {
	ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Basis(0), style.MinHeight(0), style.Justify(style.Center), style.Align(style.Center), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border)).Children(func() {
		feedback.EmptyState(glyph, title, body, action, run)
	})
}

// Keep the search field mounted when controls move onto a second line.
func (a *App) listToolbar(title, glyph string, filter *ui.Signal[string], state *ui.Signal[LoadState], refresh, filters, actions func()) {
	lang := a.lang.Peek()
	size := ui.Current().Size()
	stacked := ui.NewMemo(func() bool { return filters != nil && size.Get().Width < 1050 })
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Gap(8), style.Wrap(stacked)).Children(func() {
		pageHeading(tr(lang, title), glyph)
		ui.Spacer()
		if filter != nil {
			ui.Row().Style(style.Align(style.Center), style.Gap(8), style.Dynamic(func() style.Attr {
				if stacked.Get() {
					return style.Of(style.Order(1), style.Width(style.Fill))
				}
				return style.Width(style.Auto)
			})).Children(func() {
				ph := tr(lang, "Filter "+strings.ToLower(title))
				filterField(filter, ph).Style(style.Width(200), style.MinWidth(135), style.Grow(1))
				if filters != nil {
					filters()
				}
			})
		}
		if actions != nil {
			actions()
		}
		refreshButton(lang, func() bool { return state.Get() == LoadLoading }, refresh)
	})
}

func detailHeading[T ui.StringValue](name T, glyph string) {
	ui.Icon(icon.Must(glyph)).Style(style.Size(18), style.TextColor(style.Palette.Accent), style.NoShrink(true))
	ui.Text(name).Style(style.FontSize(17), style.FontWeight(650), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1), style.Basis(0)).Tooltip(name)
}

func (a *App) projectLink(key, project string) {
	label := "Compose: " + project
	ui.ButtonBase().OnClick(func() { a.openCompose(project) }).Key(key).Label(label).Tooltip(label).
		Style(style.Align(style.Center), style.Gap(4), style.MaxWidth(165), style.Height(23), style.Padding(1, 6), style.Radius(5), style.Background(style.Palette.Accent.Alpha(0.09)), style.Cursor(style.CursorPointer), style.Hover(style.Background(style.Palette.Accent.Alpha(0.16)))).Children(func() {
		ui.Icon(icon.Must("boxes")).Style(style.Size(13), style.NoShrink(true), style.TextColor(style.Palette.Accent))
		compact := compactWindow()
		ui.Show(func() bool { return !compact.Get() }, func() {
			ui.Text(project).Style(style.FontSize(11.5), style.FontWeight(550), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(style.Palette.Accent))
		})
	})
}

func pageHeading(title, glyph string) {
	ui.Row().Style(style.Gap(7), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		ui.Icon(icon.Must(glyph)).Style(style.Size(18), style.TextColor(style.Palette.Accent))
		ui.Text(title).Style(style.FontSize(18), style.FontWeight(680), style.SingleLine(true))
	})
}

func refreshButton(lang string, busy func() bool, run func()) ui.Element {
	label := tr(lang, "Refresh")
	return button.IconButton(label, "refresh-cw", run).Disabled(busy).Style(style.Size(30), style.NoShrink(true)).Tooltip(label)
}

// Secondary commands keep their accessible names when there is only room for icons.
func secondaryAction(label, glyph, key string, run func()) {
	ui.Show(compactWindow(), func() {
		button.IconButton(label, glyph, run).Key(key).Style(style.Size(27), style.NoShrink(true), style.BorderWidth(0), style.Background(style.Transparent)).Tooltip(label)
	}, func() {
		button.IconLabel(label, glyph, run).Key(key).Style(style.Height(26), style.Padding(1, 5), style.Gap(4), style.FontSize(12), style.BorderWidth(0), style.Background(style.Transparent)).Tooltip(label)
	})
}

// sectionHeading pairs the card title with its Lucide symbol.
func (a *App) sectionHeading(title, glyph string) {
	ui.Row().Style(style.Align(style.Center), style.Gap(6), style.MinWidth(0)).Children(func() {
		ui.Icon(icon.Must(glyph)).Style(style.Size(16, 16), style.TextColor(style.Palette.Accent))
		ui.Text(tr(a.lang.Peek(), title)).Style(style.FontSize(13.5), style.FontWeight(650), style.SingleLine(true), style.Ellipsis("…"))
	})
}

// Preserve the viewport across refresh, resize and detail navigation. A new
// query or sort starts at the first row, even if the old list was scrolled.
func (a *App) watchListQueries() {
	watch := func(page Page, query, usage *ui.Signal[string], order *ui.Signal[ui.SortOrder]) {
		scroll := a.listScroll[page]
		reset := func(string, string) { scroll.ScrollTo(0, 0) }
		ui.Watch(query.Get, reset)
		if usage != nil {
			ui.Watch(usage.Get, reset)
		}
		if order != nil {
			ui.Watch(order.Get, func(ui.SortOrder, ui.SortOrder) { scroll.ScrollTo(0, 0) })
		}
	}
	watch(pageContainers, a.containerFilter, a.containerStateFilter, a.containerSort)
	ui.Watch(a.hideComposeContainers.Get, func(bool, bool) { a.listScroll[pageContainers].ScrollTo(0, 0) })
	watch(pageImages, a.imageFilter, a.imageUsageFilter, a.imageSort)
	watch(pageVolumes, a.volumeFilter, a.volumeUsageFilter, a.volumeSort)
	watch(pageNetworks, a.networkFilter, nil, a.networkSort)
	watch(pageBuilds, a.buildFilter, a.buildStatusFilter, a.buildSort)
	watch(pageCompose, a.composeFilter, nil, nil)
}

// appTable renders a framed MyGo table with full-row hover highlighting, subtle
// row hairlines, and click/keyboard row selection highlighting across all pages.
func appTable[T any, K comparable](
	label string,
	scroll *ui.ScrollState,
	items []T,
	key func(T) K,
	cols []ui.TableColumn,
	cell func(item T, col int),
	sortOrder *ui.Signal[ui.SortOrder],
	selected *ui.Signal[K],
	activate func(T),
	compactOmit ...string,
) ui.Element {
	if selected == nil {
		selected = ui.NewSignal(*new(K))
	}
	return ui.Column().Role(ui.RoleGroup).Label(label).Style(
		style.Width(style.Fill),
		style.Background(style.Palette.Background),
		style.BorderWidth(1),
		style.BorderColor(style.Palette.Border),
		style.Radius(8),
		style.Overflow(style.Clip),
	).Children(func() {
		compact := compactTable()
		ui.DynamicOn(func() bool { return len(compactOmit) > 0 && compact.Get() }, func(narrow bool) {
			columns := cols
			render := cell
			if narrow {
				// MyGo passes the visible column index. Map it back to the original renderer.
				var indices []int
				columns = nil
				for i, col := range cols {
					if !slices.Contains(compactOmit, col.ID) {
						indices = append(indices, i)
						columns = append(columns, col)
					}
				}
				render = func(item T, col int) { cell(item, indices[col]) }
			}
			tb := ui.Table(items, key, columns, render).Label(label).RowHeight(36)
			tb.HeaderCell(func(el ui.Element, _ int) { el.Style(style.Background(style.Palette.Surface)) })
			if activate != nil {
				tb.OnActivate(activate)
			}
			tb.Style(style.Width(style.Fill), style.Grow(1), style.Basis(0), style.MinHeight(0))
			tb.Select(selected)
			tb.Rows.TrackScroll(scroll)
			tb.Rows.RowStyle(style.Of(
				style.Hover(style.Background(style.Palette.SurfaceHover)),
				style.BorderColor(style.Palette.Border.Alpha(0.45)),
				style.BorderWidth(0, 0, 1, 0),
			))
			tb.Rows.SelectionColor(style.Palette.Accent.Alpha(0.14))
			tb.Rows.SelectionTextColor(style.Palette.Text)
			if sortOrder != nil {
				tb.Sort(sortOrder)
			}
		})
	})
}

func bulkAction(label, glyph, key string, danger bool, run func()) {
	size := ui.Current().Size()
	ui.Show(func() bool { return size.Get().Width < 1070 }, func() {
		btn := button.IconButton(label, glyph, run).Key(key).Tooltip(label).Style(style.Size(26), style.NoShrink(true), style.Background(style.Transparent), style.BorderWidth(0))
		if danger {
			btn.Style(style.TextColor(style.Palette.Danger))
		}
	}, func() {
		makeBtn := button.Outline[string]
		if danger {
			makeBtn = button.Destructive[string]
		}
		makeBtn(label, run).Key(key).Style(style.Height(26), style.AlignSelf(style.Center), style.Padding(2, 8), style.FontSize(11.5))
	})
}

// Count only visible keys, the same scope as Select All and bulk actions.
func (a *App) tableControlBar(
	selectKey string,
	visibleKeys []string,
	selected *ui.Signal[map[string]bool],
	countLabel string,
	extraMeta string,
	bulkBusy *ui.Signal[bool],
	busyText string,
	bulkActions func(),
) {
	lang := a.lang.Peek()
	ui.Dynamic(func() {
		n := 0
		sel := selected.Get()
		for _, k := range visibleKeys {
			if sel[k] {
				n++
			}
		}
		busy := bulkBusy != nil && bulkBusy.Get()
		bg := style.Transparent
		border := style.Transparent
		if n > 0 {
			bg = style.Palette.Accent.Alpha(0.10)
			border = style.Palette.Accent.Alpha(0.32)
		}
		ui.Row().Style(
			style.Width(style.Fill), style.MinHeight(32), style.NoShrink(true), style.Wrap(true),
			style.Padding(2, 4), style.Radius(6), style.Gap(8),
			style.Align(style.Center),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
		).Children(func() {
			if len(visibleKeys) > 0 && selected != nil {
				a.selectAllControl(selectKey, visibleKeys, selected, n)
				ui.Box().Style(style.Width(1), style.Height(14), style.AlignSelf(style.Center), style.NoShrink(true), style.Background(style.Palette.Border))
			}
			typography.Caption(countLabel).Style(style.AlignSelf(style.Center), style.NoShrink(true))
			if extraMeta != "" && n == 0 {
				typography.Caption(extraMeta).Style(style.AlignSelf(style.Center), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0)).Tooltip(extraMeta)
			}
			ui.Spacer()
			if n > 0 {
				ui.Text(trSelected(lang, n)).Style(style.FontWeight(600), style.TextColor(style.Palette.Accent), style.FontSize(12), style.SingleLine(true), style.NoShrink(true))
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
func (a *App) selectAllControl(key string, keys []string, selected *ui.Signal[map[string]bool], matched int) {
	lang := a.lang.Peek()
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
