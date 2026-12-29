package app

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

// defaultLogTail is the number of log lines loaded when the detail view opens.
const defaultLogTail = "200"

// logTailOptions are the line counts offered by the log viewer.
var logTailOptions = []string{"100", "200", "500", "1000", "2000"}

// logLine is one numbered log line, numbered so its list key stays stable as
// the buffer drops old lines from the front.
type logLine struct {
	num  int
	text string
}

// openContainer switches to the detail view of a container and loads its
// inspect summary and logs.
func (a *App) openContainer(id, name string) {
	a.stopDetailActivity()
	a.detail = newDetailState()
	a.detail.ID.Set(id)
	a.detail.Name.Set(name)
	a.page.Set(pageDetail)
	a.sidebarSel.Set(string(pageDetail))
	a.notice.Set(notice{})
	a.refreshDetail()
	a.startStatsPoll()
}

// refreshDetail reloads the inspect summary of the container shown and
// restarts its log stream once the details arrive.
func (a *App) refreshDetail() {
	id := a.detail.ID.Get()
	if id == "" {
		return
	}
	a.stopLogs()
	a.detail.InspectSeq++
	seq := a.detail.InspectSeq
	gen := a.detailGen
	a.detail.LogsSeq++
	a.detail.InspectState.Set(LoadLoading)
	a.detail.InspectErr.Set("")
	a.detail.InspectErrKind.Set(docker.Kind(""))
	a.detail.LogsState.Set(LoadIdle)
	a.detail.LogsErr.Set("")
	a.detail.Logs.Set(nil)
	a.detail.LogsBase.Set(0)
	if a.engine == nil {
		a.detail.InspectState.Set(LoadError)
		a.detail.InspectErr.Set("Docker is not configured: no engine is available.")
		a.detail.InspectErrKind.Set(docker.KindUnavailable)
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
			if a.closed || gen != a.detailGen || seq != a.detail.InspectSeq || a.detail.ID.Get() != id {
				return
			}
			if err != nil {
				a.detail.InspectState.Set(LoadError)
				a.detail.InspectErr.Set(docker.UserMessage(err))
				a.detail.InspectErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.detail.Inspect.Set(ins)
			a.detail.InspectState.Set(LoadLoaded)
			a.detail.InspectErr.Set("")
			a.detail.Tty.Set(ins.Config != nil && ins.Config.Tty)
			if a.detail.Name.Get() == "" {
				a.detail.Name.Set(shortID(id))
				if n := strings.TrimPrefix(ins.Name, "/"); n != "" {
					a.detail.Name.Set(n)
				}
			}
			a.loadLogs()
		})
	})
}

// detailView draws one container: header with actions, the inspect summary
// and the log viewer.
func (a *App) detailView() {
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Button("Back").OnClick(a.backToContainers)
		ui.Text(d.Name).Style(s.FontSize(20), s.FontWeight(s.Bold), s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.Name)
		ui.Dynamic(func() {
			if d.InspectState.Get() == LoadLoaded && d.Inspect.Get().State != nil {
				a.stateText(d.Inspect.Get().State.Status)
			}
		})
		ui.Spacer()
		ui.Show(func() bool { return d.InspectState.Get() == LoadLoading }, func() {
			ui.Spinner().Style(s.Width(14), s.Height(14))
		})
		ui.Button("Refresh").OnClick(a.refreshDetail)
	})
	ui.Text(func() string { return "Container " + shortID(d.ID.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.ID)

	ui.Show(func() bool { return d.InspectState.Get() == LoadLoaded }, func() {
		a.detailActions()
	})

	ui.Show(func() bool { return d.InspectState.Get() == LoadError }, func() {
		ui.Dynamic(func() {
			a.errorState("Could not inspect container", d.InspectErr.Get(), d.InspectErrKind.Get() == docker.KindUnavailable, func() {
				a.RefreshStatus()
				a.refreshDetail()
			})
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Gap(10)).Children(func() {
				a.inspectSection()
				a.logsSection()
			})
			ui.Column().Style(s.Width(320), s.NoShrink(true), s.Height(s.Fill), s.Gap(10)).Children(func() {
				a.statsSection()
				a.execSection()
			})
		})
	})
}

// detailActions shows Start, Stop, Restart and Remove for the container open
// in the detail view.
func (a *App) detailActions() {
	d := &a.detail
	ui.Dynamic(func() {
		if pending := a.pending.Get()[d.ID.Get()]; pending != "" {
			ui.Text(pending+"…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		running := d.Inspect.Get().State != nil && d.Inspect.Get().State.Running
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			if running {
				ui.Button(actionStop).Key("detail-stop").Style(s.Height(26), s.Padding(2, 10)).OnClick(func() { a.containerAction(d.ID.Get(), actionStop) })
				ui.Button(actionRestart).Key("detail-restart").Style(s.Height(26), s.Padding(2, 10)).OnClick(func() { a.containerAction(d.ID.Get(), actionRestart) })
			} else {
				ui.Button(actionStart).Key("detail-start").Style(s.Height(26), s.Padding(2, 10)).OnClick(func() { a.containerAction(d.ID.Get(), actionStart) })
			}
			ui.Button(actionRemove).Key("detail-remove").Style(s.Height(26), s.Padding(2, 10), s.TextColor(s.Palette.Danger)).OnClick(func() {
				a.askRemoveContainer(d.ID.Get(), d.Name.Get())
			})
		})
	})
}

