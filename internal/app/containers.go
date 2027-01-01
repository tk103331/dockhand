package app

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/icon"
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
	a.listToolbar("Containers", "box", a.containerFilter, a.containersState, a.RefreshContainers, func() {
		choice.Toggle(tr(lang, "Hide Compose"), a.hideComposeContainers).
			Key("containers-hide-compose").
			Style(s.NoShrink(true))
		translatedDropdown("Container state", containerStateFilterOptions, a.containerStateFilter, lang, nil).
			Key("containers-state-filter").
			Style(s.Width(96), s.MinWidth(84), s.Height(30), s.Padding(2, 6))
	}, func() {
		toolbarButton(tr(lang, "Prune"), "eraser", a.askPruneContainers).
			Key("containers-prune").
			Disabled(func() bool {
				return a.pruningContainers.Get() || a.containersState.Get() != LoadLoaded || len(a.containers.Get()) == 0
			})
		toolbarButton(tr(lang, "Run container"), "play", a.openCreateForm).Key("run-container")
	})

	compact := compactTable()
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

// filteredContainers returns the containers matching the search, state, and Compose visibility filters.
func (a *App) filteredContainers() []container.Summary {
	q := strings.ToLower(strings.TrimSpace(a.containerFilter.Get()))
	st := a.containerStateFilter.Get()
	hideCompose := a.hideComposeContainers.Get()
	all := a.containers.Get()
	if q == "" && (st == "" || st == containerFilterAll) && !hideCompose {
		return all
	}
	out := make([]container.Summary, 0, len(all))
	for _, ct := range all {
		if hideCompose && strings.TrimSpace(ct.Labels[labelComposeProject]) != "" {
			continue
		}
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
	for _, field := range []string{
		containerName(ct),
		ct.Image,
		ct.ID,
		string(ct.State),
		ct.Status,
		formatPorts(ct.Ports),
		ct.Labels[labelComposeProject],
		ct.Labels[labelComposeService],
	} {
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
	filtered := a.containerFilter.Get() != "" ||
		(a.containerStateFilter.Get() != "" && a.containerStateFilter.Get() != containerFilterAll) ||
		a.hideComposeContainers.Get()
	label := trPlural(lang, len(a.containers.Get()), "container", "containers", "个容器")
	if filtered {
		if lang == langZH {
			label = fmt.Sprintf("%d / %s", len(rows), label)
		} else {
			label = fmt.Sprintf("%d of %s", len(rows), label)
		}
	}
	running := 0
	visibleIDs := make([]string, len(rows))
	for i, ct := range rows {
		visibleIDs[i] = ct.ID
		if ct.State == container.StateRunning {
			running++
		}
	}
	summary := ""
	if len(rows) > 0 {
		summary = fmt.Sprintf("· %d running", running)
		if lang == langZH {
			summary = fmt.Sprintf("· 运行中 %d", running)
		}
	}
	a.tableControlBar(
		"ctrs-select-all",
		visibleIDs,
		a.selectedContainers,
		label,
		summary,
		a.bulkBusy,
		"Running bulk action…",
		func() {
			bulkAction(tr(lang, "Start selected"), "play", "bulk-start", false, func() { a.bulkContainerAction(actionStart) })
			bulkAction(tr(lang, "Stop selected"), "circle-stop", "bulk-stop", false, func() { a.bulkContainerAction(actionStop) })
			bulkAction(tr(lang, "Restart selected"), "rotate-cw", "bulk-restart", false, func() { a.bulkContainerAction(actionRestart) })
			bulkAction(tr(lang, "Remove selected"), "trash-2", "bulk-remove", true, a.askBulkRemoveContainers)
			bulkAction(tr(lang, "Clear selection"), "x", "bulk-clear", false, a.clearContainerSelection)
		},
	)

	if len(a.containers.Get()) == 0 {
		listEmpty("box", tr(lang, "No containers"), tr(lang, "Choose an image to create your first container."), tr(lang, "Browse images"), func() { a.navigate(pageImages) })
		return
	}

	if len(rows) == 0 {
		listEmpty("search", tr(lang, "No containers match the filter."), "", tr(lang, "Clear filter"), func() {
			a.containerFilter.Set("")
			a.containerStateFilter.Set(containerFilterAll)
			a.hideComposeContainers.Set(false)
		})
		return
	}

	nameMin, imgMin := float32(132), float32(88)
	if compact {
		nameMin, imgMin = 176, 78
	}
	cols := []ui.TableColumn{
		{Title: tr(lang, "Name"), ID: "name", MinWidth: nameMin, Sortable: true},
		{Title: tr(lang, "Image"), ID: "image", MinWidth: imgMin, Sortable: true},
		{Title: tr(lang, "State"), ID: "state", Width: 94, Sortable: true},
		{Title: tr(lang, "Status"), ID: "status", Width: 104, Sortable: true},
		{Title: tr(lang, "Ports"), ID: "ports", Width: 118},
		{Title: tr(lang, "Actions"), ID: "actions", Width: 182, Fixed: true},
	}
	appTable("Containers", a.listScroll[pageContainers], rows, func(ct container.Summary) string { return ct.ID }, cols, func(ct container.Summary, col int) {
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
					button.IconButton(fmt.Sprintf(tr(lang, "Select %s"), name), glyph, func() { a.toggleContainerSelected(id) }).
						Key("sel:"+id).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(col))
				})
				button.Ghost(name, func() { a.openContainer(id, name) }).
					Key("open:"+id).Label(fmt.Sprintf(tr(lang, "Open %s"), name)).
					Style(s.Height(24), s.Padding(1, 3), s.Justify(s.Start), s.NoShrink(false), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.ClipX)).
					Tooltip(fmt.Sprintf(tr(lang, "Open %s: details and logs"), name))
				if proj := strings.TrimSpace(ct.Labels[labelComposeProject]); proj != "" {
					projName := proj
					ui.ButtonBase().OnClick(func() { a.openCompose(projName) }).
						Key("ctr-compose:"+id).Label("Compose: "+projName).
						Style(s.Padding(0), s.Background(s.Transparent), s.NoShrink(true), s.Cursor(s.CursorPointer)).
						Tooltip("Compose: " + projName).
						Children(func() {
							ui.Row().Style(
								s.Align(s.Center), s.Gap(3), s.Padding(1, 6), s.Radius(999),
								s.Background(s.Palette.Accent.Alpha(0.10)),
								s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.24)),
								s.MaxWidth(112),
							).Children(func() {
								ui.Icon(icon.Must("boxes")).Style(s.Size(11, 11), s.TextColor(s.Palette.Accent), s.NoShrink(true))
								size := ui.Current().Size()
								ui.Show(func() bool { return size.Get().Width >= 1140 }, func() {
									ui.Text(projName).Style(s.FontSize(10.5), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.Ellipsis("…"))
								})
							})
						})
				}
			})
		case 1:
			ui.Text(ct.Image).Style(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Image)
		case 2:
			a.stateText(ct.State)
		case 3:
			status := localizedContainerStatus(lang, ct)
			ui.Text(status).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(status)
		case 4:
			a.containerPortCell("ctr-port:"+ct.ID, lang, ct)
		case 5:
			a.containerActionsCell(ct, false)
		}
	}, a.containerSort, a.activeContainerRow, func(ct container.Summary) { a.openContainer(ct.ID, displayContainerName(ct)) }, "status", "ports").Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (a *App) sortedContainers(rows []container.Summary) []container.Summary {
	ord := a.containerSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]container.Summary(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		if ord.Descending {
			i, j = j, i
		}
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
			ui.Text(tr(a.lang.Peek(), pending)+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			return
		}
		lang := a.lang.Peek()
		running := ct.State == container.StateRunning
		paused := ct.State == container.StatePaused
		id := ct.ID
		name := displayContainerName(ct)
		targetURL := containerSummaryURL(a.Host(), a.systemInfo.Peek().OperatingSystem, ct)
		row := ui.Row().Style(s.Gap(3), s.Align(s.Center), s.Justify(s.End), s.NoShrink(true))
		if !compact {
			row.Style(s.Width(s.Fill))
		}
		row.Children(func() {
			if !compact {
				if targetURL != "" && running {
					u := targetURL
					button.IconButton("Open "+u, "link", func() {
						if err := a.openExternal(u); err != nil {
							a.notice.Set(notice{text: a.trf("Could not open %s: %s", u, err.Error()), err: true})
						}
					}).Key("ctr-link:"+id).Style(s.Size(24, 24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.Accent)).Tooltip(u)
				}
				button.IconButton("Logs "+name, "scroll-text", func() {
					a.openContainerTab(id, name, tabLogs)
				}).Key("ctr-logs:"+id).Style(s.Size(24, 24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)).Tooltip(tr(lang, "Logs"))
				if running {
					button.IconButton("Shell "+name, "terminal", func() {
						a.openContainerTab(id, name, tabShell)
					}).Key("ctr-shell:"+id).Style(s.Size(24, 24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)).Tooltip(tr(lang, "Shell"))
				}
			}
			switch {
			case paused:
				a.actionButton(actionUnpause, "unpause:"+id, func() { a.containerAction(id, actionUnpause) })
				a.actionButton(actionStop, "stop:"+id, func() { a.containerAction(id, actionStop) })
			case running:
				a.actionButton(actionStop, "stop:"+id, func() { a.containerAction(id, actionStop) })
				a.actionButton(actionRestart, "restart:"+id, func() { a.containerAction(id, actionRestart) })
			default:
				a.actionButton(actionStart, "start:"+id, func() { a.containerAction(id, actionStart) })
			}
			a.actionButton(actionRemove, "remove:"+id, func() { a.askRemoveContainer(id, name) })
		})
	})
}

