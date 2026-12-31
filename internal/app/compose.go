package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/input"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

type composeLogEntry struct {
	num     int
	service string
	text    string
}

type composeLogsState struct {
	Project *ui.Signal[string]
	Lines   *ui.Signal[[]composeLogEntry]
	Filter  *ui.Signal[string]
	State   *ui.Signal[LoadState]
	Err     *ui.Signal[string]
	Seq     int
	cancel  context.CancelFunc
}

func newComposeLogsState() composeLogsState {
	return composeLogsState{
		Project: ui.NewSignal(""),
		Lines:   ui.NewSignalFunc([]composeLogEntry(nil), nil),
		Filter:  ui.NewSignal(""),
		State:   ui.NewSignal(LoadIdle),
		Err:     ui.NewSignal(""),
	}
}

func (a *App) stopComposeLogs() {
	if a.composeLogs.cancel != nil {
		a.composeLogs.cancel()
		a.composeLogs.cancel = nil
	}
	a.composeLogs.Seq++
}

func (a *App) closeComposeLogs() {
	a.stopComposeLogs()
	a.composeLogs.Project.Set("")
	a.composeLogs.Lines.Set(nil)
	a.composeLogs.Filter.Set("")
	a.composeLogs.State.Set(LoadIdle)
	a.composeLogs.Err.Set("")
}

// looksLikeDockerMuxStream reports whether b begins with a valid Docker
// stdcopy 8-byte frame header (stream type 1 or 2, 3 zero bytes, payload length).
func looksLikeDockerMuxStream(b []byte) bool {
	if len(b) < 8 {
		return false
	}
	if (b[0] != 1 && b[0] != 2) || b[1] != 0 || b[2] != 0 || b[3] != 0 {
		return false
	}
	sz := binary.BigEndian.Uint32(b[4:8])
	return int(sz) <= len(b)-8
}

// loadComposeLogs fetches the recent logs from every container in projectName
// and displays them together with [service] prefixes.
func (a *App) loadComposeLogs(projectName string) {
	a.stopComposeLogs()
	cl := &a.composeLogs
	cl.Project.Set(projectName)
	cl.Lines.Set(nil)
	cl.Err.Set("")
	if a.engine == nil {
		cl.State.Set(LoadError)
		cl.Err.Set("Docker is not configured: no engine is available.")
		return
	}
	var members []container.Summary
	for _, ct := range a.containers.Peek() {
		if strings.TrimSpace(ct.Labels[labelComposeProject]) == projectName {
			members = append(members, ct)
		}
	}
	if len(members) == 0 {
		cl.State.Set(LoadLoaded)
		return
	}
	cl.Seq++
	seq := cl.Seq
	cl.State.Set(LoadLoading)
	ctx, cancel := context.WithTimeout(context.Background(), a.timeout)
	cl.cancel = cancel
	engine := a.engine

	a.runAsync(func() {
		defer cancel()
		type svcChunk struct {
			service string
			lines   []string
		}
		results := make([]svcChunk, len(members))
		var wg sync.WaitGroup
		var firstErr error
		var errMu sync.Mutex

		for i, ct := range members {
			wg.Add(1)
			go func(idx int, c container.Summary) {
				defer wg.Done()
				svc := c.Labels[labelComposeService]
				if svc == "" {
					svc = displayContainerName(c)
				}
				rc, err := engine.Logs(ctx, c.ID, docker.LogOptions{Tail: "100", Timestamps: true})
				if err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				if rc == nil {
					return
				}
				rawBytes, _ := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
				_ = rc.Close()
				tty := !looksLikeDockerMuxStream(rawBytes)
				reader := docker.LogReader(bytes.NewReader(rawBytes), tty)
				defer func() { _ = reader.Close() }()
				sc := bufio.NewScanner(reader)
				sc.Buffer(make([]byte, 32*1024), 512*1024)
				var lines []string
				for sc.Scan() {
					lines = append(lines, sc.Text())
				}
				results[idx] = svcChunk{service: svc, lines: lines}
			}(i, ct)
		}
		wg.Wait()

		var combined []composeLogEntry
		for _, chunk := range results {
			for _, ln := range chunk.lines {
				combined = append(combined, composeLogEntry{service: chunk.service, text: ln})
			}
		}
		// Sort by RFC3339 timestamp prefix when available so services interleave chronologically.
		sort.SliceStable(combined, func(i, j int) bool {
			return combined[i].text < combined[j].text
		})
		for i := range combined {
			combined[i].num = i
		}
		if len(combined) > 1000 {
			combined = combined[len(combined)-1000:]
		}

		a.post(func() {
			if a.closed || seq != a.composeLogs.Seq {
				return
			}
			a.composeLogs.cancel = nil
			if len(combined) == 0 && firstErr != nil {
				a.composeLogs.State.Set(LoadError)
				a.composeLogs.Err.Set(docker.UserMessage(firstErr))
				return
			}
			a.composeLogs.Lines.Set(combined)
			a.composeLogs.State.Set(LoadLoaded)
			a.composeLogs.Err.Set("")
		})
	})
}

