package app

import (
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/network"

	"dockhand/internal/docker"
)

// networksView draws the network list.
func (a *App) networksView() {
	listToolbar("Networks", nil, a.networksState, a.RefreshNetworks, nil)

	ui.Dynamic(func() {
		switch a.networksState.Get() {
		case LoadIdle:
			ui.Text("Networks have not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Loading networks…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load networks", a.networksErr.Get(), a.networksErrKind.Get() == docker.KindUnavailable, a.retry(pageNetworks))
		case LoadLoaded:
			a.networkTable()
		}
	})
}

// networkTable renders the loaded networks as a table.
func (a *App) networkTable() {
	typography.Caption(plural(len(a.networks.Get()), "network", "networks")).Style(s.NoShrink(true))
	if len(a.networks.Get()) == 0 {
		feedback.EmptyState("network", "No networks", "There are no networks on this Docker daemon.", "", nil)
		return
	}

	rows := a.networks.Get()
	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 88},
		{Title: "Driver", Width: 88},
		{Title: "Scope", Width: 78},
		{Title: "ID", Width: 112},
		{Title: "Created", Width: 172},
	}
	data.DataTable("Networks", rows, func(n network.Summary) string { return n.ID }, cols, func(n network.Summary, col int) {
		switch col {
		case 0:
			ui.Text(n.Name).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Ellipsis("…")).Tooltip(n.Name)
		case 1:
			ui.Text(n.Driver).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 2:
			ui.Text(n.Scope).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 3:
			ui.Text(shortID(n.ID)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(n.ID)
		case 4:
			created := ""
			if !n.Created.IsZero() {
				created = formatTime(n.Created)
			} else {
				created = "—"
			}
			ui.Text(created).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
	}, data.DataTableOptions[string]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}
