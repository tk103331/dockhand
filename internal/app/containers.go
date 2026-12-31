package app

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/overlay"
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
	actionPause   = "Pause"
	actionUnpause = "Unpause"
	actionRemove  = "Remove"
)

const (
	containerFilterAll     = "All"
	containerFilterRunning = "Running"
	containerFilterStopped = "Stopped"
)

var containerStateFilterOptions = []string{containerFilterAll, containerFilterRunning, containerFilterStopped}

// stopTimeoutSeconds is the grace period Docker gives a container to stop
// before it is killed.
const stopTimeoutSeconds = 10

// containersView draws the container list: search, state filter, prune, table
// and per-row actions.
func (a *App) containersView() {
	lang := a.lang.Peek()
	a.listToolbar("Containers", a.containerFilter, a.containersState, a.RefreshContainers, func() {
		translatedDropdown("Container state", containerStateFilterOptions, a.containerStateFilter, lang, nil).
			Key("containers-state-filter").
			Style(s.Width(96), s.MinWidth(84), s.Height(30), s.Padding(2, 6))
		button.LoadingButton(tr(lang, "Prune"), a.pruningContainers, a.askPruneContainers).
			Key("containers-prune").
			Disabled(func() bool { return a.pruningContainers.Get() || a.containersState.Get() != LoadLoaded })
		button.Solid(tr(lang, "Run container"), a.openCreateForm).Key("run-container")
	})

	compact := compactWindow()
	ui.Dynamic(func() {
		switch a.containersState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Containers have not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text(tr(lang, "Loading containers…")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load containers", a.containersErr.Get(), a.containersErrKind.Get() == docker.KindUnavailable, a.retry(pageContainers))
		case LoadLoaded:
			a.containerTable(compact.Get())
		}
	})
}

