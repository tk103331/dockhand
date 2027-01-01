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
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

const (
	composeTabOverview = "Overview"
	composeTabLogs     = "Logs"
	composeTabShell    = "Shell"
)

type composeDetailState struct {
	Project       *ui.Signal[string]
	Tab           *ui.Signal[string]
	LogService    *ui.Signal[string] // "All" or a specific compose service name
	LogLevel      *ui.Signal[string] // "All", "Error", "Warn", "Info"
	LogWrap       *ui.Signal[bool]
	ShellTargetID *ui.Signal[string] // container ID targeted by the Shell tab
	ActiveService *ui.Signal[string] // highlighted row key in Overview services table
	shell         terminalState
}

func newComposeDetailState() composeDetailState {
	return composeDetailState{
		Project:       ui.NewSignal(""),
		Tab:           ui.NewSignal(composeTabOverview),
		LogService:    ui.NewSignal(logLevelAll),
		LogLevel:      ui.NewSignal(logLevelAll),
		LogWrap:       ui.NewSignal(false),
		ShellTargetID: ui.NewSignal(""),
		ActiveService: ui.NewSignal(""),
		shell:         newTerminalState(),
	}
}

func (a *App) stopComposeTerminal() {
	stopTerminalState(&a.composeDetail.shell)
}

