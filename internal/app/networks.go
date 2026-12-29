package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/network"

	"dockhand/internal/docker"
)

// networksView draws the network list.
func (a *App) networksView() {
	a.listToolbar("Networks", func() bool { return a.networksState.Get() == LoadLoading }, a.RefreshNetworks)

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
	ui.Text(plural(len(a.networks.Get()), "network", "networks")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	if len(a.networks.Get()) == 0 {
		card := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16, 18), s.Gap(6), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		card.Children(func() {
			ui.Text("No networks").Style(s.FontSize(14), s.FontWeight(600))
			ui.Text("There are no networks on this Docker daemon.").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		})
		return
	}

	rows := a.networks.Get()
	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 140},
		{Title: "Driver", Width: 96},
		{Title: "Scope", Width: 88},
		{Title: "ID", Width: 116},
		{Title: "Created", Width: 172},
	}
	ui.Table(rows, func(n network.Summary) string { return n.ID }, cols, func(n network.Summary, col int) {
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
	}).Style(s.Grow(1))
}
