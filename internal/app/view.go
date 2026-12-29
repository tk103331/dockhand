package app

import (
	"strconv"
	"strings"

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

// sidebar lists the views and shows their counts once loaded.
func (a *App) sidebar() {
	side := ui.Column().Style(style.Width(172), style.NoShrink(true), style.Height(style.Fill), style.Padding(10, 8), style.Gap(8), style.Background(style.Palette.Surface))
	side.Children(func() {
		ui.Row().Style(style.Padding(2, 8, 2, 8), style.Align(style.Center), style.Gap(7)).Children(func() {
			ui.Text("Dockhand").Style(style.FontSize(14), style.FontWeight(700), style.SingleLine(true))
			ui.Spacer()
			if a.version != "" {
				ui.Text("v"+a.version).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
		})
		// The detail page keeps its own selection value ("detail"), which no
		// sidebar item matches, so clicking "Containers" to go back fires
		// OnChange (a click on an already-selected item is otherwise a no-op).
		sb := ui.Sidebar(a.sidebarSel, func() {
			ui.SidebarSection("Docker", nil, func() {
				ui.SidebarItem(string(pageContainers), nil, "Containers").Children(func() {
					ui.Dynamic(func() {
						if a.containersState.Get() == LoadLoaded && len(a.containers.Get()) > 0 {
							ui.Badge(strconv.Itoa(len(a.containers.Get())))
						}
					})
				})
				ui.SidebarItem(string(pageImages), nil, "Images").Children(func() {
					ui.Dynamic(func() {
						if a.imagesState.Get() == LoadLoaded && len(a.images.Get()) > 0 {
							ui.Badge(strconv.Itoa(len(imageRowsOf(a.images.Get()))))
						}
					})
				})
				ui.SidebarItem(string(pageVolumes), nil, "Volumes").Children(func() {
					ui.Dynamic(func() {
						if a.volumesState.Get() == LoadLoaded && len(a.volumes.Get()) > 0 {
							ui.Badge(strconv.Itoa(len(a.volumes.Get())))
						}
					})
				})
				ui.SidebarItem(string(pageNetworks), nil, "Networks").Children(func() {
					ui.Dynamic(func() {
						if a.networksState.Get() == LoadLoaded && len(a.networks.Get()) > 0 {
							ui.Badge(strconv.Itoa(len(a.networks.Get())))
						}
					})
				})
				ui.SidebarItem(string(pageEvents), nil, "Events")
			})
		}).Style(style.Grow(1)).Label("Views")
		sb.OnChange(func() {
			a.navigate(Page(a.sidebarSel.Get()))
		})
	})
}

// statusBar shows the daemon connection state, its Docker and API version,
// the endpoint and the app version.
func (a *App) statusBar() {
	bar := ui.Row().Style(style.Height(26), style.NoShrink(true), style.Padding(0, 10), style.Gap(8), style.Align(style.Center), style.Background(style.Palette.Surface), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0))
	bar.Children(func() {
		ui.Dynamic(func() {
			color := style.Palette.TextMuted
			label := "Connecting…"
			switch a.daemonState.Get() {
			case DaemonConnected:
				color = style.Palette.Success
				label = "Connected"
			case DaemonUnreachable:
				color = style.Palette.Danger
				label = "Daemon unreachable"
			}
			ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(color), style.NoShrink(true))
			ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(500), style.TextColor(color), style.SingleLine(true))
			if a.daemonState.Get() == DaemonConnected {
				meta := "Docker"
				if a.daemonVersion.Get() != "" {
					meta = "Docker " + a.daemonVersion.Get()
				}
				if a.daemonAPI.Get() != "" {
					meta += " · API " + a.daemonAPI.Get()
				}
				ui.Text(meta).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
			}
			if host := a.Host(); host != "" {
				ui.Text("Docker daemon: "+host).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(host)
			}
			ui.Spacer()
			ui.Checkbox(a.autoRefresh, "Auto-refresh").Key("auto-refresh").Style(style.FontSize(11.5), style.Height(20))
			ui.Text("Dockhand v"+a.version).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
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

		color := style.Palette.Success
		if n.err {
			color = style.Palette.Danger
		}
		row := ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(6, 10), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(color.Alpha(0.12)), style.BorderWidth(1), style.BorderColor(color.Alpha(0.35)))
		row.Children(func() {
			ui.Text(n.text).Style(style.FontSize(12.5), style.TextColor(color), style.Grow(1), style.Basis(0))
			ui.Button("Dismiss").Style(style.Height(22), style.Padding(2, 8)).OnClick(func() {
				a.notice.Set(notice{})
			})
		})
	})
}

// errorState renders a load failure with the daemon endpoint, the resolved
// socket path and a Retry button.
func (a *App) errorState(title, msg string, unreachable bool, retry func()) {
	if unreachable {
		title = "Docker daemon unreachable"
	}
	card := ui.Column().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(16, 18), style.Gap(8), style.Radius(10), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.MaxWidth(700))
	card.Children(func() {
		ui.Text(title).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(style.Palette.Danger), style.SingleLine(true))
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
			ui.PrimaryButton("Retry").OnClick(retry)
		})
	})
}

// stateText renders a container state in its color.
func (a *App) stateText(state container.ContainerState) {
	s := string(state)
	color := style.Palette.TextMuted
	switch s {
	case "running":
		color = style.Palette.Success
	case "paused", "restarting":
		color = style.Palette.Warning
	case "dead":
		color = style.Palette.Danger
	}
	if s == "" {
		s = "unknown"
	}
	ui.Text(s).Style(style.FontSize(12), style.FontWeight(500), style.TextColor(color), style.SingleLine(true))
}

// listToolbar is the shared header of the list views: title, optional
// loading spinner and Refresh button.
func (a *App) listToolbar(title string, loading func() bool, refresh func()) {
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Gap(10)).Children(func() {
		ui.Text(title).Style(style.FontSize(20), style.FontWeight(style.Bold), style.SingleLine(true))
		ui.Spacer()
		ui.Show(loading, func() {
			ui.Spinner().Style(style.Width(14), style.Height(14))
		})
		ui.Button("Refresh").OnClick(refresh)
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