const (
	labelComposeProject    = "com.docker.compose.project"
	labelComposeService    = "com.docker.compose.service"
	labelComposeWorkingDir = "com.docker.compose.project.working_dir"
	labelComposeConfigFile = "com.docker.compose.project.config_files"
)

// composeProject is a Docker Compose stack grouped from container labels.
type composeProject struct {
	Name        string
	WorkingDir  string
	ConfigFiles string
	Members     []container.Summary
	Running     int
}

// composeProjectsOf groups containers that carry the com.docker.compose.project
// label into sorted Compose projects.
func composeProjectsOf(containers []container.Summary) []composeProject {
	byName := make(map[string]*composeProject)
	for _, ct := range containers {
		proj := strings.TrimSpace(ct.Labels[labelComposeProject])
		if proj == "" {
			continue
		}
		p, ok := byName[proj]
		if !ok {
			p = &composeProject{Name: proj}
			byName[proj] = p
		}
		if p.WorkingDir == "" {
			p.WorkingDir = ct.Labels[labelComposeWorkingDir]
		}
		if p.ConfigFiles == "" {
			p.ConfigFiles = ct.Labels[labelComposeConfigFile]
		}
		p.Members = append(p.Members, ct)
		if ct.State == container.StateRunning {
			p.Running++
		}
	}
	out := make([]composeProject, 0, len(byName))
	for _, p := range byName {
		sort.Slice(p.Members, func(i, j int) bool {
			si := p.Members[i].Labels[labelComposeService]
			sj := p.Members[j].Labels[labelComposeService]
			if si != sj {
				return si < sj
			}
			return displayContainerName(p.Members[i]) < displayContainerName(p.Members[j])
		})
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (a *App) filteredComposeProjects() []composeProject {
	all := composeProjectsOf(a.containers.Get())
	q := strings.ToLower(strings.TrimSpace(a.composeFilter.Get()))
	if q == "" {
		return all
	}
	out := make([]composeProject, 0, len(all))
	for _, p := range all {
		if composeProjectMatches(p, q) {
			out = append(out, p)
		}
	}
	return out
}

func composeProjectMatches(p composeProject, q string) bool {
	if strings.Contains(strings.ToLower(p.Name), q) ||
		strings.Contains(strings.ToLower(p.WorkingDir), q) ||
		strings.Contains(strings.ToLower(p.ConfigFiles), q) {
		return true
	}
	for _, m := range p.Members {
		if strings.Contains(strings.ToLower(m.Labels[labelComposeService]), q) || containerMatches(m, q) {
			return true
		}
	}
	return false
}

// composeView renders Compose stacks grouped from container labels, with
// project-wide Start / Stop / Restart / Remove controls and per-service rows.
func (a *App) composeView() {
	lang := a.lang.Peek()
	a.listToolbar("Compose", a.composeFilter, a.containersState, a.RefreshContainers, nil)

	compact := compactWindow()
	ui.Dynamic(func() {
		switch a.containersState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Compose projects have not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text(tr(lang, "Loading Compose projects…")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load Compose projects", a.containersErr.Get(), a.containersErrKind.Get() == docker.KindUnavailable, a.retry(pageCompose))
		case LoadLoaded:
			a.composeList(compact.Get())
		}
	})
}

func (a *App) composeList(compact bool) {
	lang := a.lang.Peek()
	all := composeProjectsOf(a.containers.Get())
	rows := a.filteredComposeProjects()
	label := trPlural(lang, len(all), "project", "projects", "个项目")
	if a.composeFilter.Get() != "" && len(all) > 0 {
		if lang == langZH {
			label = fmt.Sprintf("%d / %s", len(rows), label)
		} else {
			label = fmt.Sprintf("%d of %s", len(rows), label)
		}
	}
	typography.Caption(label).Style(s.NoShrink(true))

	if len(all) == 0 {
		feedback.EmptyState("boxes", tr(lang, "No Compose projects"), tr(lang, "Containers started with Docker Compose appear here grouped by project."), "", nil)
		return
	}
	if len(rows) == 0 {
		feedback.EmptyState("search", tr(lang, "No Compose projects match the filter."), "", tr(lang, "Clear filter"), func() { a.composeFilter.Set("") })
		return
	}

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			for _, proj := range rows {
				a.composeProjectCard(proj, compact)
			}
		})
	})
	a.composeLogsDrawer()
}

