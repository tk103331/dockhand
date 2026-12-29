package app

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

// Container actions, as shown on the action buttons and used to pick the
// Engine call.
const (
	actionStart   = "Start"
	actionStop    = "Stop"
	actionRestart = "Restart"
	actionRemove  = "Remove"
)

// stopTimeoutSeconds is the grace period Docker gives a container to stop
// before it is killed.
const stopTimeoutSeconds = 10

// containersView draws the container list: search, table and per-row actions.
func (a *App) containersView() {
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text("Containers").Style(s.FontSize(20), s.FontWeight(s.Bold), s.SingleLine(true))
		ui.Spacer()
		ui.SearchField(a.containerFilter).Placeholder("Filter containers").Label("Filter containers").Style(s.Width(220))
		ui.Show(func() bool { return a.containersState.Get() == LoadLoading }, func() {
			ui.Spinner().Style(s.Width(14), s.Height(14))
		})
		ui.PrimaryButton("Run container").Key("run-container").OnClick(a.openCreateForm)
		ui.Button("Refresh").OnClick(a.RefreshContainers)
	})

	ui.Dynamic(func() {
		switch a.containersState.Get() {
		case LoadIdle:
			ui.Text("Containers have not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Loading containers…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load containers", a.containersErr.Get(), a.containersErrKind.Get() == docker.KindUnavailable, a.retry(pageContainers))
		case LoadLoaded:
			a.containerTable()
		}
	})
}

// filteredContainers returns the containers matching the filter box.
func (a *App) filteredContainers() []container.Summary {
	q := strings.ToLower(strings.TrimSpace(a.containerFilter.Get()))
	if q == "" {
		return a.containers.Get()
	}
	out := make([]container.Summary, 0, len(a.containers.Get()))
	for _, ct := range a.containers.Get() {
		if containerMatches(ct, q) {
			out = append(out, ct)
		}
	}
	return out
}

// containerMatches reports whether ct matches the lower-case filter query.
func containerMatches(ct container.Summary, q string) bool {
	for _, field := range []string{containerName(ct), ct.Image, ct.ID, string(ct.State), ct.Status, formatPorts(ct.Ports)} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

// containerTable renders the loaded containers as a table.
func (a *App) containerTable() {
	rows := a.filteredContainers()
	label := plural(len(a.containers.Get()), "container", "containers")
	if a.containerFilter.Get() != "" {
		label = fmt.Sprintf("%d of %s", len(rows), plural(len(a.containers.Get()), "container", "containers"))
	}
	ui.Text(label).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))

	if len(a.containers.Get()) == 0 {
		card := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16, 18), s.Gap(6), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		card.Children(func() {
			ui.Text("No containers").Style(s.FontSize(14), s.FontWeight(600))
			ui.Text("There are no containers on this Docker daemon. Create one with docker run, then press Refresh.").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		})
		return
	}

	if len(rows) == 0 {
		card := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16, 18), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		card.Children(func() {
			ui.Text("No containers match the filter.").Style(s.FontSize(13))
			ui.Button("Clear filter").Style(s.Height(24), s.Padding(2, 10)).OnClick(func() { a.containerFilter.Set("") })
		})
		return
	}

	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 90},
		{Title: "Image", MinWidth: 90},
		{Title: "State", Width: 74},
		{Title: "Status", Width: 132},
		{Title: "Ports", Width: 118},
		{Title: "Actions", Width: 212, Fixed: true},
	}
	ui.Table(rows, func(ct container.Summary) string { return ct.ID }, cols, func(ct container.Summary, col int) {
		switch col {
		case 0:
			name := displayContainerName(ct)
			ui.Button(name).Key("open:"+ct.ID).Style(s.Height(24), s.Padding(1, 5), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.FontWeight(600)).
				Label("Open " + name).Tooltip("Open " + name + ": details and logs").
				OnClick(func() { a.openContainer(ct.ID, name) })
		case 1:
			ui.Text(ct.Image).Style(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Image)
		case 2:
			a.stateText(ct.State)
		case 3:
			ui.Text(ct.Status).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Status)
		case 4:
			ports := formatPorts(ct.Ports)
			el := ui.Text(ports).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
			if ports != "—" {
				el.Tooltip(ports)
			}
		case 5:
			a.containerActionsCell(ct)
		}
	}).Style(s.Grow(1))
}