// filteredContainers returns the containers matching the search and state filters.
func (a *App) filteredContainers() []container.Summary {
	q := strings.ToLower(strings.TrimSpace(a.containerFilter.Get()))
	st := a.containerStateFilter.Get()
	all := a.containers.Get()
	if q == "" && (st == "" || st == containerFilterAll) {
		return all
	}
	out := make([]container.Summary, 0, len(all))
	for _, ct := range all {
		switch st {
		case containerFilterRunning:
			if ct.State != container.StateRunning && ct.State != container.StatePaused {
				continue
			}
		case containerFilterStopped:
			if ct.State == container.StateRunning || ct.State == container.StatePaused {
				continue
			}
		}
		if q == "" || containerMatches(ct, q) {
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
	lang := a.lang.Peek()
	rows := a.sortedContainers(a.filteredContainers())
	filtered := a.containerFilter.Get() != "" || (a.containerStateFilter.Get() != "" && a.containerStateFilter.Get() != containerFilterAll)
	label := trPlural(lang, len(a.containers.Get()), "container", "containers", "个容器")
	if filtered {
		if lang == langZH {
			label = fmt.Sprintf("%d / %s", len(rows), label)
		} else {
			label = fmt.Sprintf("%d of %s", len(rows), label)
		}
	}
	visibleIDs := make([]string, len(rows))
	for i, ct := range rows {
		visibleIDs[i] = ct.ID
	}
	a.tableControlBar(
		"ctrs-select-all",
		visibleIDs,
		a.selectedContainers,
		label,
		"",
		func() int { return len(a.selectedContainerIDs()) },
		a.bulkBusy,
		"Running bulk action…",
		func() {
			button.Outline(tr(lang, "Start selected"), func() { a.bulkContainerAction(actionStart) }).Key("bulk-start").Style(s.Height(26), s.AlignSelf(s.Center), s.Padding(2, 10), s.FontSize(11.5))
			button.Outline(tr(lang, "Stop selected"), func() { a.bulkContainerAction(actionStop) }).Key("bulk-stop").Style(s.Height(26), s.AlignSelf(s.Center), s.Padding(2, 10), s.FontSize(11.5))
			button.Outline(tr(lang, "Restart selected"), func() { a.bulkContainerAction(actionRestart) }).Key("bulk-restart").Style(s.Height(26), s.AlignSelf(s.Center), s.Padding(2, 10), s.FontSize(11.5))
			button.Destructive(tr(lang, "Remove selected"), a.askBulkRemoveContainers).Key("bulk-remove").Style(s.Height(26), s.AlignSelf(s.Center), s.Padding(2, 10), s.FontSize(11.5))
			button.Ghost(tr(lang, "Clear"), a.clearContainerSelection).Key("bulk-clear").Style(s.Height(26), s.AlignSelf(s.Center), s.Padding(2, 8), s.FontSize(11.5))
		},
	)

	if len(a.containers.Get()) == 0 {
		feedback.EmptyState("box", tr(lang, "No containers"), "Use Run container to create your first container.", "", nil)
		return
	}

	if len(rows) == 0 {
		feedback.EmptyState("search", tr(lang, "No containers match the filter."), "", tr(lang, "Clear filter"), func() {
			a.containerFilter.Set("")
			a.containerStateFilter.Set(containerFilterAll)
		})
		return
	}

	nameMin, imgMin := float32(140), float32(110)
	statusWidth, portsWidth, actionsWidth := float32(104), float32(138), float32(256)
	if compact {
		nameMin, imgMin = 84, 72
		statusWidth, portsWidth, actionsWidth = 80, 80, 114
	}
	cols := []ui.TableColumn{
		{Title: tr(lang, "Name"), ID: "name", MinWidth: nameMin, Sortable: true},
		{Title: tr(lang, "Image"), ID: "image", MinWidth: imgMin, Sortable: true},
		{Title: tr(lang, "State"), ID: "state", Width: 78, Sortable: true},
		{Title: tr(lang, "Status"), ID: "status", Width: statusWidth, Sortable: true},
		{Title: tr(lang, "Ports"), ID: "ports", Width: portsWidth},
		{Title: tr(lang, "Actions"), ID: "actions", Width: actionsWidth, Fixed: true},
	}
	data.DataTable("Containers", rows, func(ct container.Summary) string { return ct.ID }, cols, func(ct container.Summary, col int) {
		switch col {
		case 0:
			id := ct.ID
			name := displayContainerName(ct)
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.MaxWidth(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					sel := a.selectedContainers.Get()[id]
					glyph := "square"
					col := s.Palette.TextMuted
					if sel {
						glyph = "square-check"
						col = s.Palette.Accent
					}
					button.IconButton("Select "+name, glyph, func() { a.toggleContainerSelected(id) }).
						Key("sel:"+id).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(col))
				})
				button.Ghost(name, func() { a.openContainer(id, name) }).
					Key("open:"+id).Label("Open "+name).
					Style(s.Height(24), s.Padding(1, 3), s.NoShrink(false), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.Overflow(s.ClipX)).
					Tooltip("Open " + name + ": details and logs")
			})
		case 1:
			ui.Text(ct.Image).Style(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Image)
		case 2:
			a.stateText(ct.State)
		case 3:
			ui.Text(ct.Status).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Status)
		case 4:
			ports := formatPorts(ct.Ports)
			targetURL := containerSummaryURL(a.Host(), a.systemInfo.Peek().OperatingSystem, ct)
			if ports != "—" && targetURL != "" {
				u := targetURL
				button.Ghost(ports, func() {
					if err := a.openExternal(u); err != nil {
						a.notice.Set(notice{text: "Could not open " + u + ": " + err.Error(), err: true})
					}
				}).Key("ctr-port:"+ct.ID).
					Style(s.Height(22), s.Padding(0, 2), s.FontSize(12), s.TextColor(s.Palette.Accent), s.TextAlign(s.Start), s.SingleLine(true), s.Ellipsis("…")).
					Tooltip("Open " + u + " (" + ports + ")")
			} else {
				el := ui.Text(ports).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
				if ports != "—" {
					el.Tooltip(ports)
				}
			}
		case 5:
			a.containerActionsCell(ct, compact)
		}
	}, data.DataTableOptions[string]{Sort: a.containerSort}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (a *App) sortedContainers(rows []container.Summary) []container.Summary {
	ord := a.containerSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]container.Summary(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		var less bool
		switch ord.Column {
		case "name":
			less = strings.ToLower(displayContainerName(out[i])) < strings.ToLower(displayContainerName(out[j]))
		case "image":
			less = strings.ToLower(out[i].Image) < strings.ToLower(out[j].Image)
		case "state":
			less = string(out[i].State) < string(out[j].State)
		case "status":
			less = strings.ToLower(out[i].Status) < strings.ToLower(out[j].Status)
		default:
			return false
		}
		if ord.Descending {
			return !less
		}
		return less
	})
	return out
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
		paused := ct.State == container.StatePaused
		id := ct.ID
		name := displayContainerName(ct)
		targetURL := containerSummaryURL(a.Host(), a.systemInfo.Peek().OperatingSystem, ct)
		ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
			if !compact {
				if targetURL != "" && running {
					u := targetURL
					button.IconButton("Open "+u, "link", func() {
						if err := a.openExternal(u); err != nil {
							a.notice.Set(notice{text: "Could not open " + u + ": " + err.Error(), err: true})
						}
					}).Key("ctr-link:"+id).Style(s.Size(24, 24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.Accent)).Tooltip("Open " + u)
				}
				button.IconButton("Logs "+name, "scroll-text", func() {
					a.openContainerTab(id, name, tabLogs)
				}).Key("ctr-logs:"+id).Style(s.Size(24, 24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)).Tooltip("View logs")
				if running {
					button.IconButton("Shell "+name, "terminal", func() {
						a.openContainerTab(id, name, tabShell)
					}).Key("ctr-shell:"+id).Style(s.Size(24, 24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)).Tooltip("Open shell")
				}
			}
			switch {
			case paused:
				a.actionButton(compact, actionUnpause, "unpause:"+id, func() { a.containerAction(id, actionUnpause) })
				a.actionButton(compact, actionStop, "stop:"+id, func() { a.containerAction(id, actionStop) })
			case running:
				a.actionButton(compact, actionStop, "stop:"+id, func() { a.containerAction(id, actionStop) })
				a.actionButton(compact, actionRestart, "restart:"+id, func() { a.containerAction(id, actionRestart) })
			default:
				a.actionButton(compact, actionStart, "start:"+id, func() { a.containerAction(id, actionStart) })
			}
			a.actionButton(compact, actionRemove, "remove:"+id, func() { a.askRemoveContainer(id, name) })
		})
	})
}

