package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/input"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/navigation"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"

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
	tabFiles    = "Files"
	tabTop      = "Processes"
	tabDiff     = "Changes"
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
			case tabFiles:
				a.loadFiles(a.detail.files.Path.Get())
			case tabTop:
				a.loadTop()
			case tabDiff:
				a.loadDiff()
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
	case tabFiles:
		a.stopFiles()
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
	case tabFiles:
		a.loadFiles(d.files.Path.Get())
	case tabTop:
		a.loadTop()
	case tabDiff:
		a.loadDiff()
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
			if d.InspectState.Get() == LoadLoaded {
				ins := d.Inspect.Get()
				if ins.State != nil {
					a.stateText(ins.State.Status)
				}
				if ins.Config != nil {
					if proj := strings.TrimSpace(ins.Config.Labels[labelComposeProject]); proj != "" {
						display.Badge("Compose: "+proj, display.BadgeOptions{Variant: display.BadgeNeutral})
					}
				}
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
		navigation.UnderlineTabs("Container sections", []string{tabOverview, tabLogs, tabStats, tabShell, tabFiles, tabTop, tabDiff}, d.Tab).Style(s.NoShrink(true))
		ui.Watch(d.Tab.Get, a.switchDetailTab)
		ui.DynamicOn(d.Tab.Get, func(tab string) {
			switch tab {
			case tabLogs:
				a.logsSection()
			case tabStats:
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(a.statsSection)
			case tabShell:
				a.terminalSection()
			case tabFiles:
				a.filesSection()
			case tabTop:
				a.topSection()
			case tabDiff:
				a.diffSection()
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
		st := d.Inspect.Get().State
		running := st != nil && st.Running && !st.Paused
		paused := st != nil && st.Paused
		ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			switch {
			case paused:
				actionButton(false, actionUnpause, "detail-unpause", func() { a.containerAction(d.ID.Get(), actionUnpause) })
				actionButton(false, actionStop, "detail-stop", func() { a.containerAction(d.ID.Get(), actionStop) })
			case running:
				actionButton(false, actionPause, "detail-pause", func() { a.containerAction(d.ID.Get(), actionPause) })
				actionButton(false, actionStop, "detail-stop", func() { a.containerAction(d.ID.Get(), actionStop) })
				actionButton(false, actionRestart, "detail-restart", func() { a.containerAction(d.ID.Get(), actionRestart) })
			default:
				actionButton(false, actionStart, "detail-start", func() { a.containerAction(d.ID.Get(), actionStart) })
			}
			button.IconLabel("Rename", "pencil", func() {
				a.openRenameForm(d.ID.Get(), d.Name.Get())
			}).Key("detail-rename").Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent))
			button.IconLabel("Commit", "git-commit-horizontal", func() {
				a.openCommitForm(d.ID.Get(), d.Name.Get()+":snapshot")
			}).Key("detail-commit").Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent))
			button.IconLabel("Limits", "sliders-horizontal", func() {
				a.openUpdateForm(d.Inspect.Get())
			}).Key("detail-limits").Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent))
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
		showRaw := d.ShowRawJSON.Get()
		layout.Panel(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				sectionHeading("Inspect", "clipboard-list")
				ui.Spacer()
				rawLabel := "Raw JSON"
				if showRaw {
					rawLabel = "Summary"
				}
				button.IconLabel(rawLabel, "code", func() {
					d.ShowRawJSON.Set(!d.ShowRawJSON.Get())
				}).Key("detail-raw-json").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
				button.CopyButton("Copy ID", insID(ins, d.ID.Peek()), button.CopyButtonOptions{}).Key("detail-copy-id").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
			})
			if showRaw {
				rawBytes, _ := json.MarshalIndent(ins, "", "  ")
				rawStr := string(rawBytes)
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.NoShrink(true)).Children(func() {
					button.CopyButton("Copy JSON", rawStr, button.CopyButtonOptions{}).Key("detail-copy-json").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
				})
				ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
						for _, ln := range strings.Split(rawStr, "\n") {
							ui.Text(ln).Style(s.Font("monospace"), s.FontSize(11.5))
						}
					})
				})
				return
			}
			ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
					inspectRow("ID", insID(ins, d.ID.Peek()), true)
					imgName := ins.Image
					if ins.Config != nil && ins.Config.Image != "" {
						imgName = ins.Config.Image
					}
					inspectRow("Image", imgName, false)
					inspectRow("Created", formatTimeRFC3339(ins.Created), false)
					inspectRow("State", inspectStateLabel(ins.State), false)
					inspectRow("Uptime", formatUptime(ins.State, time.Now()), false)
					if ins.Config != nil && len(ins.Config.Entrypoint) > 0 {
						inspectRow("Entrypoint", strings.Join(ins.Config.Entrypoint, " "), true)
					}
					if ins.Config != nil && len(ins.Config.Cmd) > 0 {
						inspectRow("Command", strings.Join(ins.Config.Cmd, " "), true)
					}
					if ins.Config != nil && ins.Config.WorkingDir != "" {
						inspectRow("Working dir", ins.Config.WorkingDir, true)
					}
					if ins.HostConfig != nil && ins.HostConfig.RestartPolicy.Name != "" {
						rp := string(ins.HostConfig.RestartPolicy.Name)
						if ins.HostConfig.RestartPolicy.MaximumRetryCount > 0 {
							rp = fmt.Sprintf("%s:%d", rp, ins.HostConfig.RestartPolicy.MaximumRetryCount)
						}
						inspectRow("Restart", rp, false)
					}
					inspectRow("Ports", formatInspectPorts(ins.NetworkSettings), false)
					if urls := publishedPortURLs(ins.NetworkSettings); len(urls) > 0 {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Width(92), s.NoShrink(true))
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								for _, u := range urls {
									target := u
									button.IconLabel("Open "+target, "external-link", func() {
										if err := a.openExternal(target); err != nil {
											a.notice.Set(notice{text: "Could not open " + target + ": " + err.Error(), err: true})
										}
									}).Key("open-port:"+target).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
								}
							})
						})
					}
					envCount := 0
					if ins.Config != nil {
						envCount = len(ins.Config.Env)
					}
					inspectRow("Environment", plural(envCount, "variable", "variables"), false)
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

					// Detailed environment variables list.
					if ins.Config != nil && len(ins.Config.Env) > 0 {
						ui.Box().Style(s.Height(6))
						sectionHeading("Environment variables", "key")
						envVars := append([]string(nil), ins.Config.Env...)
						sort.Strings(envVars)
						for _, kv := range envVars {
							k, v, ok := strings.Cut(kv, "=")
							if !ok {
								inspectRow(kv, "", true)
							} else {
								inspectRow(k, v, true)
							}
						}
					}

					// Attached networks.
					if ins.NetworkSettings != nil && len(ins.NetworkSettings.Networks) > 0 {
						ui.Box().Style(s.Height(6))
						sectionHeading("Networks", "network")
						names := make([]string, 0, len(ins.NetworkSettings.Networks))
						for k := range ins.NetworkSettings.Networks {
							names = append(names, k)
						}
						sort.Strings(names)
						for _, name := range names {
							ep := ins.NetworkSettings.Networks[name]
							if ep == nil {
								continue
							}
							var parts []string
							if ep.IPAddress.IsValid() && !ep.IPAddress.IsUnspecified() {
								parts = append(parts, "IP "+ep.IPAddress.String())
							}
							if ep.Gateway.IsValid() && !ep.Gateway.IsUnspecified() {
								parts = append(parts, "GW "+ep.Gateway.String())
							}
							if len(ep.MacAddress) > 0 {
								parts = append(parts, "MAC "+ep.MacAddress.String())
							}
							val := "connected"
							if len(parts) > 0 {
								val = strings.Join(parts, " · ")
							}
							inspectRow(name, val, true)
						}
					}

					// Container labels.
					if ins.Config != nil && len(ins.Config.Labels) > 0 {
						ui.Box().Style(s.Height(6))
						sectionHeading("Labels", "tag")
						keys := make([]string, 0, len(ins.Config.Labels))
						for k := range ins.Config.Labels {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							inspectRow(k, ins.Config.Labels[k], true)
						}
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

// logsSection draws the log viewer: search, level filter, timestamps, tail
// size, follow control, clear, reload and the streaming lines.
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

	// Second bar: search, level filter, timestamps and Clear.
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		input.SearchInput(d.LogsFilter, input.SearchInputOptions{Placeholder: "Filter logs"}).Key("logs-filter").Style(s.Grow(1), s.Basis(0), s.MaxWidth(300))
		choice.Dropdown("Log level", logLevelOptions, d.LogsLevel).Key("logs-level").Style(s.Width(84), s.MinWidth(76), s.Height(28), s.Padding(2, 6))
		choice.Toggle("Timestamps", d.LogsTimestamps).Key("logs-timestamps").OnChange(a.loadLogs)
		ui.Spacer()
		button.IconLabel("Export", "download", a.exportLogs).Key("logs-export").Style(s.Height(26), s.Padding(2, 8))
		button.Ghost("Clear", a.clearLogs).Key("logs-clear").Style(s.Height(26), s.Padding(2, 8))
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

		logs := d.Logs.Get()
		if len(logs) == 0 {
			text := "No log output yet."
			if !d.LogsStreaming.Get() {
				text = "No logs to show."
			}
			ui.Text(text).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		base := d.LogsBase.Get()
		q := strings.ToLower(strings.TrimSpace(d.LogsFilter.Get()))
		lvl := d.LogsLevel.Get()
		lines := make([]logLine, 0, len(logs))
		for i, line := range logs {
			if lvl != "" && lvl != logLevelAll && detectLogLevel(line) != lvl {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(line), q) {
				continue
			}
			lines = append(lines, logLine{num: base + i, text: line})
		}

		if len(lines) == 0 {
			typography.Caption(fmt.Sprintf("0 of %d lines match the filter.", len(logs))).Style(s.NoShrink(true))
			return
		}
		if q != "" || (lvl != "" && lvl != logLevelAll) {
			typography.Caption(fmt.Sprintf("%d of %d lines", len(lines), len(logs))).Style(s.NoShrink(true))
		}

		followEnd := d.LogsFollow.Get() && d.LogsState.Get() == LoadLoaded && q == "" && (lvl == "" || lvl == logLevelAll)
		// Docker supplies raw lines without levels. LogList would add INFO to
		// each line and force follow mode even after Stop following.
		layout.Panel(func() {
			list := ui.List(lines, func(l logLine) int { return l.num }, func(l logLine, r ui.ListRow) {
				lineStyle := s.Of(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"))
				switch detectLogLevel(l.text) {
				case logLevelError:
					lineStyle = s.Of(lineStyle, s.TextColor(s.Palette.Danger))
				case logLevelWarn:
					lineStyle = s.Of(lineStyle, s.TextColor(s.Palette.Warning))
				}
				ui.Text(l.text).Style(lineStyle).Tooltip(l.text)
			})
			if followEnd {
				list.FollowEnd()
			}
			list.Style(s.Grow(1), s.Basis(0)).Label("Container logs")
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(70), s.Padding(8, 10))
	})
}

// publishedPortURLs returns clickable http:// URLs for published TCP ports.
func publishedPortURLs(ns *container.NetworkSettings) []string {
	if ns == nil || len(ns.Ports) == 0 {
		return nil
	}
	keys := make([]network.Port, 0, len(ns.Ports))
	for p := range ns.Ports {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
	var out []string
	seen := make(map[string]bool)
	for _, p := range keys {
		if p.Proto() != "" && p.Proto() != "tcp" {
			continue
		}
		for _, b := range ns.Ports[p] {
			if b.HostPort == "" {
				continue
			}
			host := "localhost"
			if b.HostIP.IsValid() && !b.HostIP.IsUnspecified() {
				host = b.HostIP.String()
			}
			scheme := "http"
			if b.HostPort == "443" || b.HostPort == "8443" {
				scheme = "https"
			}
			u := fmt.Sprintf("%s://%s:%s", scheme, host, b.HostPort)
			if !seen[u] {
				seen[u] = true
				out = append(out, u)
			}
		}
	}
	return out
}

// exportLogs writes the currently buffered container logs to a user-chosen file.
func (a *App) exportLogs() {
	lines := append([]string(nil), a.detail.Logs.Get()...)
	if len(lines) == 0 {
		a.notice.Set(notice{text: "No logs to export.", err: true})
		return
	}
	name := a.detail.Name.Get()
	if name == "" {
		name = shortID(a.detail.ID.Get())
	}
	a.runAsync(func() {
		dst, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "Export container logs",
			DefaultPath: name + ".log",
		})
		if err != nil {
			a.post(func() {
				if !a.closed {
					a.notice.Set(notice{text: "Could not open save dialog: " + err.Error(), err: true})
				}
			})
			return
		}
		if strings.TrimSpace(dst) == "" {
			return
		}
		writeErr := os.WriteFile(dst, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
		a.post(func() {
			if a.closed {
				return
			}
			if writeErr != nil {
				a.notice.Set(notice{text: "Could not save logs: " + writeErr.Error(), err: true})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Exported %s to %s.", plural(len(lines), "log line", "log lines"), dst)})
			}
		})
	})
}

func (a *App) loadTop() {
	d := &a.detail
	id := d.ID.Get()
	if id == "" {
		return
	}
	d.TopSeq++
	seq := d.TopSeq
	gen := a.detailGen
	if a.engine == nil {
		d.TopState.Set(LoadError)
		d.TopErr.Set("Docker is not configured: no engine is available.")
		return
	}
	if ins := d.Inspect.Get(); ins.State != nil && !ins.State.Running {
		d.Top.Set(docker.ContainerTopResult{})
		d.TopState.Set(LoadError)
		d.TopErr.Set("Start the container to inspect its running processes.")
		return
	}
	d.TopState.Set(LoadLoading)
	d.TopErr.Set("")
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := engine.ContainerTop(ctx, id)
		a.post(func() {
			if a.closed || gen != a.detailGen || seq != a.detail.TopSeq {
				return
			}
			if err != nil {
				a.detail.TopState.Set(LoadError)
				a.detail.TopErr.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			a.detail.Top.Set(res)
			a.detail.TopState.Set(LoadLoaded)
			a.detail.TopErr.Set("")
		})
	})
}

