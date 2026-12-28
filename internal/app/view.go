package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
)

// view builds one frame of the window. It only reads state; side effects run
// from handled actions (Clicked, Changed, OnClick) after built input is
// processed.
func (a *App) view(c *ui.Context) {
	t := c.Theme()
	root := ui.Column(c).Fill().Background(t.Background)
	root.Children(func() {
		ui.Row(c).Grow(1).Basis(0).Children(func() {
			a.sidebar(c)
			ui.Box(c).Width(1).FillHeight().Shrink(0).Background(t.Border)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
				a.mainPane(c)
			})
		})
		a.statusBar(c)
	})
	a.confirmDialog(c)
	a.createDialog(c)
}

// mainPane draws the active page below the sidebar.
func (a *App) mainPane(c *ui.Context) {
	ui.Column(c).Fill().Padding(16, 16).Gap(12).Children(func() {
		a.noticeView(c)
		switch a.page {
		case pageDetail:
			a.detailView(c)
		case pageImages:
			a.imagesView(c)
		case pageVolumes:
			a.volumesView(c)
		case pageNetworks:
			a.networksView(c)
		case pageEvents:
			a.eventsView(c)
		default:
			a.containersView(c)
		}
	})
}

// sidebar lists the views and shows their counts once loaded.
func (a *App) sidebar(c *ui.Context) {
	t := c.Theme()
	side := ui.Column(c).Width(172).Shrink(0).FillHeight().Padding(10, 8).Gap(8).Background(t.Surface)
	side.Children(func() {
		ui.Row(c).Padding(2, 8, 2, 8).AlignItems(ui.Center).Gap(7).Children(func() {
			ui.Text(c, "Dockhand").FontSize(14).FontWeight(700).SingleLine()
			ui.Spacer(c)
			if a.version != "" {
				ui.Text(c, "v"+a.version).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
		})
		// The detail page keeps its own selection value ("detail"), which no
		// sidebar item matches, so clicking "Containers" to go back fires
		// Changed (a click on an already-selected item is otherwise a no-op).
		sel := string(a.page)
		sb := ui.Sidebar(c, &sel, func() {
			ui.SidebarSection(c, "Docker", nil, func() {
				ui.SidebarItem(c, string(pageContainers), nil, "Containers").Children(func() {
					if a.containersState == LoadLoaded && len(a.containers) > 0 {
						ui.Badge(c, strconv.Itoa(len(a.containers)))
					}
				})
				ui.SidebarItem(c, string(pageImages), nil, "Images").Children(func() {
					if a.imagesState == LoadLoaded && len(a.images) > 0 {
						ui.Badge(c, strconv.Itoa(len(imageRowsOf(a.images))))
					}
				})
				ui.SidebarItem(c, string(pageVolumes), nil, "Volumes").Children(func() {
					if a.volumesState == LoadLoaded && len(a.volumes) > 0 {
						ui.Badge(c, strconv.Itoa(len(a.volumes)))
					}
				})
				ui.SidebarItem(c, string(pageNetworks), nil, "Networks").Children(func() {
					if a.networksState == LoadLoaded && len(a.networks) > 0 {
						ui.Badge(c, strconv.Itoa(len(a.networks)))
					}
				})
				ui.SidebarItem(c, string(pageEvents), nil, "Events")
			})
		}).Grow(1).Label("Views")
		if sb.Changed() {
			a.navigate(Page(sel))
		}
	})
}

// statusBar shows the daemon connection state, its Docker and API version,
// the endpoint and the app version.
func (a *App) statusBar(c *ui.Context) {
	t := c.Theme()
	bar := ui.Row(c).Height(26).Shrink(0).Padding(0, 10).Gap(8).AlignItems(ui.Center).
		Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
	bar.Children(func() {
		color := t.TextMuted
		label := "Connecting…"
		switch a.daemonState {
		case DaemonConnected:
			color = t.Success
			label = "Connected"
		case DaemonUnreachable:
			color = t.Danger
			label = "Daemon unreachable"
		}
		ui.Box(c).Size(8, 8).Radius(4).Background(color).Shrink(0)
		ui.Text(c, label).FontSize(11.5).FontWeight(500).TextColor(color).SingleLine()
		if a.daemonState == DaemonConnected {
			meta := "Docker"
			if a.daemonVersion != "" {
				meta = "Docker " + a.daemonVersion
			}
			if a.daemonAPI != "" {
				meta += " · API " + a.daemonAPI
			}
			ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
		if host := a.Host(); host != "" {
			ui.Text(c, "Docker daemon: "+host).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Ellipsis("…").Tooltip(host)
		}
		ui.Spacer(c)
		ui.Checkbox(c.Key("auto-refresh"), &a.autoRefresh, "Auto-refresh").FontSize(11.5).Height(20)
		ui.Text(c, "Dockhand v"+a.version).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
	})
}

// noticeView shows the outcome of the last action until it is dismissed or
// another navigation happens.
func (a *App) noticeView(c *ui.Context) {
	n := a.notice
	if n.text == "" {
		return
	}
	t := c.Theme()
	color := t.Success
	if n.err {
		color = t.Danger
	}
	row := ui.Row(c).FillWidth().Shrink(0).Padding(6, 10).Radius(8).Gap(8).AlignItems(ui.Center).
		Background(color.Alpha(0.12)).Border(1, color.Alpha(0.35))
	row.Children(func() {
		ui.Text(c, n.text).FontSize(12.5).TextColor(color).Grow(1).Basis(0)
		if ui.Button(c, "Dismiss").Height(22).Padding(2, 8).Clicked() {
			a.notice = notice{}
		}
	})
}

// errorState renders a load failure with the daemon endpoint, the resolved
// socket path and a Retry button.
func (a *App) errorState(c *ui.Context, title, msg string, unreachable bool, retry func()) {
	t := c.Theme()
	if unreachable {
		title = "Docker daemon unreachable"
	}
	card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(8).Radius(10).
		Background(t.Surface).Border(1, t.Border).MaxWidth(700)
	card.Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(t.Danger).SingleLine()
		if msg != "" {
			ui.Text(c, msg).FontSize(12.5).MaxWidth(640).LineHeight(1.35)
		}
		if host := a.Host(); host != "" {
			ui.Text(c, "Daemon endpoint: "+host).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…").Tooltip(host)
			if path := socketPath(host); path != host {
				ui.Text(c, "Socket: "+path).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…").Tooltip(path)
			}
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.PrimaryButton(c, "Retry").OnClick(retry)
		})
	})
}

// stateText renders a container state in its color.
func (a *App) stateText(c *ui.Context, state container.ContainerState) {
	t := c.Theme()
	s := string(state)
	color := t.TextMuted
	switch s {
	case "running":
		color = t.Success
	case "paused", "restarting":
		color = t.Warning
	case "dead":
		color = t.Danger
	}
	if s == "" {
		s = "unknown"
	}
	ui.Text(c, s).FontSize(12).FontWeight(500).TextColor(color).SingleLine()
}

// containerListToolbar is the shared header of the list views: title, count
// badge, optional filter field, loading spinner and Refresh button.
func (a *App) listToolbar(c *ui.Context, title string, loading bool, refresh func()) {
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, title).FontSize(20).Bold().SingleLine()
		ui.Spacer(c)
		if loading {
			ui.Spinner(c).Size(14, 14)
		}
		ui.Button(c, "Refresh").OnClick(refresh)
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
