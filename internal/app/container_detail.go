package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

// defaultLogTail is the number of log lines loaded when the detail view opens.
const defaultLogTail = "200"

// logTailOptions are the line counts offered by the log viewer.
var logTailOptions = []string{"100", "200", "500", "1000", "2000"}

// openContainer switches to the detail view of a container and loads its
// inspect summary and logs.
func (a *App) openContainer(id, name string) {
	a.stopDetailActivity()
	a.detail = detailState{
		ID:         id,
		Name:       name,
		LogsTail:   defaultLogTail,
		LogsFollow: true,
	}
	a.page = pageDetail
	a.notice = notice{}
	a.refreshDetail()
	a.startStatsPoll()
}

// refreshDetail reloads the inspect summary of the container shown and
// restarts its log stream once the details arrive.
func (a *App) refreshDetail() {
	id := a.detail.ID
	if id == "" {
		return
	}
	a.stopLogs()
	a.detail.InspectSeq++
	seq := a.detail.InspectSeq
	gen := a.detailGen
	a.detail.LogsSeq++
	a.detail.InspectState = LoadLoading
	a.detail.InspectErr = ""
	a.detail.InspectErrKind = ""
	a.detail.LogsState = LoadIdle
	a.detail.LogsErr = ""
	a.detail.Logs = nil
	a.detail.LogsBase = 0
	if a.engine == nil {
		a.detail.InspectState = LoadError
		a.detail.InspectErr = "Docker is not configured: no engine is available."
		a.detail.InspectErrKind = docker.KindUnavailable
		a.invalidate()
		return
	}
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		ins, err := engine.Inspect(ctx, id)
		a.post(func() {
			if a.closed || gen != a.detailGen || seq != a.detail.InspectSeq || a.detail.ID != id {
				return
			}
			if err != nil {
				a.detail.InspectState = LoadError
				a.detail.InspectErr = docker.UserMessage(err)
				a.detail.InspectErrKind = docker.KindOf(err)
				a.noteDaemonError(err)
				return
			}
			a.detail.Inspect = ins
			a.detail.InspectState = LoadLoaded
			a.detail.InspectErr = ""
			a.detail.Tty = ins.Config != nil && ins.Config.Tty
			if a.detail.Name == "" {
				a.detail.Name = shortID(id)
				if n := strings.TrimPrefix(ins.Name, "/"); n != "" {
					a.detail.Name = n
				}
			}
			a.loadLogs()
		})
	})
}

// detailView draws one container: header with actions, the inspect summary
// and the log viewer.
func (a *App) detailView(c *ui.Context) {
	t := c.Theme()
	d := &a.detail
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Button(c, "Back").OnClick(a.backToContainers)
		ui.Text(c, d.Name).FontSize(20).Bold().SingleLine().Ellipsis("…").Tooltip(d.Name)
		if d.InspectState == LoadLoaded && d.Inspect.State != nil {
			a.stateText(c, d.Inspect.State.Status)
		}
		ui.Spacer(c)
		if d.InspectState == LoadLoading {
			ui.Spinner(c).Size(14, 14)
		}
		ui.Button(c, "Refresh").OnClick(a.refreshDetail)
	})
	ui.Text(c, "Container "+shortID(d.ID)).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…").Tooltip(d.ID)

	if d.InspectState == LoadLoaded {
		a.detailActions(c)
	}

	if d.InspectState == LoadError {
		a.errorState(c, "Could not inspect container", d.InspectErr, d.InspectErrKind == docker.KindUnavailable, func() {
			a.RefreshStatus()
			a.refreshDetail()
		})
		return
	}
	ui.Row(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Gap(12).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Gap(10).Children(func() {
			a.inspectSection(c)
			a.logsSection(c)
		})
		ui.Column(c).Width(320).Shrink(0).FillHeight().Gap(10).Children(func() {
			a.statsSection(c)
			a.execSection(c)
		})
	})
}

// detailActions shows Start, Stop, Restart and Remove for the container open
// in the detail view.
func (a *App) detailActions(c *ui.Context) {
	t := c.Theme()
	d := &a.detail
	ui.Row(c).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
		if pending := a.pending[d.ID]; pending != "" {
			ui.Text(c, pending+"…").FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		running := d.Inspect.State != nil && d.Inspect.State.Running
		if running {
			ui.Button(c.Key("detail-stop"), actionStop).Height(26).Padding(2, 10).OnClick(func() { a.containerAction(d.ID, actionStop) })
			ui.Button(c.Key("detail-restart"), actionRestart).Height(26).Padding(2, 10).OnClick(func() { a.containerAction(d.ID, actionRestart) })
		} else {
			ui.Button(c.Key("detail-start"), actionStart).Height(26).Padding(2, 10).OnClick(func() { a.containerAction(d.ID, actionStart) })
		}
		ui.Button(c.Key("detail-remove"), actionRemove).Height(26).Padding(2, 10).TextColor(t.Danger).OnClick(func() {
			a.askRemoveContainer(d.ID, d.Name)
		})
	})
}