func (a *App) composeLogsDrawer() {
	cl := &a.composeLogs
	lang := a.lang.Peek()
	ui.Dynamic(func() {
		proj := cl.Project.Get()
		if proj == "" {
			return
		}
		layout.Panel(func() {
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
				a.sectionHeading(tr(lang, "Stack logs: ")+proj, "scroll-text")
				input.SearchInput(cl.Filter, input.SearchInputOptions{Placeholder: tr(lang, "Filter stack logs")}).Key("compose-logs-filter").Style(s.Width(200), s.MinWidth(120))
				ui.Spacer()
				button.RefreshButton(tr(lang, "Reload logs"), func() bool { return cl.State.Get() == LoadLoading }, func() { a.loadComposeLogs(proj) }).Key("compose-logs-reload").Style(s.Height(26), s.Padding(2, 8))
				button.Ghost(tr(lang, "Close"), a.closeComposeLogs).Key("compose-logs-close").Style(s.Height(26), s.Padding(2, 8))
			})
			switch cl.State.Get() {
			case LoadIdle, LoadLoading:
				ui.Text(tr(lang, "Loading stack logs…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			case LoadError:
				ui.Text(cl.Err.Get()).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			case LoadLoaded:
				all := cl.Lines.Get()
				if len(all) == 0 {
					ui.Text(tr(lang, "No log output from this stack.")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
				q := strings.ToLower(strings.TrimSpace(cl.Filter.Get()))
				filtered := all
				if q != "" {
					filtered = make([]composeLogEntry, 0, len(all))
					for _, e := range all {
						if strings.Contains(strings.ToLower(e.service), q) || strings.Contains(strings.ToLower(e.text), q) {
							filtered = append(filtered, e)
						}
					}
				}
				if len(filtered) == 0 {
					ui.Text(tr(lang, "No stack log lines match the filter.")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
				ui.List(filtered, func(e composeLogEntry) int { return e.num }, func(e composeLogEntry, _ ui.ListRow) {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Text("["+e.service+"]").Style(s.Font("monospace"), s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.NoShrink(true))
						ui.Text(e.text).Style(s.Font("monospace"), s.FontSize(11), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(e.text)
					})
				}).Style(s.Width(s.Fill), s.Height(180)).Label("Compose stack logs")
			}
		}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
	})
}

func (a *App) composeProjectCard(proj composeProject, compact bool) {
	projName := proj.Name
	layout.Panel(func() {
		ui.Dynamic(func() {
			collapsed := a.composeCollapsed.Get()[projName]
			pending := a.composePending.Get()[projName]

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				glyph := "chevron-down"
				if collapsed {
					glyph = "chevron-right"
				}
				button.IconButton("Toggle "+projName, glyph, func() {
					updateMap(a.composeCollapsed, func(m map[string]bool) { m[projName] = !m[projName] })
				}).Key("compose-fold:"+projName).Style(s.Size(24), s.BorderWidth(0), s.Background(s.Transparent))
				ui.Icon(icon.Must("boxes")).Style(s.Size(16, 16), s.TextColor(s.Palette.Accent))
				typography.Heading(proj.Name, 5).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(proj.Name)
				variant := display.BadgeNeutral
				if proj.Running == len(proj.Members) && proj.Running > 0 {
					variant = display.BadgeSuccess
				} else if proj.Running > 0 {
					variant = display.BadgeWarning
				}
				display.Badge(fmt.Sprintf("%d/%d running", proj.Running, len(proj.Members)), display.BadgeOptions{Variant: variant})
				ui.Spacer()
				if pending != "" {
					ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				} else {
					lang := a.lang.Peek()
					button.IconLabel(tr(lang, "Logs"), "scroll-text", func() { a.loadComposeLogs(projName) }).
						Key("compose-logs:"+projName).Style(s.Height(25), s.Gap(3), s.Padding(1, 5), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent)).
						Tooltip("View combined stack logs")
					if proj.Running < len(proj.Members) {
						a.actionButton(compact, actionStart, "compose-start:"+projName, func() { a.composeAction(projName, actionStart) })
					}
					if proj.Running > 0 {
						a.actionButton(compact, actionStop, "compose-stop:"+projName, func() { a.composeAction(projName, actionStop) })
						a.actionButton(compact, actionRestart, "compose-restart:"+projName, func() { a.composeAction(projName, actionRestart) })
					}
					a.actionButton(compact, actionRemove, "compose-remove:"+projName, func() { a.askRemoveComposeProject(proj) })
				}
			})

			if proj.WorkingDir != "" {
				wd := proj.WorkingDir
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					typography.Caption(wd).Style(s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(wd)
					button.CopyButton(a.tr("Copy path"), wd, button.CopyButtonOptions{}).Key("compose-copy-wd:"+projName).Style(s.Height(20), s.Padding(0, 6), s.FontSize(11))
					button.IconButton("Open folder "+projName, "folder-open", func() {
						_ = a.openExternal("file://" + wd)
					}).Key("compose-open-wd:"+projName).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)).Tooltip("Open " + wd)
				})
			}

			if collapsed {
				return
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(4, 0, 0, 24)).Children(func() {
				for _, ct := range proj.Members {
					a.composeMemberRow(ct, compact)
				}
			})
		})
	}).Key("compose-card:"+proj.Name).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
}

