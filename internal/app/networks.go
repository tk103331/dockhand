package app

import (
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// networksView draws the network list.
func (a *App) networksView(c *ui.Context) {
	t := c.Theme()
	a.listToolbar(c, "Networks", a.networksState == LoadLoading, a.RefreshNetworks)

	switch a.networksState {
	case LoadIdle:
		ui.Text(c, "Networks have not been loaded yet.").TextColor(t.TextMuted)
	case LoadLoading:
		ui.Text(c, "Loading networks…").TextColor(t.TextMuted)
	case LoadError:
		a.errorState(c, "Could not load networks", a.networksErr, a.networksErrKind == docker.KindUnavailable, a.retry(pageNetworks))
	case LoadLoaded:
		a.networkTable(c)
	}
}

// networkTable renders the loaded networks as a table.
func (a *App) networkTable(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, plural(len(a.networks), "network", "networks")).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
	if len(a.networks) == 0 {
		card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(6).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "No networks").FontSize(14).FontWeight(600)
			ui.Text(c, "There are no networks on this Docker daemon.").FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}

	rows := a.networks
	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 140},
		{Title: "Driver", Width: 96},
		{Title: "Scope", Width: 88},
		{Title: "ID", Width: 116},
		{Title: "Created", Width: 172},
	}
	a.networkList.Key = func(i int) any { return rows[i].ID }
	a.networkList.Label = func(i int) string { return "network " + rows[i].Name }
	ui.Table(c, &a.networkList, cols, len(rows), func(row, col int) {
		n := rows[row]
		switch col {
		case 0:
			ui.Text(c, n.Name).FontSize(12.5).FontWeight(550).SingleLine().Ellipsis("…").Tooltip(n.Name)
		case 1:
			ui.Text(c, n.Driver).FontSize(12).TextColor(t.TextMuted).SingleLine()
		case 2:
			ui.Text(c, n.Scope).FontSize(12).TextColor(t.TextMuted).SingleLine()
		case 3:
			ui.Text(c, shortID(n.ID)).FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(n.ID)
		case 4:
			created := ""
			if !n.Created.IsZero() {
				created = formatTime(n.Created)
			} else {
				created = "—"
			}
			ui.Text(c, created).FontSize(12).TextColor(t.TextMuted).SingleLine()
		}
	}).Grow(1)
}