// inspectSection shows the inspect summary: ID, image, created, state,
// ports, environment count and mounts.
func (a *App) inspectSection(c *ui.Context) {
	t := c.Theme()
	d := &a.detail
	switch d.InspectState {
	case LoadIdle, LoadLoading:
		ui.Text(c, "Loading container details…").FontSize(12.5).TextColor(t.TextMuted)
		return
	case LoadError:
		return
	}
	ins := d.Inspect
	card := ui.Column(c).FillWidth().Shrink(0).Padding(10, 14).Gap(6).Radius(10).Background(t.Surface).Border(1, t.Border)
	card.Children(func() {
		ui.Text(c, "Inspect").FontSize(13).FontWeight(650).SingleLine()
		ui.Scroll(c).MaxHeight(210).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(5).Children(func() {
				inspectRow(c, "ID", insID(ins, d.ID), true)
				image := ins.Image
				if ins.Config != nil && ins.Config.Image != "" {
					image = ins.Config.Image
				}
				inspectRow(c, "Image", image, false)
				inspectRow(c, "Created", formatTimeRFC3339(ins.Created), false)
				inspectRow(c, "State", inspectStateLabel(ins.State), false)
				inspectRow(c, "Uptime", formatUptime(ins.State, time.Now()), false)
				inspectRow(c, "Ports", formatInspectPorts(ins.NetworkSettings), false)
				env := 0
				if ins.Config != nil {
					env = len(ins.Config.Env)
				}
				inspectRow(c, "Environment", plural(env, "variable", "variables"), false)
				mounts := formatMounts(ins.Mounts)
				if len(mounts) == 0 {
					inspectRow(c, "Mounts", "None", false)
				}
				for i, m := range mounts {
					label := "Mounts"
					if i > 0 {
						label = ""
					}
					inspectRow(c, label, m, false)
				}
			})
		})
	})
}

// inspectRow is one label/value line of the inspect summary. Long values
// such as the ID keep their full text in a tooltip.
func inspectRow(c *ui.Context, label, value string, mono bool) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
		if label != "" {
			ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(92).Shrink(0).SingleLine()
		} else {
			ui.Box(c).Width(92).Shrink(0)
		}
		el := ui.Text(c, value).FontSize(12.5).Grow(1).Basis(0)
		if mono {
			el.FontSize(11.5)
		}
		el.Tooltip(value)
	})
}

func insID(ins container.InspectResponse, fallback string) string {
	if ins.ID != "" {
		return ins.ID
	}
	return fallback
}

// inspectStateLabel renders the inspect state, as "running (running)" or
// "exited (stopped)".
func inspectStateLabel(st *container.State) string {
	if st == nil {
		return "unknown"
	}
	label := string(st.Status)
	if label == "" {
		label = "unknown"
	}
	switch {
	case st.Running:
		label += " (running)"
	case st.Status != "":
		label += " (stopped)"
	}
	return label
}

// logsSection draws the log viewer: tail size, follow control, reload and
// the streaming lines.
func (a *App) logsSection(c *ui.Context) {
	t := c.Theme()
	d := &a.detail
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "Logs").FontSize(13).FontWeight(650).SingleLine()
		if d.LogsState == LoadLoading {
			ui.Spinner(c).Size(13, 13)
		}
		ui.Spacer(c)
		ui.Text(c, "Lines").FontSize(12).TextColor(t.TextMuted).SingleLine()
		if ui.Select(c.Key("logs-tail"), &d.LogsTail, logTailOptions).Width(84).Height(26).Label("Log lines").Changed() {
			a.loadLogs()
		}
		if d.LogsFollow {
			ui.Button(c.Key("logs-stop"), "Stop following").Height(26).Padding(2, 10).OnClick(a.stopFollowing)
		} else {
			ui.Button(c.Key("logs-follow"), "Follow").Height(26).Padding(2, 10).OnClick(a.startFollowing)
		}
		ui.Button(c.Key("logs-reload"), "Reload logs").Height(26).Padding(2, 10).OnClick(a.loadLogs)
	})

	switch d.LogsState {
	case LoadIdle:
		ui.Text(c, "Waiting for the container details before loading logs…").FontSize(12.5).TextColor(t.TextMuted)
		return
	case LoadError:
		card := ui.Column(c).FillWidth().Shrink(0).Padding(12, 14).Gap(8).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, d.LogsErr).FontSize(12.5).TextColor(t.Danger).MaxWidth(640).LineHeight(1.35)
			ui.PrimaryButton(c, "Retry logs").OnClick(a.loadLogs)
		})
		return
	case LoadLoading:
		ui.Text(c, "Loading logs…").FontSize(12.5).TextColor(t.TextMuted)
		return
	}

	if len(d.Logs) == 0 {
		text := "No log output yet."
		if !d.LogsStreaming {
			text = "No logs to show."
		}
		ui.Text(c, text).FontSize(12.5).TextColor(t.TextMuted)
		return
	}

	d.LogsList.Key = func(i int) any { return d.LogsBase + i }
	d.LogsList.Label = func(i int) string { return d.Logs[i] }
	d.LogsList.FollowEnd = d.LogsFollow && d.LogsState == LoadLoaded
	ui.Column(c).FillWidth().Grow(1).Basis(0).Padding(8, 10).Radius(10).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.List(c, &d.LogsList, len(d.Logs), func(i int) {
			line := d.Logs[i]
			ui.Text(c, line).FontSize(11.5).SingleLine().Ellipsis("…").Tooltip(line)
		}).Grow(1).Basis(0)
	})
}