func (a *App) stopComposeDetailActivity() {
	a.composeDetailGen++
	a.stopComposeTerminal()
	a.stopComposeLogs()
}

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
				svc := composeServiceName(c)
				rc, err := engine.Logs(ctx, c.ID, docker.LogOptions{Tail: "150", Timestamps: true})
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
		if len(combined) > 2000 {
			combined = combined[len(combined)-2000:]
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

func composeServiceName(ct container.Summary) string {
	if svc := strings.TrimSpace(ct.Labels[labelComposeService]); svc != "" {
		return svc
	}
	return displayContainerName(ct)
}

func composeRunningLabel(lang string, running, total int) string {
	if lang == langZH {
		return fmt.Sprintf("%d/%d 运行中", running, total)
	}
	return fmt.Sprintf("%d/%d running", running, total)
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
			si := composeServiceName(p.Members[i])
			sj := composeServiceName(p.Members[j])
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

func composeProjectByName(containers []container.Summary, name string) (composeProject, bool) {
	for _, p := range composeProjectsOf(containers) {
		if p.Name == name {
			return p, true
		}
	}
	return composeProject{}, false
}

func composeServiceNames(proj composeProject) []string {
	seen := make(map[string]bool, len(proj.Members))
	out := make([]string, 0, len(proj.Members))
	for _, ct := range proj.Members {
		svc := composeServiceName(ct)
		if !seen[svc] {
			seen[svc] = true
			out = append(out, svc)
		}
	}
	sort.Strings(out)
	return out
}

type composeShellTarget struct {
	ID      string
	Label   string
	Service string
	Name    string
	State   container.ContainerState
}

func composeShellTargets(proj composeProject) []composeShellTarget {
	counts := make(map[string]int, len(proj.Members))
	for _, ct := range proj.Members {
		counts[composeServiceName(ct)]++
	}
	out := make([]composeShellTarget, 0, len(proj.Members))
	for _, ct := range proj.Members {
		svc := composeServiceName(ct)
		name := displayContainerName(ct)
		lbl := svc
		if counts[svc] > 1 && name != svc {
			lbl = fmt.Sprintf("%s (%s)", svc, name)
		}
		out = append(out, composeShellTarget{
			ID:      ct.ID,
			Label:   lbl,
			Service: svc,
			Name:    name,
			State:   ct.State,
		})
	}
	return out
}

func defaultComposeShellTarget(proj composeProject) string {
	for _, ct := range proj.Members {
		if ct.State == container.StateRunning {
			return ct.ID
		}
	}
	if len(proj.Members) > 0 {
		return proj.Members[0].ID
	}
	return ""
}

func composeProjectConfigFiles(proj composeProject) []string {
	if strings.TrimSpace(proj.ConfigFiles) == "" {
		return nil
	}
	parts := strings.Split(proj.ConfigFiles, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

type composeNetworkRef struct {
	ID   string
	Name string
}

func composeProjectNetworks(proj composeProject) []composeNetworkRef {
	byName := make(map[string]string)
	for _, ct := range proj.Members {
		if ct.NetworkSettings == nil {
			continue
		}
		for name, ep := range ct.NetworkSettings.Networks {
			if name == "" {
				continue
			}
			if _, ok := byName[name]; !ok {
				id := ""
				if ep != nil {
					id = ep.NetworkID
				}
				byName[name] = id
			}
		}
	}
	out := make([]composeNetworkRef, 0, len(byName))
	for name, id := range byName {
		out = append(out, composeNetworkRef{ID: id, Name: name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func composeProjectVolumes(proj composeProject) []string {
	seen := make(map[string]bool)
	var out []string
	for _, ct := range proj.Members {
		for _, m := range ct.Mounts {
			if m.Name != "" && !seen[m.Name] {
				seen[m.Name] = true
				out = append(out, m.Name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// openCompose opens the Compose detail view on Overview.
func (a *App) openCompose(projectName string) {
	a.openComposeTab(projectName, composeTabOverview)
}

// openComposeTab opens a Compose project's detail page directly on tab.
func (a *App) openComposeTab(projectName, tab string) {
	if projectName == "" {
		return
	}
	a.leavePage()

	if tab == "" {
		tab = composeTabOverview
	}
	a.composeDetail = newComposeDetailState()
	a.detailRevision.Set(a.detailRevision.Peek() + 1)
	a.composeDetail.Project.Set(projectName)
	a.composeDetail.Tab.Set(tab)
	a.composeLogs.Filter.Set("")
	if proj, ok := composeProjectByName(a.containers.Peek(), projectName); ok {
		a.composeDetail.ShellTargetID.Set(defaultComposeShellTarget(proj))
	}

	a.setPage(pageComposeDetail)
	a.notice.Set(notice{})
	if a.containersState.Peek() == LoadIdle {
		a.RefreshContainers()
	}
	switch tab {
	case composeTabLogs:
		a.loadComposeLogs(projectName)
	case composeTabShell:
		a.startComposeTerminal()
	}
}

// openComposeServiceTab opens or switches the Compose detail view to the Logs
// or Shell tab pre-selected to a specific service/container.
func (a *App) openComposeServiceTab(projectName, serviceName, containerID, tab string) {
	if a.page.Get() != pageComposeDetail || a.composeDetail.Project.Peek() != projectName {
		a.openComposeTab(projectName, composeTabOverview)
	}
	cd := &a.composeDetail
	switch tab {
	case composeTabLogs:
		if serviceName != "" {
			cd.LogService.Set(serviceName)
		}
		if cd.Tab.Peek() != composeTabLogs {
			cd.Tab.Set(composeTabLogs)
		} else if a.composeLogs.Project.Peek() != projectName || a.composeLogs.State.Peek() != LoadLoaded {
			a.loadComposeLogs(projectName)
		}
	case composeTabShell:
		if containerID != "" {
			cd.ShellTargetID.Set(containerID)
		}
		if cd.Tab.Peek() != composeTabShell {
			cd.Tab.Set(composeTabShell)
		} else {
			a.startComposeTerminal()
		}
	}
}

func (a *App) backToCompose() {
	if a.page.Get() == pageComposeDetail {
		a.stopComposeDetailActivity()
	}
	a.closeComposeLogs()
	a.setPage(pageCompose)
	a.notice.Set(notice{})
	a.RefreshContainers()
}

func (a *App) refreshComposeDetail() {
	a.RefreshContainers()
	if a.composeDetail.Tab.Peek() == composeTabLogs {
		if proj := a.composeDetail.Project.Peek(); proj != "" {
			a.loadComposeLogs(proj)
		}
	}
}

func (a *App) switchComposeDetailTab(tab, prev string) {
	if prev == "" {
		return
	}
	switch prev {
	case composeTabLogs:
		a.stopComposeLogs()
	case composeTabShell:
		a.stopComposeTerminal()
	}
	if a.closed || a.page.Get() != pageComposeDetail {
		return
	}
	projName := a.composeDetail.Project.Peek()
	switch tab {
	case composeTabOverview:
		// Nothing to start.
	case composeTabLogs:
		if a.composeLogs.Project.Peek() != projName || a.composeLogs.State.Peek() != LoadLoaded {
			a.loadComposeLogs(projName)
		}
	case composeTabShell:
		a.startComposeTerminal()
	default:
		a.composeDetail.Tab.Set(composeTabOverview)
	}
}

func (a *App) selectComposeShellTarget(containerID string) {
	cd := &a.composeDetail
	if cd.ShellTargetID.Peek() == containerID {
		return
	}
	cd.ShellTargetID.Set(containerID)
	if a.page.Peek() == pageComposeDetail && cd.Tab.Peek() == composeTabShell {
		a.startComposeTerminal()
	}
}

func (a *App) startComposeTerminal() {
	cd := &a.composeDetail
	projName := cd.Project.Peek()
	proj, ok := composeProjectByName(a.containers.Peek(), projName)
	if !ok || len(proj.Members) == 0 {
		a.stopComposeTerminal()
		return
	}
	targetID := cd.ShellTargetID.Peek()
	var target *container.Summary
	for i := range proj.Members {
		if proj.Members[i].ID == targetID {
			target = &proj.Members[i]
			break
		}
	}
	if target == nil {
		targetID = defaultComposeShellTarget(proj)
		cd.ShellTargetID.Set(targetID)
		for i := range proj.Members {
			if proj.Members[i].ID == targetID {
				target = &proj.Members[i]
				break
			}
		}
	}
	if target == nil || target.State != container.StateRunning {
		a.stopComposeTerminal()
		return
	}
	gen := a.composeDetailGen
	id := target.ID
	a.startTerminalFor(&cd.shell, id, func() bool {
		return !a.closed &&
			gen == a.composeDetailGen &&
			a.page.Get() == pageComposeDetail &&
			cd.Project.Get() == projName &&
			cd.ShellTargetID.Get() == id &&
			cd.Tab.Get() == composeTabShell
	})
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
	a.listToolbar("Compose", "boxes", a.composeFilter, a.containersState, a.RefreshContainers, nil, nil)

	compact := compactTable()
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
		listEmpty("boxes", tr(lang, "No Compose projects"), tr(lang, "Containers started with Docker Compose appear here grouped by project."), "", nil)
		return
	}
	if len(rows) == 0 {
		listEmpty("search", tr(lang, "No Compose projects match the filter."), "", tr(lang, "Clear filter"), func() { a.composeFilter.Set("") })
		return
	}

	ui.ScrollView().TrackScroll(a.listScroll[pageCompose]).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			for _, proj := range rows {
				a.composeProjectCard(proj, compact)
			}
		})
	})
}

func (a *App) composeProjectCard(proj composeProject, compact bool) {
	projName := proj.Name
	lang := a.lang.Peek()
	layout.Panel(func() {
		ui.Dynamic(func() {
			collapsed := a.composeCollapsed.Get()[projName]
			pending := a.composePending.Get()[projName]

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				glyph := "chevron-down"
				if collapsed {
					glyph = "chevron-right"
				}
				foldLabel := tr(lang, "Collapse")
				if collapsed {
					foldLabel = tr(lang, "Expand")
				}
				button.IconButton(foldLabel, glyph, func() {
					updateMap(a.composeCollapsed, func(m map[string]bool) { m[projName] = !m[projName] })
				}).Key("compose-fold:"+projName).Label("Toggle "+projName).Tooltip(foldLabel).
					Style(s.Size(28), s.NoShrink(true), s.BorderWidth(0), s.Background(s.Transparent))

				ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Icon(icon.Must("boxes")).Style(s.Size(16), s.NoShrink(true), s.TextColor(s.Palette.Accent))
						ui.ButtonBase().OnClick(func() { a.openCompose(projName) }).
							Key("compose-detail:"+projName).Label("Open Compose "+projName).Tooltip(projName).
							Style(s.Height(24), s.MinWidth(0), s.Shrink(1), s.Align(s.Center), s.Background(s.Transparent), s.Cursor(s.CursorPointer)).
							Children(func() {
								ui.Text(projName).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(13), s.FontWeight(650), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.Ellipsis("…"))
							})
						variant := display.BadgeNeutral
						if proj.Running == len(proj.Members) && proj.Running > 0 {
							variant = display.BadgeSuccess
						} else if proj.Running > 0 {
							variant = display.BadgeWarning
						}
						display.Badge(composeRunningLabel(lang, proj.Running, len(proj.Members)), display.BadgeOptions{Variant: variant}).
							Style(s.AlignSelf(s.Center), s.NoShrink(true), s.Padding(1, 6))
					})
					if wd := proj.WorkingDir; wd != "" {
						c := ui.Current()
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
							typography.Caption(wd).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…")).Tooltip(wd)
							copyLabel := tr(lang, "Copy path")
							button.IconButton(copyLabel, "copy", func() {
								c.WriteClipboard(wd)
								c.Toast(tr(lang, "Copied"))
							}).Key("compose-copy-wd:"+projName).Tooltip(copyLabel).
								Style(s.Size(22), s.NoShrink(true), s.BorderWidth(0), s.Background(s.Transparent))
							button.IconButton(tr(lang, "Open folder"), "folder-open", func() {
								_ = a.openExternal("file://" + wd)
							}).Key("compose-open-wd:"+projName).Label("Open folder "+projName).Tooltip(wd).
								Style(s.Size(22), s.NoShrink(true), s.BorderWidth(0), s.Background(s.Transparent))
						})
					}
				})

				if pending != "" {
					typography.Caption(tr(lang, pending)+"…").Style(s.NoShrink(true), s.SingleLine(true))
					return
				}
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(4)).Children(func() {
					toolbarAt(1250, tr(lang, "Logs"), "scroll-text", func() { a.openComposeTab(projName, composeTabLogs) }).Key("compose-logs:" + projName)
					toolbarAt(1250, tr(lang, "Shell"), "terminal", func() { a.openComposeTab(projName, composeTabShell) }).Key("compose-shell:" + projName)
					toolbarDivider()
					action := func(verb, key string) {
						toolbarAt(1250, tr(lang, verb), actionGlyph(verb), func() { a.composeAction(projName, verb) }).Key(key + ":" + projName)
					}
					if proj.Running < len(proj.Members) {
						action(actionStart, "compose-start")
					}
					if proj.Running > 0 {
						action(actionStop, "compose-stop")
						action(actionRestart, "compose-restart")
					}
					toolbarAt(1250, tr(lang, actionRemove), actionGlyph(actionRemove), func() { a.askRemoveComposeProject(proj) }).
						Key("compose-remove:" + projName).Style(s.TextColor(s.Palette.Danger))
				})
			})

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
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(4, 6), s.Radius(6), s.Background(s.Palette.Background), s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
		ui.Row().Style(s.Width(82), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			if service != "" {
				display.Badge(service, display.BadgeOptions{Variant: display.BadgeNeutral}).
					Style(s.MaxWidth(s.Fill), s.AlignSelf(s.Center), s.SingleLine(true), s.Ellipsis("…")).Tooltip(service)
			}
		})
		ui.ButtonBase().OnClick(func() { a.openContainer(ct.ID, name) }).
			Key("compose-open:"+ct.ID).Label("Open "+name).Tooltip(name).
			Style(s.Height(24), s.MinWidth(0), s.Grow(2), s.Basis(0), s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer)).
			Children(func() {
				ui.Text(name).Style(s.MinWidth(0), s.Shrink(1), s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.Ellipsis("…"))
			})
		ui.Text(ct.Image).Style(s.MinWidth(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Image)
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

// composeDetailView renders the dedicated detail view for one Compose project
// with Overview, Logs (switchable by service), and Shell (switchable by service).
func (a *App) composeDetailView() {
	lang := a.lang.Peek()
	cd := &a.composeDetail
	ui.DynamicOn(cd.Project.Get, func(projName string) {
		// Header row 1: Back, project icon & title, running badge, Refresh.
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
			toolbarButton(tr(lang, "Back"), "arrow-left", a.backToCompose).Key("compose-detail-back")
			detailHeading(projName, "boxes")
			ui.Dynamic(func() {
				if proj, ok := composeProjectByName(a.containers.Get(), projName); ok {
					variant := display.BadgeNeutral
					if proj.Running == len(proj.Members) && proj.Running > 0 {
						variant = display.BadgeSuccess
					} else if proj.Running > 0 {
						variant = display.BadgeWarning
					}
					display.Badge(composeRunningLabel(lang, proj.Running, len(proj.Members)), display.BadgeOptions{Variant: variant})
				}
			})
			refreshButton(lang, func() bool { return a.containersState.Get() == LoadLoading }, a.refreshComposeDetail).Key("compose-detail-refresh")
		})

		// Header row 2: service count & project-wide lifecycle controls.
		ui.Dynamic(func() {
			proj, ok := composeProjectByName(a.containers.Get(), projName)
			if !ok {
				return
			}
			pending := a.composePending.Get()[projName]
			ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
				meta := trPlural(lang, len(proj.Members), "service", "services", "个服务")
				if proj.WorkingDir != "" {
					meta += " · " + proj.WorkingDir
				}
				typography.Caption(meta).Style(s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(meta)
				if pending != "" {
					ui.Text(tr(a.lang.Peek(), pending)+"…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				} else {
					ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
						if proj.Running < len(proj.Members) {
							a.detailAction(actionStart, "compose-detail-start:"+projName, func() { a.composeAction(projName, actionStart) })
						}
						if proj.Running > 0 {
							a.detailAction(actionStop, "compose-detail-stop:"+projName, func() { a.composeAction(projName, actionStop) })
							a.detailAction(actionRestart, "compose-detail-restart:"+projName, func() { a.composeAction(projName, actionRestart) })
						}
						a.detailAction(actionRemove, "compose-detail-remove:"+projName, func() { a.askRemoveComposeProject(proj) })
					})
				}
			})
		})

		// A background refresh must not remount the log filter or terminal.
		type availability struct{ found, loading, failed bool }
		ui.DynamicOn(func() availability {
			state := a.containersState.Get()
			if state == LoadError {
				return availability{failed: true}
			}
			for _, ct := range a.containers.Get() {
				if strings.TrimSpace(ct.Labels[labelComposeProject]) == projName {
					return availability{found: true}
				}
			}
			return availability{loading: state != LoadLoaded}
		}, func(project availability) {
			switch {
			case project.loading:
				ui.Text(tr(lang, "Loading Compose projects…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				return
			case project.failed:
				ui.Dynamic(func() {
					a.errorState("Could not load Compose projects", a.containersErr.Get(), a.containersErrKind.Get() == docker.KindUnavailable, a.refreshComposeDetail)
				})
				return
			case !project.found:
				feedback.EmptyState("boxes", tr(lang, "Compose project not found"), tr(lang, "This Compose project has no containers on this daemon."), tr(lang, "Back"), a.backToCompose)
				return
			}
			translatedTabs("Compose sections", []string{composeTabOverview, composeTabLogs, composeTabShell}, cd.Tab, lang).Style(s.NoShrink(true))
			ui.Watch(cd.Tab.Get, a.switchComposeDetailTab)
			ui.DynamicOn(cd.Tab.Get, func(tab string) {
				switch tab {
				case composeTabLogs:
					a.composeLogsSection(projName)
				case composeTabShell:
					a.composeShellSection(projName)
				default:
					a.composeOverviewSection(projName)
				}
			})
		})
	})
}

