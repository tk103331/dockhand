package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

// filteredVolumes returns the volumes matching the filter box.
func (a *App) filteredVolumes() []volume.Volume {
	q := strings.ToLower(strings.TrimSpace(a.volumeFilter))
	if q == "" {
		return a.volumes
	}
	out := make([]volume.Volume, 0, len(a.volumes))
	for _, v := range a.volumes {
		if strings.Contains(strings.ToLower(v.Name), q) || strings.Contains(strings.ToLower(v.Driver), q) {
			out = append(out, v)
		}
	}
	return out
}

// volumeSizeLabel renders the size the API reports in UsageData, or an em
// dash when the daemon does not provide it.
func volumeSizeLabel(v volume.Volume) string {
	if v.UsageData == nil || v.UsageData.Size < 0 {
		return "—"
	}
	return formatBytes(v.UsageData.Size)
}

// volumesView draws the volume list with filter and removal.
func (a *App) volumesView(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, "Volumes").FontSize(20).Bold().SingleLine()
		ui.Spacer(c)
		ui.SearchField(c, &a.volumeFilter).Placeholder("Filter volumes").Label("Filter volumes").Width(220)
		if a.volumesState == LoadLoading {
			ui.Spinner(c).Size(14, 14)
		}
		ui.Button(c, "Refresh").OnClick(a.RefreshVolumes)
	})

	switch a.volumesState {
	case LoadIdle:
		ui.Text(c, "Volumes have not been loaded yet.").TextColor(t.TextMuted)
	case LoadLoading:
		ui.Text(c, "Loading volumes…").TextColor(t.TextMuted)
	case LoadError:
		a.errorState(c, "Could not load volumes", a.volumesErr, a.volumesErrKind == docker.KindUnavailable, a.retry(pageVolumes))
	case LoadLoaded:
		a.volumeTable(c)
	}
}

// volumeTable renders the loaded volumes as a table.
func (a *App) volumeTable(c *ui.Context) {
	t := c.Theme()
	rows := a.filteredVolumes()
	label := plural(len(rows), "volume", "volumes")
	if a.volumeFilter != "" && len(a.volumes) > 0 {
		label = fmt.Sprintf("%d of %s", len(rows), plural(len(a.volumes), "volume", "volumes"))
	}
	ui.Text(c, label).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)

	if len(a.volumes) == 0 {
		card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(6).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "No volumes").FontSize(14).FontWeight(600)
			ui.Text(c, "There are no volumes on this Docker daemon.").FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}

	if len(rows) == 0 {
		card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(8).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "No volumes match the filter.").FontSize(13)
			ui.Button(c, "Clear filter").Height(24).Padding(2, 10).OnClick(func() { a.volumeFilter = "" })
		})
		return
	}

	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 140},
		{Title: "Driver", Width: 96},
		{Title: "Size", Width: 90, Align: ui.End},
		{Title: "Created", Width: 172},
		{Title: "Actions", Width: 96, Fixed: true},
	}
	a.volumeList.Key = func(i int) any { return rows[i].Name }
	a.volumeList.Label = func(i int) string { return "volume " + rows[i].Name }
	ui.Table(c, &a.volumeList, cols, len(rows), func(row, col int) {
		v := rows[row]
		switch col {
		case 0:
			el := ui.Text(c, v.Name).FontSize(12.5).FontWeight(550).SingleLine().Ellipsis("…").Tooltip(v.Name)
			if v.Mountpoint != "" {
				el.Tooltip(v.Name + "\n" + v.Mountpoint)
			}
		case 1:
			ui.Text(c, v.Driver).FontSize(12).TextColor(t.TextMuted).SingleLine()
		case 2:
			size := volumeSizeLabel(v)
			el := ui.Text(c, size).FontSize(12).TextColor(t.TextMuted).SingleLine()
			if size == "—" {
				el.Tooltip("The daemon did not report a size for this volume")
			}
		case 3:
			ui.Text(c, formatTimeRFC3339(v.CreatedAt)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		case 4:
			if pending := a.pendingVolumes[v.Name]; pending != "" {
				ui.Text(c, pending+"…").FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				return
			}
			name := v.Name
			a.smallActionButton(c, actionRemove, "vol-remove:"+name, true, func() { a.askRemoveVolume(name) })
		}
	}).Grow(1)
}

// askRemoveVolume opens a confirmation before removing a volume.
func (a *App) askRemoveVolume(name string) {
	a.confirm = &Confirm{
		Title:       fmt.Sprintf("Remove volume %q?", name),
		Body:        "This permanently deletes the volume and the data it holds. Volumes in use by a container cannot be removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeVolume(name) },
	}
}

// removeVolume deletes a volume off the UI thread and refreshes the list.
func (a *App) removeVolume(name string) {
	if _, busy := a.pendingVolumes[name]; busy {
		return
	}
	if a.engine == nil {
		a.notice = notice{text: "Docker is not configured: no engine is available.", err: true}
		return
	}
	a.pendingVolumes[name] = "Removing"
	a.notice = notice{}
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.RemoveVolume(ctx, name, false)
		a.post(func() {
			if a.closed {
				return
			}
			delete(a.pendingVolumes, name)
			if err != nil {
				a.noteDaemonError(err)
				a.notice = notice{text: fmt.Sprintf("Could not remove volume %s: %s", name, docker.UserMessage(err)), err: true}
			} else {
				a.notice = notice{text: "Removed volume " + name + "."}
			}
			a.RefreshVolumes()
		})
	})
}