// Keep the common actions one click away, with the same icons in detail.
func (a *App) actionButton(compact bool, label, key string, run func()) {
	glyph := "play"
	switch label {
	case actionStop:
		glyph = "circle-stop"
	case actionRestart:
		glyph = "rotate-cw"
	case actionPause:
		glyph = "circle-pause"
	case actionUnpause:
		glyph = "circle-play"
	case actionRemove:
		glyph = "trash-2"
	}
	disp := tr(a.lang.Peek(), label)
	var btn ui.Element
	if compact {
		btn = button.IconButton(disp, glyph, run).Style(s.Size(26, 25))
	} else {
		btn = button.IconLabel(disp, glyph, run).Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5))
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
		case actionPause:
			err = engine.Pause(ctx, id)
		case actionUnpause:
			err = engine.Unpause(ctx, id)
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
	case actionPause:
		return "Pausing"
	case actionUnpause:
		return "Resuming"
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
	case actionPause:
		return "Paused"
	case actionUnpause:
		return "Resumed"
	case actionRemove:
		return "Removed"
	}
	return verb
}

// askPruneContainers asks for confirmation before pruning stopped containers.
func (a *App) askPruneContainers() {
	if a.pruningContainers.Get() {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       "Prune stopped containers?",
		Body:        "Removes all stopped containers. Running containers and volumes are kept. This cannot be undone.",
		Buttons:     []string{"Cancel", "Prune"},
		Destructive: true,
		OnConfirm:   a.pruneContainers,
	})
}