func (a *App) composeOverviewSection(projName string) {
	lang := a.lang.Peek()
	cd := &a.composeDetail
	compact := compactTable()

	ui.Dynamic(func() {
		proj, ok := composeProjectByName(a.containers.Get(), projName)
		if !ok {
			return
		}
		cfgFiles := composeProjectConfigFiles(proj)
		nets := composeProjectNetworks(proj)
		vols := composeProjectVolumes(proj)

		size := ui.Current().Size()
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(func() float32 { return max(100, size.Get().Height*0.32) }), s.NoShrink(true)).Children(func() {
			// Card 1: Project metadata (working dir, config files, networks, volumes).
			layout.Panel(func() {
				inspectRow(tr(lang, "Project"), proj.Name, false)
				svcSummary := fmt.Sprintf("%d (%s)", len(proj.Members), composeRunningLabel(lang, proj.Running, len(proj.Members)))
				inspectRow(tr(lang, "Services"), svcSummary, false)

				if proj.WorkingDir != "" {
					wd := proj.WorkingDir
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						typography.Caption(tr(lang, "Working dir")).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
						ui.Text(wd).Selectable().Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(wd)
						button.CopyButton(tr(lang, "Copy path"), wd, button.CopyButtonOptions{}).Key("cd-copy-wd:"+projName).Style(s.Height(20), s.Padding(0, 6), s.FontSize(11), s.NoShrink(true))
						button.IconButton(tr(lang, "Open folder"), "folder-open", func() {
							_ = a.openExternal("file://" + wd)
						}).Key("cd-open-wd:"+projName).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted), s.NoShrink(true)).Tooltip(tr(lang, "Open folder") + " " + wd)
					})
				}

				for i, cfg := range cfgFiles {
					path := cfg
					lbl := tr(lang, "Config files")
					if i > 0 {
						lbl = ""
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						if lbl != "" {
							typography.Caption(lbl).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
						} else {
							ui.Box().Style(s.Width(96), s.NoShrink(true))
						}
						ui.Text(path).Selectable().Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(path)
						button.CopyButton(tr(lang, "Copy path"), path, button.CopyButtonOptions{}).Key(fmt.Sprintf("cd-copy-cfg:%s:%d", projName, i)).Style(s.Height(20), s.Padding(0, 6), s.FontSize(11), s.NoShrink(true))
					})
				}

				if len(nets) > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						typography.Caption(tr(lang, "Networks")).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
						ui.Row().Style(s.Grow(1), s.Basis(0), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
							for _, nr := range nets {
								n := nr
								inlineLink("cd-net:"+n.Name, n.Name, "Inspect network "+n.Name, func() {
									a.openNetworkByName(n.ID, n.Name)
								})
							}
						})
					})
				}

				if len(vols) > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						typography.Caption(tr(lang, "Volumes")).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
						ui.Row().Style(s.Grow(1), s.Basis(0), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
							for _, vn := range vols {
								v := vn
								inlineLink("cd-vol:"+v, v, "Inspect volume "+v, func() {
									a.openVolumeByName(v)
								})
							}
						})
					})
				}
			}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(5))
		})

		// Services table header + framed appTable.
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			a.sectionHeading("Services", "layers")
			display.Badge(fmt.Sprintf("%d", len(proj.Members)), display.BadgeOptions{Variant: display.BadgeNeutral})
		})

		isCompact := compact.Get()
		svcWidth, portsWidth, actionsWidth := float32(110), float32(105), float32(166)
		if isCompact {
			svcWidth, portsWidth, actionsWidth = 104, 86, 166
		}
		cols := []ui.TableColumn{
			{Title: tr(lang, "Service"), ID: "service", Width: svcWidth},
			{Title: tr(lang, "Container"), ID: "container", MinWidth: 130},
			{Title: tr(lang, "Image"), ID: "image", MinWidth: 130},
			{Title: tr(lang, "State"), ID: "state", Width: 96},
			{Title: tr(lang, "Ports"), ID: "ports", Width: portsWidth},
			{Title: tr(lang, "Actions"), ID: "actions", Width: actionsWidth, Fixed: true},
		}
		appTable("Compose services", nil, proj.Members, func(ct container.Summary) string { return ct.ID }, cols, func(ct container.Summary, col int) {
			svc := composeServiceName(ct)
			name := displayContainerName(ct)
			switch col {
			case 0:
				display.Badge(svc, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.AlignSelf(s.Center))
			case 1:
				button.Ghost(name, func() { a.openContainer(ct.ID, name) }).
					Key("cd-open-ctr:"+ct.ID).Label("Open "+name).
					Style(s.Height(24), s.Padding(1, 3), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.TextAlign(s.Start), s.SingleLine(true), s.Ellipsis("…")).
					Tooltip("Open " + name + ": details and logs")
			case 2:
				ui.Text(ct.Image).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ct.Image)
			case 3:
				a.stateText(ct.State)
			case 4:
				a.containerPortCell("cd-port:"+ct.ID, lang, ct)
			case 5:
				ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
					button.IconButton(tr(lang, "Logs")+" "+svc, "scroll-text", func() {
						a.openComposeServiceTab(projName, svc, ct.ID, composeTabLogs)
					}).Key("cd-svc-logs:"+ct.ID).Style(s.Size(24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)).Tooltip(tr(lang, "Logs") + ": " + svc)
					button.IconButton(tr(lang, "Shell")+" "+svc, "terminal", func() {
						a.openComposeServiceTab(projName, svc, ct.ID, composeTabShell)
					}).Key("cd-svc-shell:"+ct.ID).Style(s.Size(24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted)).Tooltip(tr(lang, "Shell") + ": " + svc)
					a.containerActionsCell(ct, true)
				})
			}
		}, nil, cd.ActiveService, func(ct container.Summary) { a.openContainer(ct.ID, displayContainerName(ct)) }, "ports", "image").Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}