// containerActionsCell builds the per-row action buttons. Only actions that
// apply to the container's state are offered. The cell is reactive so the
// in-flight indicator appears and clears as pending changes.
func (a *App) containerActionsCell(ct container.Summary) {
	ui.Dynamic(func() {
		if pending := a.pending.Get()[ct.ID]; pending != "" {
			ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			return
		}
		running := ct.State == container.StateRunning
		id := ct.ID
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			if running {
				a.smallActionButton(actionStop, "stop:"+id, false, func() { a.containerAction(id, actionStop) })
				a.smallActionButton(actionRestart, "restart:"+id, false, func() { a.containerAction(id, actionRestart) })
			} else {
				a.smallActionButton(actionStart, "start:"+id, false, func() { a.containerAction(id, actionStart) })
			}
			name := displayContainerName(ct)
			a.smallActionButton(actionRemove, "remove:"+id, true, func() { a.askRemoveContainer(id, name) })
		})
	})
}

// smallActionButton is a compact button for row actions. Danger colors the
// label for destructive actions.
func (a *App) smallActionButton(label, key string, danger bool, run func()) ui.Element {
	btn := ui.Button(label).Key(key).Style(s.Height(24), s.Padding(1, 6), s.FontSize(11.5))
	if danger {
		btn.Style(s.TextColor(s.Palette.Danger))
	}
	if run != nil {
		btn.OnClick(run)
	}
	return btn
}

// containerByID returns the container with the given ID from the loaded list.
func (a *App) containerByID(id string) (container.Summary, bool) {
	for _, ct := range a.containers.Get() {
		if ct.ID == id {
			return ct, true
		}
	}
	return container.Summary{}, false
}

// containerDisplayName returns the display name of a loaded container, or
// its short ID when it is not in the list any more.
func (a *App) containerDisplayName(id string) string {
	if ct, ok := a.containerByID(id); ok {
		return displayContainerName(ct)
	}
	return shortID(id)
}

// askRemoveContainer opens a confirmation before removing a container.
func (a *App) askRemoveContainer(id, name string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove container %q?", name),
		Body:        "This stops the container if it is running and permanently deletes it. Its volumes are kept.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.containerAction(id, actionRemove) },
	})
}

// containerAction runs Start, Stop, Restart or Remove off the UI thread and
// refreshes the list (or the detail view) when it finishes.
func (a *App) containerAction(id, verb string) {
	if _, busy := a.pending.Get()[id]; busy {
		return
	}
	name := a.containerDisplayName(id)
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	updateMap(a.pending, func(m map[string]string) { m[id] = gerund(verb) })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		var err error
		switch verb {
		case actionStart:
			err = engine.Start(ctx, id)
		case actionStop:
			t := stopTimeoutSeconds
			err = engine.Stop(ctx, id, &t)
		case actionRestart:
			t := stopTimeoutSeconds
			err = engine.Restart(ctx, id, &t)
		case actionRemove:
			err = engine.Remove(ctx, id, docker.RemoveOptions{Force: true})
		}
		a.post(func() {
			if a.closed {
				return
			}
			updateMap(a.pending, func(m map[string]string) { delete(m, id) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{
					text: fmt.Sprintf("Could not %s %s: %s", strings.ToLower(verb), name, docker.UserMessage(err)),
					err:  true,
				})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("%s %s.", pastTense(verb), name)})
			}
			if a.page.Get() == pageDetail && a.detail.ID.Get() == id {
				if verb == actionRemove {
					// The open container is gone; re-inspecting it would strand
					// the user on a not-found error. Return to the list.
					a.backToContainers()
				} else {
					a.refreshDetail()
				}
				return
			}
			a.RefreshContainers()
		})
	})
}

// gerund returns the present participle of an action verb, for a pending
// label such as "Stopping…".
func gerund(verb string) string {
	switch verb {
	case actionStart:
		return "Starting"
	case actionStop:
		return "Stopping"
	case actionRestart:
		return "Restarting"
	case actionRemove:
		return "Removing"
	}
	return verb
}

// pastTense returns the past tense of an action verb, capitalized.
func pastTense(verb string) string {
	switch verb {
	case actionStart:
		return "Started"
	case actionStop:
		return "Stopped"
	case actionRestart:
		return "Restarted"
	case actionRemove:
		return "Removed"
	}
	return verb
}