// pruneContainers deletes stopped containers off the UI thread.
func (a *App) pruneContainers() {
	if a.pruningContainers.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	a.pruningContainers.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := engine.PruneContainers(ctx)
		a.post(func() {
			if a.closed {
				return
			}
			a.pruningContainers.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: "Could not prune containers: " + docker.UserMessage(err), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: "No stopped containers to prune."})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Pruned %s, reclaimed %s.", plural(res.Deleted, "container", "containers"), formatBytes(int64(res.Reclaimed)))})
			}
			a.RefreshContainers()
		})
	})
}

// openRenameForm opens the Rename container modal pre-filled with the current name.
func (a *App) openRenameForm(id, currentName string) {
	a.renameGen++
	f := &a.rename
	f.ContainerID.Set(id)
	f.CurrentName.Set(currentName)
	f.NewName.Set(currentName)
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

func (a *App) closeRenameForm() {
	if a.rename.Running.Get() {
		return
	}
	a.rename.Open.Set(false)
	a.rename.Err.Set("")
	a.invalidate()
}

func (a *App) renameContainer() {
	f := &a.rename
	if f.Running.Get() {
		return
	}
	id := f.ContainerID.Get()
	newName := strings.TrimSpace(f.NewName.Get())
	if newName == "" {
		f.Err.Set("A container name is required.")
		a.invalidate()
		return
	}
	if a.engine == nil {
		f.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	a.renameGen++
	gen := a.renameGen
	f.Running.Set(true)
	f.Err.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.Rename(ctx, id, newName)
		a.post(func() {
			if a.closed || gen != a.renameGen {
				return
			}
			f.Running.Set(false)
			if err != nil {
				f.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			f.Open.Set(false)
			f.Err.Set("")
			a.notice.Set(notice{text: fmt.Sprintf("Renamed container to %s.", newName)})
			if a.page.Get() == pageDetail && a.detail.ID.Get() == id {
				a.detail.Name.Set(newName)
				a.refreshDetail()
			}
			a.RefreshContainers()
		})
	})
}

func (a *App) renameDialog() {
	lang := a.lang.Peek()
	f := &a.rename
	overlay.Modal(tr(lang, "Rename container"), f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeRenameForm()
	}}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField(tr(lang, "New name"), func() {
				ui.TextInput(f.NewName).Placeholder(tr(lang, "Container name")).OnSubmit(a.renameContainer).Key("rename-name").
					Label("New name").AutoFocus().
					Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12)).
					Disabled(f.Running)
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(f.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeRenameForm).Key("rename-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Rename"), f.Running, a.renameContainer).Key("rename-submit").Disabled(f.Running)
		})
	})
}

func (a *App) toggleContainerSelected(id string) {
	updateMap(a.selectedContainers, func(m map[string]bool) {
		if m[id] {
			delete(m, id)
		} else {
			m[id] = true
		}
	})
}

func (a *App) clearContainerSelection() {
	a.selectedContainers.Set(map[string]bool{})
}

func (a *App) pruneSelection(items []container.Summary) {
	sel := a.selectedContainers.Peek()
	if len(sel) == 0 {
		return
	}
	present := make(map[string]bool, len(items))
	for _, ct := range items {
		present[ct.ID] = true
	}
	changed := false
	next := make(map[string]bool, len(sel))
	for id := range sel {
		if present[id] {
			next[id] = true
		} else {
			changed = true
		}
	}
	if changed {
		a.selectedContainers.Set(next)
	}
}