// Keep the common actions one click away, with the same icons in detail.
func actionGlyph(label string) string {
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
	return glyph
}
func (a *App) actionButton(label, key string, run func()) ui.Element {
	glyph := actionGlyph(label)
	disp := tr(a.lang.Peek(), label)
	btn := button.IconButton(disp, glyph, run).Style(s.Size(26, 25), s.NoShrink(true)).Tooltip(disp)
	btn.Key(key).Style(s.BorderWidth(0), s.Background(s.Transparent))
	if label == actionRemove {
		btn.Style(s.TextColor(s.Palette.Danger))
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
		Title:       fmt.Sprintf(a.tr("Remove container %q?"), name),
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
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	updateMap(a.pending, func(m map[string]string) { m[id] = gerund(verb) })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := performContainerAction(ctx, engine, id, verb)
		task.post(func() {
			updateMap(a.pending, func(m map[string]string) { delete(m, id) })
			var msg notice
			if err != nil {
				a.noteDaemonError(err)
				msg = notice{
					text: fmt.Sprintf(a.tr("Could not %s %s: %s"), strings.ToLower(a.tr(verb)), name, docker.UserMessage(err)),
					err:  true,
				}
			} else {
				msg = notice{text: actionSuccess(a.lang.Peek(), verb, name)}
			}
			if a.page.Get() == pageDetail && a.detail.ID.Get() == id {
				if verb != actionRemove {
					a.notice.Set(msg)
					a.refreshDetail()
				} else if err == nil {
					a.backToContainers()
					a.notice.Set(msg)
				} else {
					a.notice.Set(msg)
					if docker.IsNotFound(err) {
						// A late inspection must not restore actions for a deleted container.
						a.stopDetailActivity()
						a.detail.Inspect.Set(container.InspectResponse{})
						a.detail.InspectErr.Set(docker.UserMessage(err))
						a.detail.InspectErrKind.Set(docker.KindNotFound)
						a.detail.InspectState.Set(LoadError)
					}
				}
				return
			}
			a.notice.Set(msg)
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
		DaemonWide:  true,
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
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	a.pruningContainers.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		res, err := engine.PruneContainers(ctx)
		task.post(func() {
			a.pruningContainers.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not prune containers: %s", docker.UserMessage(err)), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: a.tr("No stopped containers to prune.")})
			} else {
				a.notice.Set(notice{text: a.trf("Pruned %s, reclaimed %s.", trPlural(a.lang.Peek(), res.Deleted, "container", "containers", "个容器"), formatBytes(int64(res.Reclaimed)))})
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
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.Rename(ctx, id, newName)
		task.post(func() {
			if gen != a.renameGen {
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
			a.notice.Set(notice{text: a.trf("Renamed container to %s.", newName)})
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
			ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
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
	for _, ct := range a.filteredContainers() {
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
		Title:       fmt.Sprintf(a.tr("Remove %s?"), trPlural(a.lang.Peek(), len(ids), "container", "containers", "个容器")),
		Body:        "Selected containers will be stopped if running and permanently deleted. Volumes are kept.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.runBulkContainerAction(actionRemove, ids) },
	})
}

func (a *App) bulkContainerAction(verb string) {
	a.runBulkContainerAction(verb, a.selectedContainerIDs())
}

func (a *App) runBulkContainerAction(verb string, ids []string) {
	a.runBatch(pageContainers, verb, ids)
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
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		imgID, err := engine.ContainerCommit(ctx, id, ref, comment)
		task.post(func() {
			if gen != a.commitGen {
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
			a.notice.Set(notice{text: a.trf("Committed image %s (%s).", ref, shortImageID(imgID))})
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
			ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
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
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.ContainerUpdate(ctx, id, spec)
		task.post(func() {
			if gen != a.updateGen {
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
			a.notice.Set(notice{text: a.tr("Updated container limits.")})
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
			ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeUpdateForm).Key("update-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Apply"), f.Running, a.updateContainerLimits).Key("update-submit").Disabled(f.Running)
		})
	})
}

func (a *App) containerPortCell(key, lang string, ct container.Summary) {
	label := formatPorts(ct.Ports)
	type entry struct{ label, url string }
	var entries []entry
	seen := make(map[string]bool, len(ct.Ports))
	for _, port := range ct.Ports {
		name := formatPort(port)
		if !seen[name] {
			seen[name] = true
			entries = append(entries, entry{name, publishedSummaryPortURL(port)})
		}
	}

	openURL := func(target string) {
		if err := a.openExternal(target); err != nil {
			a.notice.Set(notice{text: a.trf("Could not open %s: %s", target, err.Error()), err: true})
		}
	}
	textStyle := s.Of(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"))
	trigger := func(name string, run func()) ui.Element {
		return ui.ButtonBase().Key(key).Label(name).OnClick(run).
			Style(s.Width(s.Fill), s.MinWidth(0), s.Height(24), s.AlignSelf(s.Center), s.Align(s.Center), s.Justify(s.Start), s.Gap(4), s.TextColor(s.Palette.Accent)).
			Children(func() {
				ui.Text(label).Style(textStyle, s.MinWidth(0), s.Shrink(1))
				if len(entries) > 1 {
					ui.Icon(icon.Must("chevron-down")).Style(s.Size(12), s.NoShrink(true))
				}
			})
	}

	if len(entries) > 1 {
		open := ui.NewSignal(false)
		anchor := trigger(tr(lang, "Show ports"), func() { open.Set(!open.Peek()) })
		ui.Popover(anchor, open, func(panel ui.Element) {
			panel.Style(s.Width(310), s.Padding(10), s.Gap(6))
			a.sectionHeading("Ports", "network")
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for _, port := range entries {
						if port.url == "" {
							ui.Text(port.label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(4, 6))
							continue
						}
						button.Ghost(port.label, func() { openURL(port.url) }).
							Label(trf(lang, "Open %s", port.url)).Tooltip(port.url).
							Style(s.Width(s.Fill), s.Height(28), s.Justify(s.Start), s.Padding(0, 6), s.FontSize(12), s.TextColor(s.Palette.Accent))
					}
				})
			})
		}, ui.Placement{Side: ui.SideBottom, Align: s.Start})
		return
	}
	if len(entries) == 1 {
		if target := containerSummaryURL(a.Host(), a.systemInfo.Peek().OperatingSystem, ct); target != "" {
			trigger(trf(lang, "Open %s", target), func() { openURL(target) }).Tooltip(target)
			return
		}
	}
	ui.Text(label).Style(textStyle, s.AlignSelf(s.Center), s.TextColor(s.Palette.TextMuted)).Tooltip(label)
}
