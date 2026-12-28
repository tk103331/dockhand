package app

import (
	"context"
	"fmt"
	"strings"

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
func (a *App) containersView(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, "Containers").FontSize(20).Bold().SingleLine()
		ui.Spacer(c)
		ui.SearchField(c, &a.containerFilter).Placeholder("Filter containers").Label("Filter containers").Width(220)
		if a.containersState == LoadLoading {
			ui.Spinner(c).Size(14, 14)
		}
		ui.PrimaryButton(c.Key("run-container"), "Run container").OnClick(a.openCreateForm)
		ui.Button(c, "Refresh").OnClick(a.RefreshContainers)
	})

	switch a.containersState {
	case LoadIdle:
		ui.Text(c, "Containers have not been loaded yet.").TextColor(t.TextMuted)
	case LoadLoading:
		ui.Text(c, "Loading containers…").TextColor(t.TextMuted)
	case LoadError:
		a.errorState(c, "Could not load containers", a.containersErr, a.containersErrKind == docker.KindUnavailable, a.retry(pageContainers))
	case LoadLoaded:
		a.containerTable(c)
	}
}

// filteredContainers returns the containers matching the filter box.
func (a *App) filteredContainers() []container.Summary {
	q := strings.ToLower(strings.TrimSpace(a.containerFilter))
	if q == "" {
		return a.containers
	}
	out := make([]container.Summary, 0, len(a.containers))
	for _, ct := range a.containers {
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
func (a *App) containerTable(c *ui.Context) {
	t := c.Theme()
	rows := a.filteredContainers()
	label := plural(len(a.containers), "container", "containers")
	if a.containerFilter != "" {
		label = fmt.Sprintf("%d of %s", len(rows), plural(len(a.containers), "container", "containers"))
	}
	ui.Text(c, label).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)

	if len(a.containers) == 0 {
		card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(6).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "No containers").FontSize(14).FontWeight(600)
			ui.Text(c, "There are no containers on this Docker daemon. Create one with docker run, then press Refresh.").FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}

	if len(rows) == 0 {
		card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(8).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "No containers match the filter.").FontSize(13)
			ui.Button(c, "Clear filter").Height(24).Padding(2, 10).OnClick(func() { a.containerFilter = "" })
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
	a.containerList.Key = func(i int) any { return rows[i].ID }
	a.containerList.Label = func(i int) string { return "container " + displayContainerName(rows[i]) }
	ui.Table(c, &a.containerList, cols, len(rows), func(row, col int) {
		ct := rows[row]
		switch col {
		case 0:
			name := displayContainerName(ct)
			ui.Button(c.Key("open:"+ct.ID), name).Height(24).Padding(1, 5).
				Background(ui.Transparent).Border(0, ui.Transparent).FontWeight(600).
				Label("Open " + name).Tooltip("Open " + name + ": details and logs").
				OnClick(func() { a.openContainer(ct.ID, name) })
		case 1:
			ui.Text(c, ct.Image).FontSize(12.5).SingleLine().Ellipsis("…").Tooltip(ct.Image)
		case 2:
			a.stateText(c, ct.State)
		case 3:
			ui.Text(c, ct.Status).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…").Tooltip(ct.Status)
		case 4:
			ports := formatPorts(ct.Ports)
			el := ui.Text(c, ports).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			if ports != "—" {
				el.Tooltip(ports)
			}
		case 5:
			a.containerActionsCell(c, ct)
		}
	}).Grow(1)
}

// containerActionsCell builds the per-row action buttons. Only actions that
// apply to the container's state are offered.
func (a *App) containerActionsCell(c *ui.Context, ct container.Summary) {
	t := c.Theme()
	if pending := a.pending[ct.ID]; pending != "" {
		ui.Text(c, pending+"…").FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		return
	}
	running := ct.State == container.StateRunning
	id := ct.ID
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		if running {
			a.smallActionButton(c, actionStop, "stop:"+id, false, func() { a.containerAction(id, actionStop) })
			a.smallActionButton(c, actionRestart, "restart:"+id, false, func() { a.containerAction(id, actionRestart) })
		} else {
			a.smallActionButton(c, actionStart, "start:"+id, false, func() { a.containerAction(id, actionStart) })
		}
		name := displayContainerName(ct)
		a.smallActionButton(c, actionRemove, "remove:"+id, true, func() { a.askRemoveContainer(id, name) })
	})
}

// smallActionButton is a compact button for row actions. Danger colors the
// label for destructive actions.
func (a *App) smallActionButton(c *ui.Context, label, key string, danger bool, run func()) ui.Element {
	t := c.Theme()
	btn := ui.Button(c.Key(key), label).Height(24).Padding(1, 6).FontSize(11.5)
	if danger {
		btn.TextColor(t.Danger)
	}
	if run != nil {
		btn.OnClick(run)
	}
	return btn
}

// containerByID returns the container with the given ID from the loaded list.
func (a *App) containerByID(id string) (container.Summary, bool) {
	for _, ct := range a.containers {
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
	a.confirm = &Confirm{
		Title:       fmt.Sprintf("Remove container %q?", name),
		Body:        "This stops the container if it is running and permanently deletes it. Its volumes are kept.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.containerAction(id, actionRemove) },
	}
}

// containerAction runs Start, Stop, Restart or Remove off the UI thread and
// refreshes the list (or the detail view) when it finishes.
func (a *App) containerAction(id, verb string) {
	if _, busy := a.pending[id]; busy {
		return
	}
	name := a.containerDisplayName(id)
	if a.engine == nil {
		a.notice = notice{text: "Docker is not configured: no engine is available.", err: true}
		return
	}
	a.pending[id] = gerund(verb)
	a.notice = notice{}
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
			delete(a.pending, id)
			if err != nil {
				a.noteDaemonError(err)
				a.notice = notice{
					text: fmt.Sprintf("Could not %s %s: %s", strings.ToLower(verb), name, docker.UserMessage(err)),
					err:  true,
				}
			} else {
				a.notice = notice{text: fmt.Sprintf("%s %s.", pastTense(verb), name)}
			}
			if a.page == pageDetail && a.detail.ID == id {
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