// inspectSection shows the inspect summary: ID, image, created, state,
// ports, environment count and mounts.
func (a *App) inspectSection() {
	d := &a.detail
	ui.Dynamic(func() {
		switch d.InspectState.Get() {
		case LoadIdle, LoadLoading:
			ui.Text("Loading container details…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			return
		}
		ins := d.Inspect.Get()
		card := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 14), s.Gap(6), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		card.Children(func() {
			ui.Text("Inspect").Style(s.FontSize(13), s.FontWeight(650), s.SingleLine(true))
			ui.ScrollView().Style(s.MaxHeight(210), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
					inspectRow("ID", insID(ins, d.ID.Peek()), true)
					image := ins.Image
					if ins.Config != nil && ins.Config.Image != "" {
						image = ins.Config.Image
					}
					inspectRow("Image", image, false)
					inspectRow("Created", formatTimeRFC3339(ins.Created), false)
					inspectRow("State", inspectStateLabel(ins.State), false)
					inspectRow("Uptime", formatUptime(ins.State, time.Now()), false)
					inspectRow("Ports", formatInspectPorts(ins.NetworkSettings), false)
					env := 0
					if ins.Config != nil {
						env = len(ins.Config.Env)
					}
					inspectRow("Environment", plural(env, "variable", "variables"), false)
					mounts := formatMounts(ins.Mounts)
					if len(mounts) == 0 {
						inspectRow("Mounts", "None", false)
					}
					for i, m := range mounts {
						label := "Mounts"
						if i > 0 {
							label = ""
						}
						inspectRow(label, m, false)
					}
				})
			})
		})
	})
}

// inspectRow is one label/value line of the inspect summary. Long values
// such as the ID keep their full text in a tooltip.
func inspectRow(label, value string, mono bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
		if label != "" {
			ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(92), s.NoShrink(true), s.SingleLine(true))
		} else {
			ui.Box().Style(s.Width(92), s.NoShrink(true))
		}
		fontSize := 12.5
		if mono {
			fontSize = 11.5
		}
		el := ui.Text(value).Style(s.FontSize(fontSize), s.Grow(1), s.Basis(0))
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
func (a *App) logsSection() {
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text("Logs").Style(s.FontSize(13), s.FontWeight(650), s.SingleLine(true))
		ui.Show(func() bool { return d.LogsState.Get() == LoadLoading }, func() {
			ui.Spinner().Style(s.Width(13), s.Height(13))
		})
		ui.Spacer()
		ui.Text("Lines").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.Select(d.LogsTail, logTailOptions).Key("logs-tail").Style(s.Width(84), s.Height(26)).Label("Log lines").OnChange(a.loadLogs)
		ui.Show(func() bool { return d.LogsFollow.Get() }, func() {
			ui.Button("Stop following").Key("logs-stop").Style(s.Height(26), s.Padding(2, 10)).OnClick(a.stopFollowing)
		}, func() {
			ui.Button("Follow").Key("logs-follow").Style(s.Height(26), s.Padding(2, 10)).OnClick(a.startFollowing)
		})
		ui.Button("Reload logs").Key("logs-reload").Style(s.Height(26), s.Padding(2, 10)).OnClick(a.loadLogs)
	})

	ui.Dynamic(func() {
		switch d.LogsState.Get() {
		case LoadIdle:
			ui.Text("Waiting for the container details before loading logs…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			card := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			card.Children(func() {
				ui.Text(d.LogsErr).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.MaxWidth(640), s.LineHeight(1.35))
				ui.PrimaryButton("Retry logs").OnClick(a.loadLogs)
			})
			return
		case LoadLoading:
			ui.Text("Loading logs…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		if len(d.Logs.Get()) == 0 {
			text := "No log output yet."
			if !d.LogsStreaming.Get() {
				text = "No logs to show."
			}
			ui.Text(text).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		logs := d.Logs.Get()
		base := d.LogsBase.Get()
		lines := make([]logLine, len(logs))
		for i, line := range logs {
			lines[i] = logLine{num: base + i, text: line}
		}
		followEnd := d.LogsFollow.Get() && d.LogsState.Get() == LoadLoaded
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.Padding(8, 10), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			list := ui.List(lines, func(l logLine) int { return l.num }, func(l logLine, r ui.ListRow) {
				ui.Text(l.text).Style(s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(l.text)
			})
			if followEnd {
				list.FollowEnd()
			}
			list.Style(s.Grow(1), s.Basis(0))
		})
	})
}