func (a *App) filteredComposeLogs(entries []composeLogEntry) []composeLogEntry {
	cd := &a.composeDetail
	svc := cd.LogService.Get()
	lvl := cd.LogLevel.Get()
	q := strings.ToLower(strings.TrimSpace(a.composeLogs.Filter.Get()))
	if (svc == "" || svc == logLevelAll) && (lvl == "" || lvl == logLevelAll) && q == "" {
		return entries
	}
	out := make([]composeLogEntry, 0, len(entries))
	for _, e := range entries {
		if svc != "" && svc != logLevelAll && e.service != svc {
			continue
		}
		if lvl != "" && lvl != logLevelAll && detectLogLevel(e.text) != lvl {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.service), q) && !strings.Contains(strings.ToLower(e.text), q) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (a *App) composeLogsSection(projName string) {
	lang := a.lang.Peek()
	cl := &a.composeLogs
	cd := &a.composeDetail

	// Toolbar row 1: title, Copy, Reload.
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		a.sectionHeading(tr(lang, "Stack logs: ")+projName, "scroll-text")
		ui.Spacer()
		toolbarCopy(lang, "Copy", "copy", func() string {
			filtered := a.filteredComposeLogs(cl.Lines.Peek())
			var b strings.Builder
			for i, e := range filtered {
				if i > 0 {
					b.WriteByte('\n')
				}
				b.WriteByte('[')
				b.WriteString(e.service)
				b.WriteString("] ")
				b.WriteString(e.text)
			}
			return b.String()
		}).Key("compose-logs-copy")
		toolbarButton(tr(lang, "Reload logs"), "refresh-cw", func() { a.loadComposeLogs(projName) }).Key("compose-logs-reload").Disabled(func() bool { return cl.State.Get() == LoadLoading })
	})

	// Toolbar row 2: search, service switcher, level filter, wrap toggle.
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		filterField(cl.Filter, tr(lang, "Filter stack logs")).Key("compose-logs-filter").Style(s.Grow(1), s.Basis(0), s.MaxWidth(240))
		ui.Dynamic(func() {
			var services []string
			if proj, ok := composeProjectByName(a.containers.Get(), projName); ok {
				services = composeServiceNames(proj)
			}
			opts := make([]string, 0, len(services)+1)
			opts = append(opts, logLevelAll)
			opts = append(opts, services...)
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
				typography.Caption(tr(lang, "Service")).Style(s.SingleLine(true), s.NoShrink(true))
				translatedDropdown("Compose log service", opts, cd.LogService, lang, nil).
					Key("compose-logs-svc:"+projName+":"+strings.Join(services, ",")).
					Style(s.Width(164), s.MinWidth(120), s.Height(28), s.Padding(2, 6))
			})
		})
		translatedDropdown("Log level", logLevelOptions, cd.LogLevel, lang, nil).Key("compose-logs-level").Style(s.Width(84), s.MinWidth(74), s.Height(28), s.Padding(2, 6))
		choice.Toggle(tr(lang, "Wrap"), cd.LogWrap).Key("compose-logs-wrap")
	})

	ui.Dynamic(func() {
		switch cl.State.Get() {
		case LoadIdle, LoadLoading:
			ui.Text(tr(lang, "Loading stack logs…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			layout.Panel(func() {
				ui.Text(tr(lang, cl.Err.Get())).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
				button.Solid(tr(lang, "Retry logs"), func() { a.loadComposeLogs(projName) })
			}).Style(s.Width(s.Fill), s.Padding(12, 14))
			return
		}

		all := cl.Lines.Get()
		if len(all) == 0 {
			ui.Text(tr(lang, "No log output from this stack.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		filtered := a.filteredComposeLogs(all)
		if len(filtered) == 0 {
			ui.Text(tr(lang, "No stack log lines match the filter.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		if len(filtered) != len(all) {
			msg := fmt.Sprintf("%d of %d lines", len(filtered), len(all))
			if lang == langZH {
				msg = fmt.Sprintf("%d / %d 行", len(filtered), len(all))
			}
			typography.Caption(msg).Style(s.NoShrink(true))
		}

		wrap := cd.LogWrap.Get()
		layout.Panel(func() {
			ui.List(filtered, func(e composeLogEntry) int { return e.num }, func(e composeLogEntry, _ ui.ListRow) {
				var lineStyle s.Attr
				if wrap {
					lineStyle = s.Of(s.Font("monospace"), s.FontSize(11.5), s.LineHeight(1.3), s.Grow(1), s.Basis(0))
				} else {
					lineStyle = s.Of(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0))
				}
				switch detectLogLevel(e.text) {
				case logLevelError:
					lineStyle = s.Of(lineStyle, s.TextColor(s.Palette.Danger))
				case logLevelWarn:
					lineStyle = s.Of(lineStyle, s.TextColor(s.Palette.Warning))
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Start)).Children(func() {
					ui.Text("["+e.service+"]").Style(s.Font("monospace"), s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.NoShrink(true))
					ui.Text(e.text).Style(lineStyle).Tooltip(e.text)
				})
			}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0)).Label("Compose stack logs").Selectable()
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(100), s.Padding(8, 10))
	})
}

func (a *App) composeShellSection(projName string) {
	lang := a.lang.Peek()
	cd := &a.composeDetail
	sh := &cd.shell

	ui.Dynamic(func() {
		proj, ok := composeProjectByName(a.containers.Get(), projName)
		if !ok || len(proj.Members) == 0 {
			ui.Text(tr(lang, "No services available in this Compose project.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		targets := composeShellTargets(proj)
		labels := make([]string, len(targets))
		idByLabel := make(map[string]string, len(targets))
		labelByID := make(map[string]string, len(targets))
		targetByID := make(map[string]composeShellTarget, len(targets))
		for i, t := range targets {
			labels[i] = t.Label
			idByLabel[t.Label] = t.ID
			labelByID[t.ID] = t.Label
			targetByID[t.ID] = t
		}

		curID := cd.ShellTargetID.Get()
		curTarget, exists := targetByID[curID]
		if !exists {
			fallback := defaultComposeShellTarget(proj)
			curTarget = targetByID[fallback]
			curID = curTarget.ID
		}

		dispLabel := ui.NewSignal(labelByID[curID])
		ui.Watch(cd.ShellTargetID.Get, func(nextID, prev string) {
			if prev == "" {
				return
			}
			if lbl, ok := labelByID[nextID]; ok && dispLabel.Peek() != lbl {
				dispLabel.Set(lbl)
			}
		})

		// Toolbar: Service switcher, container state, Shell binary, status/actions.
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			typography.Caption(tr(lang, "Service")).Style(s.SingleLine(true), s.NoShrink(true))
			choice.Dropdown("Compose shell service", labels, dispLabel).
				Key("compose-shell-svc:"+projName+":"+strings.Join(labels, ",")).
				Style(s.Width(154), s.MinWidth(112), s.Height(26), s.Padding(2, 6)).
				OnChange(func() {
					if nextID, ok := idByLabel[dispLabel.Peek()]; ok {
						a.selectComposeShellTarget(nextID)
					}
				})
			a.stateText(curTarget.State)
			choice.Dropdown("Shell binary", shellCommandOptions, sh.shellCmd).
				Key("compose-shell-cmd").
				Style(s.Width(104), s.MinWidth(92), s.Height(26), s.Padding(2, 6)).
				OnChange(func() {
					a.startComposeTerminal()
				})
			ui.Spacer()
			ui.Dynamic(func() {
				if curTarget.State != container.StateRunning {
					if pending := a.pending.Get()[curTarget.ID]; pending != "" {
						ui.Text(tr(a.lang.Peek(), pending)+"…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					} else {
						button.Solid(tr(lang, "Start"), func() { a.containerAction(curTarget.ID, actionStart) }).Key("compose-shell-start-ctr").Style(s.Height(26), s.Padding(2, 10))
					}
					return
				}
				switch {
				case sh.err.Get() != "":
					toolbarButton(tr(lang, "Retry shell"), "terminal", a.startComposeTerminal).Key("compose-shell-retry")
				case sh.exit.Get() != nil:
					ui.Textf("%s %d", tr(lang, "Exit code"), *sh.exit.Get()).Style(s.FontSize(12))
					toolbarButton(tr(lang, "New shell"), "terminal", a.startComposeTerminal).Key("compose-shell-new")
				case sh.term.Get() != nil:
					typography.Caption(tr(lang, "Leaving this tab closes the shell.")).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(tr(lang, "Leaving this tab closes the shell."))
				case sh.cancel != nil:
					ui.Spinner().Style(s.Size(14))
					typography.Caption(tr(lang, "Starting shell…"))
				default:
					typography.Caption(tr(lang, "No shell is running."))
					toolbarButton(tr(lang, "Start shell"), "terminal", a.startComposeTerminal).Key("compose-shell-start")
				}
			})
		})

		if curTarget.State != container.StateRunning {
			feedback.EmptyState(
				"terminal",
				curTarget.Label,
				tr(lang, "Start this service to open an interactive shell."),
				tr(lang, "Start"),
				func() { a.containerAction(curTarget.ID, actionStart) },
			)
			return
		}

		ui.Show(func() bool { return sh.err.Get() != "" }, func() {
			ui.Text(sh.err).Selectable().Style(s.Width(s.Fill), s.TextColor(s.Palette.Danger), s.FontSize(12.5), s.LineHeight(1.35))
		})
		ui.DynamicOn(sh.term.Get, func(term *terminal.Terminal) {
			if term != nil {
				terminal.View(term).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Focus()
			}
		})
	})
}

func (a *App) askRemoveComposeProject(proj composeProject) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf(a.tr("Remove Compose project %q?"), proj.Name),
		Body:        fmt.Sprintf(a.tr("This stops and permanently deletes all %s in this project. Volumes are kept."), trPlural(a.lang.Peek(), len(proj.Members), "container", "containers", "个容器")),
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
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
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
	a.runDaemonTask(func(task daemonTask) {
		var failures []string
		var unavailable error
		for _, ct := range targets {
			if task.ctx.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(task.ctx, timeout)
			err := performContainerAction(ctx, engine, ct.ID, verb)
			cancel()
			if err != nil {
				if docker.KindOf(err) == docker.KindUnavailable {
					unavailable = err
				}
				failures = append(failures, displayContainerName(ct)+" — "+docker.UserMessage(err))
			}
		}
		task.post(func() {
			updateMap(a.composePending, func(m map[string]string) { delete(m, projectName) })
			lang := a.lang.Peek()
			if len(failures) > 0 {
				if unavailable != nil {
					a.noteDaemonError(unavailable)
				}
				n := batchFailure(lang, verb, len(targets)-len(failures), failures)
				n.text = projectName + " · " + n.text
				a.notice.Set(n)
				a.RefreshContainers()
				return
			}
			count := trPlural(lang, len(targets), "container", "containers", "个容器")
			msg := notice{text: actionSuccess(lang, verb, fmt.Sprintf(tr(lang, "%s in %s"), count, projectName))}
			if verb == actionRemove && a.page.Get() == pageComposeDetail && a.composeDetail.Project.Peek() == projectName {
				a.backToCompose()
				a.notice.Set(msg)
				return
			}
			a.notice.Set(msg)
			a.RefreshContainers()
		})
	})
}
