package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

// filteredVolumes returns the volumes matching the filter box.
func (a *App) filteredVolumes() []volume.Volume {
	q := strings.ToLower(strings.TrimSpace(a.volumeFilter.Get()))
	if q == "" {
		return a.volumes.Get()
	}
	out := make([]volume.Volume, 0, len(a.volumes.Get()))
	for _, v := range a.volumes.Get() {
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
func (a *App) volumesView() {
	listToolbar("Volumes", a.volumeFilter, a.volumesState, a.RefreshVolumes, nil)

	ui.Dynamic(func() {
		switch a.volumesState.Get() {
		case LoadIdle:
			ui.Text("Volumes have not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Loading volumes…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load volumes", a.volumesErr.Get(), a.volumesErrKind.Get() == docker.KindUnavailable, a.retry(pageVolumes))
		case LoadLoaded:
			a.volumeTable()
		}
	})
}

// volumeTable renders the loaded volumes as a table.
func (a *App) volumeTable() {
	rows := a.filteredVolumes()
	label := plural(len(rows), "volume", "volumes")
	if a.volumeFilter.Get() != "" && len(a.volumes.Get()) > 0 {
		label = fmt.Sprintf("%d of %s", len(rows), plural(len(a.volumes.Get()), "volume", "volumes"))
	}
	typography.Caption(label).Style(s.NoShrink(true))

	if len(a.volumes.Get()) == 0 {
		feedback.EmptyState("database", "No volumes", "There are no volumes on this Docker daemon.", "", nil)
		return
	}

	if len(rows) == 0 {
		feedback.EmptyState("search", "No volumes match the filter.", "", "Clear filter", func() { a.volumeFilter.Set("") })
		return
	}

	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 92},
		{Title: "Driver", Width: 88},
		{Title: "Size", Width: 90, Align: s.End},
		{Title: "Created", Width: 172},
		{Title: "Actions", Width: 88, Fixed: true},
	}
	data.DataTable("Volumes", rows, func(v volume.Volume) string { return v.Name }, cols, func(v volume.Volume, col int) {
		switch col {
		case 0:
			el := ui.Text(v.Name).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Ellipsis("…")).Tooltip(v.Name)
			if v.Mountpoint != "" {
				el.Tooltip(v.Name + "\n" + v.Mountpoint)
			}
		case 1:
			ui.Text(v.Driver).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 2:
			size := volumeSizeLabel(v)
			el := ui.Text(size).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			if size == "—" {
				el.Tooltip("The daemon did not report a size for this volume")
			}
		case 3:
			ui.Text(formatTimeRFC3339(v.CreatedAt)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 4:
			ui.Dynamic(func() {
				if pending := a.pendingVolumes.Get()[v.Name]; pending != "" {
					ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					return
				}
				name := v.Name
				actionButton(false, actionRemove, "vol-remove:"+name, func() { a.askRemoveVolume(name) })
			})
		}
	}, data.DataTableOptions[string]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

// askRemoveVolume opens a confirmation before removing a volume.
func (a *App) askRemoveVolume(name string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove volume %q?", name),
		Body:        "This permanently deletes the volume and the data it holds. Volumes in use by a container cannot be removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeVolume(name) },
	})
}

// removeVolume deletes a volume off the UI thread and refreshes the list.
func (a *App) removeVolume(name string) {
	if _, busy := a.pendingVolumes.Get()[name]; busy {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	updateMap(a.pendingVolumes, func(m map[string]string) { m[name] = "Removing" })
	a.notice.Set(notice{})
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
			updateMap(a.pendingVolumes, func(m map[string]string) { delete(m, name) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: fmt.Sprintf("Could not remove volume %s: %s", name, docker.UserMessage(err)), err: true})
			} else {
				a.notice.Set(notice{text: "Removed volume " + name + "."})
			}
			a.RefreshVolumes()
		})
	})
}