func (a *App) composeMemberRow(ct container.Summary, compact bool) {
	service := ct.Labels[labelComposeService]
	name := displayContainerName(ct)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(4, 6), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
		if service != "" {
			display.Badge(service, display.BadgeOptions{Variant: display.BadgeNeutral})
		}
		button.Ghost(name, func() { a.openContainer(ct.ID, name) }).
			Key("compose-open:"+ct.ID).Label("Open "+name).
			Style(s.Height(22), s.Padding(1, 4), s.FontWeight(600), s.TextColor(s.Palette.Accent))
		ui.Text(ct.Image).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Image)
		a.stateText(ct.State)
		if !compact {
			ports := formatPorts(ct.Ports)
			if ports != "—" {
				ui.Text(ports).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ports)
			}
		}
		a.containerActionsCell(ct, true)
	})
}

func (a *App) askRemoveComposeProject(proj composeProject) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove Compose project %q?", proj.Name),
		Body:        fmt.Sprintf("This stops and permanently deletes all %s in this project. Volumes are kept.", plural(len(proj.Members), "container", "containers")),
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.composeAction(proj.Name, actionRemove) },
	})
}

// composeAction runs Start, Stop, Restart, or Remove across every relevant
// container in a Compose project.
func (a *App) composeAction(projectName, verb string) {
	if _, busy := a.composePending.Get()[projectName]; busy {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	var targets []container.Summary
	for _, ct := range a.containers.Get() {
		if strings.TrimSpace(ct.Labels[labelComposeProject]) != projectName {
			continue
		}
		switch verb {
		case actionStart:
			if ct.State != container.StateRunning {
				targets = append(targets, ct)
			}
		case actionStop, actionRestart:
			if ct.State == container.StateRunning || ct.State == container.StatePaused {
				targets = append(targets, ct)
			}
		case actionRemove:
			targets = append(targets, ct)
		}
	}
	if len(targets) == 0 {
		return
	}

	updateMap(a.composePending, func(m map[string]string) { m[projectName] = gerund(verb) })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		var failed int
		var lastErr error
		for _, ct := range targets {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			var err error
			switch verb {
			case actionStart:
				err = engine.Start(ctx, ct.ID)
			case actionStop:
				t := stopTimeoutSeconds
				err = engine.Stop(ctx, ct.ID, &t)
			case actionRestart:
				t := stopTimeoutSeconds
				err = engine.Restart(ctx, ct.ID, &t)
			case actionRemove:
				err = engine.Remove(ctx, ct.ID, docker.RemoveOptions{Force: true})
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
			updateMap(a.composePending, func(m map[string]string) { delete(m, projectName) })
			if failed > 0 {
				a.noteDaemonError(lastErr)
				a.notice.Set(notice{
					text: fmt.Sprintf("Could not %s %d of %s in %s: %s", strings.ToLower(verb), failed, plural(len(targets), "container", "containers"), projectName, docker.UserMessage(lastErr)),
					err:  true,
				})
			} else {
				a.notice.Set(notice{
					text: fmt.Sprintf("%s %s in %s.", pastTense(verb), plural(len(targets), "container", "containers"), projectName),
				})
			}
			a.RefreshContainers()
		})
	})
}
