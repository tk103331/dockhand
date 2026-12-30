package app

import (
	"context"
	"strings"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/navigation"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

// defaultLogTail is the number of log lines loaded when the Logs tab opens.
const defaultLogTail = "200"

// logTailOptions are the line counts offered by the log viewer.
var logTailOptions = []string{"100", "200", "500", "1000", "2000"}

// logLine is one numbered log line, numbered so its list key stays stable as
// the buffer drops old lines from the front.
type logLine struct {
	num  int
	text string
}

const (
	tabOverview = "Overview"
	tabLogs     = "Logs"
	tabStats    = "Stats"
	tabShell    = "Shell"
)

// openContainer starts on Overview. Other tabs load on demand.
func (a *App) openContainer(id, name string) {
	a.stopDetailActivity()
	a.detail = newDetailState()
	a.detail.ID.Set(id)
	a.detail.Name.Set(name)
	a.page.Set(pageDetail)
	a.sidebarSel.Set(string(pageDetail))
	a.notice.Set(notice{})
	a.refreshDetail()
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
		a.stopDetailActivity()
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
				a.stopDetailActivity()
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
			// Start the selected tab's work that refreshDetail reset: logs
			// reload for the new TTY setting, and a stats poll stopped by an
			// earlier inspect error resumes (a first watch pass now starts
			// nothing).
			switch a.detail.Tab.Get() {
			case tabLogs:
				a.loadLogs()
			case tabStats:
				a.startStatsPoll()
			}
		})
	})
}

// switchDetailTab runs for both pointer and programmatic selection.
func (a *App) switchDetailTab(tab, prev string) {
	// The watch's first pass has no previous tab: openContainer and
	// refreshDetail start the default tab's work themselves. Starting here
	// would silently open a new shell when the tabs return after an inspect
	// error, without the user asking for one.
	if prev == "" {
		return
	}
	d := &a.detail
	switch prev {
	case tabLogs:
		d.LogsSeq++
		a.stopLogs()
	case tabStats:
		a.stopStatsPoll()
	case tabShell:
		a.stopTerminal()
	}
	if a.closed || a.page.Get() != pageDetail {
		return
	}
	switch tab {
	case tabOverview:
		// Nothing to start.
	case tabLogs:
		// Preserve the snapshot when the user paused following.
		if !d.LogsStreaming.Get() && (d.LogsFollow.Get() || d.LogsState.Get() != LoadLoaded) {
			a.loadLogs()
		}
	case tabStats:
		a.startStatsPoll()
	case tabShell:
		a.startTerminal()
	default:
		// An unknown tab value falls back to the summary.
		d.Tab.Set(tabOverview)
	}
}

func (a *App) detailView() {
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		button.IconLabel("Back", "arrow-left", a.backToContainers)
		typography.Heading(d.Name, 3).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.Name)
		ui.Dynamic(func() {
			if d.InspectState.Get() == LoadLoaded && d.Inspect.Get().State != nil {
				a.stateText(d.Inspect.Get().State.Status)
			}
		})
		ui.Spacer()
		button.RefreshButton("Refresh", func() bool { return d.InspectState.Get() == LoadLoading }, a.refreshDetail)
	})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		typography.Caption(func() string { return "Container " + shortID(d.ID.Get()) }).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.ID)
		ui.Spacer()
		ui.Show(func() bool { return d.InspectState.Get() == LoadLoaded }, a.detailActions)
	})

	ui.Show(func() bool { return d.InspectState.Get() == LoadError }, func() {
		ui.Dynamic(func() {
			a.errorState("Could not inspect container", d.InspectErr.Get(), d.InspectErrKind.Get() == docker.KindUnavailable, func() {
				a.RefreshStatus()
				a.refreshDetail()
			})
		})
	}, func() {
		navigation.UnderlineTabs("Container sections", []string{tabOverview, tabLogs, tabStats, tabShell}, d.Tab).Style(s.NoShrink(true))
		ui.Watch(d.Tab.Get, a.switchDetailTab)
		ui.DynamicOn(d.Tab.Get, func(tab string) {
			switch tab {
			case tabLogs:
				a.logsSection()
			case tabStats:
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(a.statsSection)
			case tabShell:
				a.terminalSection()
			default:
				a.inspectSection()
			}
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
		ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			if running {
				actionButton(false, actionStop, "detail-stop", func() { a.containerAction(d.ID.Get(), actionStop) })
				actionButton(false, actionRestart, "detail-restart", func() { a.containerAction(d.ID.Get(), actionRestart) })
			} else {
				actionButton(false, actionStart, "detail-start", func() { a.containerAction(d.ID.Get(), actionStart) })
			}
			actionButton(false, actionRemove, "detail-remove", func() {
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
		layout.Panel(func() {
			sectionHeading("Inspect", "clipboard-list")
			ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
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
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, 12), s.Gap(6))
	})
}

// inspectRow is one label/value line of the inspect summary. Long values
// such as the ID keep their full text in a tooltip.
func inspectRow(label, value string, mono bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
		if label != "" {
			typography.Caption(label).Style(s.Width(92), s.NoShrink(true), s.SingleLine(true))
		} else {
			ui.Box().Style(s.Width(92), s.NoShrink(true))
		}
		el := ui.Text(value).Style(s.FontSize(12.5), s.Grow(1), s.Basis(0))
		if mono {
			el.Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"))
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
func (a *App) logsSection() {
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		sectionHeading("Container output", "scroll-text")
		ui.Spacer()
		choice.Dropdown("Log lines", logTailOptions, d.LogsTail).Key("logs-tail").Style(s.Width(76), s.MinWidth(76), s.Height(28), s.Padding(2, 6)).OnChange(a.loadLogs)
		ui.Show(compactWindow(), func() {
			ui.Show(d.LogsFollow, func() {
				button.IconButton("Stop following", "pause", a.stopFollowing).Key("logs-stop").Style(s.Size(28))
			}, func() {
				button.IconButton("Follow", "play", a.startFollowing).Key("logs-follow").Style(s.Size(28))
			})
			button.IconButton("Reload logs", "refresh-cw", a.loadLogs).Key("logs-reload").Style(s.Size(28))
		}, func() {
			ui.Show(d.LogsFollow, func() {
				button.Soft("Stop following", a.stopFollowing).Key("logs-stop").Style(s.Height(28), s.Padding(2, 8))
			}, func() {
				button.Outline("Follow", a.startFollowing).Key("logs-follow").Style(s.Height(28), s.Padding(2, 8))
			})
			button.RefreshButton("Reload logs", func() bool { return d.LogsState.Get() == LoadLoading }, a.loadLogs).Key("logs-reload").Style(s.Height(28), s.Padding(2, 8))
		})
	})

	ui.Dynamic(func() {
		switch d.LogsState.Get() {
		case LoadIdle:
			ui.Text("Waiting for the container details before loading logs…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			layout.Panel(func() {
				ui.Text(d.LogsErr).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.MaxWidth(640), s.LineHeight(1.35))
				button.Solid("Retry logs", a.loadLogs)
			}).Style(s.Width(s.Fill), s.Padding(12, 14))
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
		// Docker supplies raw lines without levels. LogList would add INFO to
		// each line and force follow mode even after Stop following.
		layout.Panel(func() {
			list := ui.List(lines, func(l logLine) int { return l.num }, func(l logLine, r ui.ListRow) {
				ui.Text(l.text).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(l.text)
			})
			if followEnd {
				list.FollowEnd()
			}
			list.Style(s.Grow(1), s.Basis(0)).Label("Container logs")
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(70), s.Padding(8, 10))
	})
}
