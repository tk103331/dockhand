package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/typography"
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
	listToolbar("Containers", a.containerFilter, a.containersState, a.RefreshContainers, func() {
		button.Solid("Run container", a.openCreateForm).Key("run-container")
	})

	compact := compactWindow()
	ui.Dynamic(func() {
		switch a.containersState.Get() {
		case LoadIdle:
			ui.Text("Containers have not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Loading containers…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load containers", a.containersErr.Get(), a.containersErrKind.Get() == docker.KindUnavailable, a.retry(pageContainers))
		case LoadLoaded:
			a.containerTable(compact.Get())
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
func (a *App) containerTable(compact bool) {
	rows := a.filteredContainers()
	label := plural(len(a.containers.Get()), "container", "containers")
	if a.containerFilter.Get() != "" {
		label = fmt.Sprintf("%d of %s", len(rows), plural(len(a.containers.Get()), "container", "containers"))
	}
	typography.Caption(label).Style(s.NoShrink(true))

	if len(a.containers.Get()) == 0 {
		feedback.EmptyState("box", "No containers", "Use Run container to create your first container.", "", nil)
		return
	}

	if len(rows) == 0 {
		feedback.EmptyState("search", "No containers match the filter.", "", "Clear filter", func() { a.containerFilter.Set("") })
		return
	}

	statusWidth, portsWidth, actionsWidth := float32(120), float32(122), float32(222)
	if compact {
		statusWidth, portsWidth, actionsWidth = 84, 82, 114
	}
	cols := []ui.TableColumn{
		{Title: "Name", MinWidth: 82},
		{Title: "Image", MinWidth: 82},
		{Title: "State", Width: 88},
		{Title: "Status", Width: statusWidth},
		{Title: "Ports", Width: portsWidth},
		{Title: "Actions", Width: actionsWidth, Fixed: true},
	}
	data.DataTable("Containers", rows, func(ct container.Summary) string { return ct.ID }, cols, func(ct container.Summary, col int) {
		switch col {
		case 0:
			name := displayContainerName(ct)
			button.Ghost(name, func() { a.openContainer(ct.ID, name) }).
				Key("open:"+ct.ID).Label("Open "+name).
				Style(s.Height(24), s.Padding(1, 3), s.NoShrink(false), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.MaxWidth(s.Fill), s.Overflow(s.ClipX)).
				Tooltip("Open " + name + ": details and logs")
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
			a.containerActionsCell(ct, compact)
		}
	}, data.DataTableOptions[string]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

// containerActionsCell builds the per-row action buttons. Only actions that
// apply to the container's state are offered. The cell is reactive so the
// in-flight indicator appears and clears as pending changes.
func (a *App) containerActionsCell(ct container.Summary, compact bool) {
	ui.Dynamic(func() {
		if pending := a.pending.Get()[ct.ID]; pending != "" {
			ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			return
		}
		running := ct.State == container.StateRunning
		id := ct.ID
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			if running {
				actionButton(compact, actionStop, "stop:"+id, func() { a.containerAction(id, actionStop) })
				actionButton(compact, actionRestart, "restart:"+id, func() { a.containerAction(id, actionRestart) })
			} else {
				actionButton(compact, actionStart, "start:"+id, func() { a.containerAction(id, actionStart) })
			}
			name := displayContainerName(ct)
			actionButton(compact, actionRemove, "remove:"+id, func() { a.askRemoveContainer(id, name) })
		})
	})
}

// Keep the common actions one click away, with the same icons in detail.
func actionButton(compact bool, label, key string, run func()) {
	glyph := "play"
	switch label {
	case actionStop:
		glyph = "square"
	case actionRestart:
		glyph = "rotate-cw"
	case actionRemove:
		glyph = "trash-2"
	}
	var btn ui.Element
	if compact {
		btn = button.IconButton(label, glyph, run).Style(s.Size(26, 25))
	} else {
		btn = button.IconLabel(label, glyph, run).Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5))
	}
	btn.Key(key).Style(s.BorderWidth(0), s.Background(s.Transparent))
	if label == actionRemove {
		btn.Style(s.TextColor(s.Palette.Danger))
	}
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
				if verb != actionRemove {
					a.refreshDetail()
				} else if err == nil {
					a.backToContainers()
				} else if docker.IsNotFound(err) {
					// A late inspection must not restore actions for a deleted container.
					a.stopDetailActivity()
					a.detail.Inspect.Set(container.InspectResponse{})
					a.detail.InspectErr.Set(docker.UserMessage(err))
					a.detail.InspectErrKind.Set(docker.KindNotFound)
					a.detail.InspectState.Set(LoadError)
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