func (a *App) topSection() {
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		sectionHeading("Running processes", "cpu")
		ui.Spacer()
		button.RefreshButton("Refresh processes", func() bool { return d.TopState.Get() == LoadLoading }, a.loadTop).Key("top-refresh").Style(s.Height(28), s.Padding(2, 8))
	})
	ui.Dynamic(func() {
		switch d.TopState.Get() {
		case LoadIdle, LoadLoading:
			ui.Text("Loading processes…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			ui.Text(d.TopErr.Get()).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
			return
		}
		res := d.Top.Get()
		if len(res.Processes) == 0 {
			ui.Text("No running processes reported.").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		type procRow struct {
			idx  int
			cols []string
		}
		rows := make([]procRow, len(res.Processes))
		for i, p := range res.Processes {
			rows[i] = procRow{idx: i, cols: p}
		}
		cols := make([]ui.TableColumn, len(res.Titles))
		for i, title := range res.Titles {
			col := ui.TableColumn{Title: title, Width: 90}
			if i == len(res.Titles)-1 {
				col = ui.TableColumn{Title: title, MinWidth: 160}
			}
			cols[i] = col
		}
		data.DataTable("Processes", rows, func(r procRow) int { return r.idx }, cols, func(r procRow, col int) {
			val := ""
			if col < len(r.cols) {
				val = r.cols[col]
			}
			ui.Text(val).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(val)
		}, data.DataTableOptions[int]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}

func (a *App) loadDiff() {
	d := &a.detail
	id := d.ID.Get()
	if id == "" {
		return
	}
	d.DiffSeq++
	seq := d.DiffSeq
	gen := a.detailGen
	if a.engine == nil {
		d.DiffState.Set(LoadError)
		d.DiffErr.Set("Docker is not configured: no engine is available.")
		return
	}
	d.DiffState.Set(LoadLoading)
	d.DiffErr.Set("")
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		changes, err := engine.ContainerDiff(ctx, id)
		a.post(func() {
			if a.closed || gen != a.detailGen || seq != a.detail.DiffSeq {
				return
			}
			if err != nil {
				a.detail.DiffState.Set(LoadError)
				a.detail.DiffErr.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			a.detail.Diff.Set(changes)
			a.detail.DiffState.Set(LoadLoaded)
			a.detail.DiffErr.Set("")
		})
	})
}

func diffKindBadge(kind container.ChangeType) (string, display.BadgeVariant) {
	switch kind {
	case container.ChangeAdd:
		return "Added", display.BadgeSuccess
	case container.ChangeDelete:
		return "Deleted", display.BadgeDanger
	default:
		return "Modified", display.BadgeWarning
	}
}

func (a *App) diffSection() {
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		sectionHeading("Filesystem changes", "file-diff")
		ui.Spacer()
		button.RefreshButton("Refresh changes", func() bool { return d.DiffState.Get() == LoadLoading }, a.loadDiff).Key("diff-refresh").Style(s.Height(28), s.Padding(2, 8))
	})
	ui.Dynamic(func() {
		switch d.DiffState.Get() {
		case LoadIdle, LoadLoading:
			ui.Text("Loading filesystem changes…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			ui.Text(d.DiffErr.Get()).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
			return
		}
		changes := d.Diff.Get()
		if len(changes) == 0 {
			ui.Text("No filesystem changes in this container's writable layer.").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		typography.Caption(plural(len(changes), "change", "changes")).Style(s.NoShrink(true))
		cols := []ui.TableColumn{
			{Title: "Change", Width: 96},
			{Title: "Path", MinWidth: 200},
		}
		data.DataTable("Filesystem changes", changes, func(c container.FilesystemChange) string { return c.Path }, cols, func(c container.FilesystemChange, col int) {
			if col == 0 {
				lbl, variant := diffKindBadge(c.Kind)
				display.Badge(lbl, display.BadgeOptions{Variant: variant})
				return
			}
			ui.Text(c.Path).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(c.Path)
		}, data.DataTableOptions[string]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}