func (a *App) selectedContainerIDs() []string {
	sel := a.selectedContainers.Get()
	if len(sel) == 0 {
		return nil
	}
	var ids []string
	for _, ct := range a.containers.Get() {
		if sel[ct.ID] {
			ids = append(ids, ct.ID)
		}
	}
	return ids
}

func (a *App) askBulkRemoveContainers() {
	ids := a.selectedContainerIDs()
	if len(ids) == 0 {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove %s?", plural(len(ids), "container", "containers")),
		Body:        "Selected containers will be stopped if running and permanently deleted. Volumes are kept.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.bulkContainerAction(actionRemove) },
	})
}

func (a *App) bulkContainerAction(verb string) {
	if a.bulkBusy.Get() {
		return
	}
	ids := a.selectedContainerIDs()
	if len(ids) == 0 {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	a.bulkBusy.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		var failed int
		var lastErr error
		for _, id := range ids {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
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
			cancel()
			if err != nil {
				failed++
				lastErr = err
			}
		}
		a.post(func() {
			if a.closed {
				return
			}
			a.bulkBusy.Set(false)
			a.clearContainerSelection()
			if failed > 0 {
				a.noteDaemonError(lastErr)
				a.notice.Set(notice{
					text: fmt.Sprintf("Could not %s %d of %s: %s", strings.ToLower(verb), failed, plural(len(ids), "container", "containers"), docker.UserMessage(lastErr)),
					err:  true,
				})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("%s %s.", pastTense(verb), plural(len(ids), "container", "containers"))})
			}
			a.RefreshContainers()
		})
	})
}

// openCommitForm opens the Commit container to image modal.
func (a *App) openCommitForm(id, defaultRef string) {
	a.commitGen++
	f := &a.commit
	f.ContainerID.Set(id)
	f.Ref.Set(defaultRef)
	f.Comment.Set("")
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

func (a *App) closeCommitForm() {
	if a.commit.Running.Get() {
		return
	}
	a.commit.Open.Set(false)
	a.commit.Err.Set("")
	a.invalidate()
}

func (a *App) commitContainer() {
	f := &a.commit
	if f.Running.Get() {
		return
	}
	id := f.ContainerID.Get()
	ref := strings.TrimSpace(f.Ref.Get())
	if ref == "" {
		f.Err.Set("An image reference (e.g. myimage:latest) is required.")
		a.invalidate()
		return
	}
	if a.engine == nil {
		f.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	comment := strings.TrimSpace(f.Comment.Get())
	a.commitGen++
	gen := a.commitGen
	f.Running.Set(true)
	f.Err.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		imgID, err := engine.ContainerCommit(ctx, id, ref, comment)
		a.post(func() {
			if a.closed || gen != a.commitGen {
				return
			}
			f.Running.Set(false)
			if err != nil {
				f.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			f.Open.Set(false)
			f.Err.Set("")
			a.notice.Set(notice{text: fmt.Sprintf("Committed image %s (%s).", ref, shortImageID(imgID))})
		})
	})
}

func (a *App) commitDialog() {
	lang := a.lang.Peek()
	f := &a.commit
	overlay.Modal(tr(lang, "Commit container to image"), f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeCommitForm()
	}}, func() {
		singleLine := s.Of(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField(tr(lang, "Image reference"), func() {
				ui.TextInput(f.Ref).Placeholder("e.g. myrepo/app:snapshot").OnSubmit(a.commitContainer).Key("commit-ref").
					Label("Image reference").AutoFocus().Style(singleLine).Disabled(f.Running)
			})
			createField(tr(lang, "Comment (optional)"), func() {
				ui.TextInput(f.Comment).Placeholder(tr(lang, "Snapshot message")).Key("commit-comment").
					Label("Comment").Style(singleLine).Disabled(f.Running)
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(f.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeCommitForm).Key("commit-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Commit"), f.Running, a.commitContainer).Key("commit-submit").Disabled(f.Running)
		})
	})
}

