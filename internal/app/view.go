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
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
)

// view builds the window: a sidebar, the active page and the status bar,
// with the confirmation and Run-container dialogs on top.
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
	a.confirmDialog()
	a.createDialog()
}

// mainPane draws the active page below the sidebar. DynamicOn keeps the
// page view untracked so signals read while building one page's widgets do
// not rebuild the whole pane; each page manages its own reactivity.
func (a *App) mainPane() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(16, 16), style.Gap(12)).Children(func() {
		a.noticeView()
		ui.DynamicOn(a.page.Get, func(p Page) {
			switch p {
			case pageDetail:
				a.detailView()
			case pageImages:
				a.imagesView()
			case pageVolumes:
				a.volumesView()
			case pageNetworks:
				a.networksView()
			case pageEvents:
				a.eventsView()
			default:
				a.containersView()
			}
		})
	})
}

// SidebarItem accepts live count badges and Sidebar reports selection
// changes so navigate can clean up streams when switching pages.
func (a *App) sidebar() {
	side := ui.Column().Style(style.Width(180), style.NoShrink(true), style.Height(style.Fill), style.Padding(10, 8), style.Gap(8), style.Background(style.Palette.Surface))
	side.Children(func() {
		ui.Row().Style(style.Padding(2, 8, 2, 8), style.Align(style.Center), style.Gap(7)).Children(func() {
			ui.Icon(icon.Must("anchor")).Style(style.Size(20, 20), style.TextColor(style.Palette.Accent))
			typography.Heading("Dockhand", 4).Style(style.SingleLine(true))
			ui.Spacer()
			if a.version != "" {
				typography.Caption("v" + a.version).Style(style.SingleLine(true))
			}
		})
		// The detail page keeps its own selection value ("detail"), which no
		// sidebar item matches, so clicking "Containers" to go back fires
		// OnChange (a click on an already-selected item is otherwise a no-op).
		sb := ui.Sidebar(a.sidebarSel, func() {
			ui.SidebarSection("Docker", nil, func() {
				ui.SidebarItem(string(pageContainers), icon.Must("box"), "Containers").Children(func() {
					a.sidebarCount(a.containersState, func() int { return len(a.containers.Get()) })
				})
				ui.SidebarItem(string(pageImages), icon.Must("layers"), "Images").Children(func() {
					a.sidebarCount(a.imagesState, func() int { return len(imageRowsOf(a.images.Get())) })
				})
				ui.SidebarItem(string(pageVolumes), icon.Must("database"), "Volumes").Children(func() {
					a.sidebarCount(a.volumesState, func() int { return len(a.volumes.Get()) })
				})
				ui.SidebarItem(string(pageNetworks), icon.Must("network"), "Networks").Children(func() {
					a.sidebarCount(a.networksState, func() int { return len(a.networks.Get()) })
				})
				ui.SidebarItem(string(pageEvents), icon.Must("activity"), "Events")
			})
		}).Style(style.Grow(1)).Label("Views")
		sb.OnChange(func() {
			a.navigate(Page(a.sidebarSel.Get()))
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
			switch a.daemonState.Get() {
			case DaemonUnreachable:
				display.Badge("Daemon unreachable", display.BadgeOptions{Variant: display.BadgeDanger}).Style(style.AlignSelf(style.Center))
			case DaemonConnected:
				display.StatusBadge("Connected", true).Style(style.AlignSelf(style.Center))
				meta := "Docker"
				if a.daemonVersion.Get() != "" {
					meta = "Docker " + a.daemonVersion.Get()
				}
				if a.daemonAPI.Get() != "" {
					meta += " · API " + a.daemonAPI.Get()
				}
				typography.Caption(meta).Style(style.SingleLine(true), style.NoShrink(true))
			default:
				display.StatusBadge("Connecting…", false).Style(style.AlignSelf(style.Center))
			}
			if host := a.Host(); host != "" {
				ui.Text("Docker daemon: "+host).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(host)
			}
		})
		ui.Spacer()
		choice.Toggle("Auto-refresh", a.autoRefresh).Key("auto-refresh").Style(style.NoShrink(true))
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
			button.Ghost("Dismiss", func() {
				a.notice.Set(notice{})
			}).Style(style.Height(22), style.Padding(2, 8), style.FontSize(11.5))
		})
	})
}

// errorState renders a load failure with the daemon endpoint, the resolved
// socket path and a Retry button.
func (a *App) errorState(title, msg string, unreachable bool, retry func()) {
	if unreachable {
		title = "Docker daemon unreachable"
	}
	layout.Panel(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Icon(icon.Must("triangle-alert")).Style(style.Size(18, 18), style.TextColor(style.Palette.Danger))
			typography.Heading(title, 4).Style(style.TextColor(style.Palette.Danger), style.SingleLine(true))
		})
		if msg != "" {
			ui.Text(msg).Style(style.FontSize(12.5), style.MaxWidth(640), style.LineHeight(1.35))
		}
		if host := a.Host(); host != "" {
			ui.Text("Daemon endpoint: "+host).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(host)
			if path := socketPath(host); path != host {
				ui.Text("Socket: "+path).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(path)
			}
		}
		ui.Row().Style(style.Gap(8)).Children(func() {
			button.Solid("Retry", retry)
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
	display.Badge(label, display.BadgeOptions{Variant: variant}).Style(style.AlignSelf(style.Center), style.Padding(1, 6))
}

// compactWindow changes only when the window crosses the layout breakpoint.
func compactWindow() *ui.Memo[bool] {
	size := ui.Current().Size()
	return ui.NewMemo(func() bool { return size.Get().Width < 950 })
}

// listToolbar keeps the search field mounted across refreshes and filter edits.
func listToolbar(title string, filter *ui.Signal[string], state *ui.Signal[LoadState], refresh, actions func()) {
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		typography.Heading(title, 3).Style(style.SingleLine(true), style.NoShrink(true))
		ui.Spacer()
		if filter != nil {
			input.SearchInput(filter, input.SearchInputOptions{Placeholder: "Filter " + strings.ToLower(title)}).Style(style.Width(220), style.MinWidth(110))
		}
		if actions != nil {
			actions()
		}
		button.RefreshButton("Refresh", func() bool { return state.Get() == LoadLoading }, refresh)
	})
}

// sectionHeading pairs the card title with its Lucide symbol.
func sectionHeading(title, glyph string) {
	ui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
		ui.Icon(icon.Must(glyph)).Style(style.Size(16, 16), style.TextColor(style.Palette.Accent))
		typography.Heading(title, 5).Style(style.SingleLine(true))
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