// openUpdateForm opens the live resource limits & restart policy update modal.
func (a *App) openUpdateForm(ins container.InspectResponse) {
	a.updateGen++
	f := &a.update
	f.ContainerID.Set(ins.ID)
	memStr := ""
	cpuStr := ""
	rp := "no"
	if ins.HostConfig != nil {
		if ins.HostConfig.Memory > 0 {
			memStr = strconv.FormatInt(ins.HostConfig.Memory/(1024*1024), 10)
		}
		if ins.HostConfig.NanoCPUs > 0 {
			cpuStr = strconv.FormatFloat(float64(ins.HostConfig.NanoCPUs)/1e9, 'f', -1, 64)
		}
		if name := string(ins.HostConfig.RestartPolicy.Name); name != "" {
			rp = name
		}
	}
	f.MemoryMB.Set(memStr)
	f.CPUs.Set(cpuStr)
	f.RestartPolicy.Set(rp)
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

func (a *App) closeUpdateForm() {
	if a.update.Running.Get() {
		return
	}
	a.update.Open.Set(false)
	a.update.Err.Set("")
	a.invalidate()
}

func (a *App) updateContainerLimits() {
	f := &a.update
	if f.Running.Get() {
		return
	}
	id := f.ContainerID.Get()
	var spec docker.ContainerUpdateSpec
	if ms := strings.TrimSpace(f.MemoryMB.Get()); ms != "" {
		mb, err := strconv.ParseInt(ms, 10, 64)
		if err != nil || mb <= 0 {
			f.Err.Set("Memory limit must be a positive integer in MiB.")
			a.invalidate()
			return
		}
		spec.MemoryBytes = mb * 1024 * 1024
	}
	if cs := strings.TrimSpace(f.CPUs.Get()); cs != "" {
		cpus, err := strconv.ParseFloat(cs, 64)
		if err != nil || cpus <= 0 {
			f.Err.Set("CPU limit must be a positive number (e.g. 0.5 or 2).")
			a.invalidate()
			return
		}
		spec.NanoCPUs = int64(cpus * 1e9)
	}
	spec.RestartPolicy = strings.TrimSpace(f.RestartPolicy.Get())
	if a.engine == nil {
		f.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}

	a.updateGen++
	gen := a.updateGen
	f.Running.Set(true)
	f.Err.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.ContainerUpdate(ctx, id, spec)
		a.post(func() {
			if a.closed || gen != a.updateGen {
				return
			}
			f.Running.Set(false)
			if err != nil {
				f.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			f.Open.Set(false)
			f.Err.Set("")
			a.notice.Set(notice{text: "Updated container limits."})
			if a.page.Get() == pageDetail && a.detail.ID.Get() == id {
				a.refreshDetail()
			}
		})
	})
}

func (a *App) updateDialog() {
	lang := a.lang.Peek()
	f := &a.update
	overlay.Modal(tr(lang, "Update container limits"), f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeUpdateForm()
	}}, func() {
		singleLine := s.Of(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField(tr(lang, "Memory limit in MiB (optional)"), func() {
				ui.TextInput(f.MemoryMB).Placeholder("e.g. 512").Key("update-mem").
					Label("Memory limit").AutoFocus().Style(singleLine).Disabled(f.Running)
			})
			createField(tr(lang, "CPU limit (optional)"), func() {
				ui.TextInput(f.CPUs).Placeholder("e.g. 1.5").Key("update-cpus").
					Label("CPU limit").Style(singleLine).Disabled(f.Running)
			})
			createField(tr(lang, "Restart policy"), func() {
				choice.Dropdown("Restart policy", restartPolicyOptions, f.RestartPolicy).Key("update-restart").
					Style(s.Width(s.Fill), s.Height(32), s.Padding(2, 8)).Disabled(f.Running)
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(f.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeUpdateForm).Key("update-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Apply"), f.Running, a.updateContainerLimits).Key("update-submit").Disabled(f.Running)
		})
	})
}
