package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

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
	a.openContainerTab(id, name, tabOverview)
}

// openContainerTab opens a container's detail page directly on the given tab
// (e.g. tabLogs or tabShell for quick jump actions).
func (a *App) openContainerTab(id, name, tab string) {
	a.leavePage()
	a.detail = newDetailState()
	a.detailRevision.Set(a.detailRevision.Peek() + 1)
	a.detail.ID.Set(id)
	a.detail.Name.Set(name)
	if tab != "" {
		a.detail.Tab.Set(tab)
	}
	a.page.Set(pageDetail)
	a.sidebarSel.Set(string(pageDetail))
	a.notice.Set(notice{})
	a.refreshDetail()
	if tab == tabShell {
		a.startTerminal()
	}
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
	lang := a.lang.Peek()
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		button.IconLabel(tr(lang, "Back"), "arrow-left", a.backToContainers)
		detailHeading(d.Name, "box")
		ui.Dynamic(func() {
			if d.InspectState.Get() == LoadLoaded {
				ins := d.Inspect.Get()
				if ins.State != nil {
					a.stateText(ins.State.Status)
					if hStatus, _, _ := containerHealthInfo(ins.State); hStatus != "" {
						a.healthBadge(hStatus)
					}
				}
				if ins.Config != nil {
					if proj := strings.TrimSpace(ins.Config.Labels[labelComposeProject]); proj != "" {
						a.projectLink("detail-open-compose:"+proj, proj)
					}
				}
			}
		})
		refreshButton(lang, func() bool { return d.InspectState.Get() == LoadLoading }, a.refreshDetail)
	})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		typography.Caption(func() string { return tr(lang, "Container") + " " + shortID(d.ID.Get()) }).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.ID)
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
		translatedTabs("Container sections", []string{tabOverview, tabLogs, tabStats, tabShell, tabFiles, tabTop, tabDiff}, d.Tab, lang).Style(s.NoShrink(true))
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
	lang := a.lang.Peek()
	d := &a.detail
	ui.Dynamic(func() {
		if pending := a.pending.Get()[d.ID.Get()]; pending != "" {
			ui.Text(tr(a.lang.Peek(), pending)+"…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		st := d.Inspect.Get().State
		running := st != nil && st.Running && !st.Paused
		paused := st != nil && st.Paused
		ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			switch {
			case paused:
				a.actionButton(actionUnpause, "detail-unpause", func() { a.containerAction(d.ID.Get(), actionUnpause) })
				a.actionButton(actionStop, "detail-stop", func() { a.containerAction(d.ID.Get(), actionStop) })
			case running:
				a.actionButton(actionPause, "detail-pause", func() { a.containerAction(d.ID.Get(), actionPause) })
				a.actionButton(actionStop, "detail-stop", func() { a.containerAction(d.ID.Get(), actionStop) })
				a.actionButton(actionRestart, "detail-restart", func() { a.containerAction(d.ID.Get(), actionRestart) })
			default:
				a.actionButton(actionStart, "detail-start", func() { a.containerAction(d.ID.Get(), actionStart) })
			}
			secondaryAction(tr(lang, "Clone"), "copy", "detail-clone", func() {
				a.openCloneContainer(d.Inspect.Get())
			})
			secondaryAction(tr(lang, "Rename"), "pencil", "detail-rename", func() {
				a.openRenameForm(d.ID.Get(), d.Name.Get())
			})
			secondaryAction(tr(lang, "Commit"), "git-commit-horizontal", "detail-commit", func() {
				a.openCommitForm(d.ID.Get(), d.Name.Get()+":snapshot")
			})
			secondaryAction(tr(lang, "Limits"), "sliders-horizontal", "detail-limits", func() {
				a.openUpdateForm(d.Inspect.Get())
			})
			a.actionButton(actionRemove, "detail-remove", func() {
				a.askRemoveContainer(d.ID.Get(), d.Name.Get())
			})
		})
	})
}

// inspectSection shows the container overview organized into focused cards:
// summary & runtime, ports & networks, mounts, environment variables, and labels.
func (a *App) inspectSection() {
	lang := a.lang.Peek()
	d := &a.detail
	ui.Dynamic(func() {
		switch d.InspectState.Get() {
		case LoadIdle, LoadLoading:
			ui.Text(tr(lang, "Loading container details…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			return
		}
		ins := d.Inspect.Get()
		showRaw := d.ShowRawJSON.Get()

		// Header toolbar above the scrollable overview cards.
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
			a.sectionHeading("Inspect", "clipboard-list")
			ui.Spacer()
			rawLabel := tr(lang, "Raw JSON")
			if showRaw {
				rawLabel = tr(lang, "Summary")
			}
			button.CopyButton(tr(lang, "Copy docker run"), buildDockerRunCommand(ins), button.CopyButtonOptions{}).Key("detail-copy-run").Style(s.Height(26), s.Padding(2, 8), s.FontSize(11.5))
			button.CopyButton(tr(lang, "Copy exec"), buildDockerExecCommand(d.Name.Peek(), d.shell.shellCmd.Peek()), button.CopyButtonOptions{}).Key("detail-copy-exec").Style(s.Height(26), s.Padding(2, 8), s.FontSize(11.5))
			button.IconLabel(rawLabel, "code", func() {
				d.ShowRawJSON.Set(!d.ShowRawJSON.Get())
			}).Key("detail-raw-json").Style(s.Height(26), s.Padding(2, 8), s.FontSize(11.5))
			button.CopyButton(tr(lang, "Copy ID"), insID(ins, d.ID.Peek()), button.CopyButtonOptions{}).Key("detail-copy-id").Style(s.Height(26), s.Padding(2, 8), s.FontSize(11.5))
		})

		if showRaw {
			rawBytes, _ := json.MarshalIndent(ins, "", "  ")
			rawStr := string(rawBytes)
			layout.Panel(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.NoShrink(true)).Children(func() {
					button.CopyButton(tr(lang, "Copy JSON"), rawStr, button.CopyButtonOptions{}).Key("detail-copy-json").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
				})
				ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Selectable().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
						for _, ln := range strings.Split(rawStr, "\n") {
							ui.Text(ln).Style(s.Font("monospace"), s.FontSize(11.5))
						}
					})
				})
			}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, 12), s.Gap(6))
			return
		}

		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				// Card 1: Basic identity, status, endpoints & runtime config.
				layout.Panel(func() {
					inspectRow("ID", insID(ins, d.ID.Peek()), true)
					imgName := ins.Image
					if ins.Config != nil && ins.Config.Image != "" {
						imgName = ins.Config.Image
					}
					a.inspectLinkRow(tr(lang, "Image"), imgName, func() {
						a.openImageByRef(imgName, ins.Image)
					})
					inspectRow(tr(lang, "Created"), formatTimeRFC3339(ins.Created), false)
					inspectRow(tr(lang, "State"), localizedInspectState(lang, ins.State), false)
					if ins.State != nil {
						if !ins.State.Running && (ins.State.ExitCode != 0 || ins.State.OOMKilled) {
							exitInfo := fmt.Sprintf("%d", ins.State.ExitCode)
							if ins.State.OOMKilled {
								exitInfo += " (OOM killed)"
							}
							inspectRow(tr(lang, "Exit code"), exitInfo, false)
						}
						if ins.RestartCount > 0 {
							inspectRow(tr(lang, "Restarts"), fmt.Sprintf("%d", ins.RestartCount), false)
						}
						if hStatus, streak, lastOut := containerHealthInfo(ins.State); hStatus != "" {
							detail := tr(lang, hStatus)
							if streak > 0 {
								detail = fmt.Sprintf("%s (failing streak: %d)", detail, streak)
							}
							inspectRow(tr(lang, "Health"), detail, false)
							if lastOut != "" {
								inspectRow(tr(lang, "Health log"), lastOut, true)
							}
						}
					}
					inspectRow(tr(lang, "Uptime"), formatUptime(ins.State, time.Now()), false)

					// OrbStack-style Domain and IP rows prominently in Overview.
					var labels map[string]string
					if ins.Config != nil {
						labels = ins.Config.Labels
					}
					daemonOS := a.systemInfo.Peek().OperatingSystem
					if doms := orbStackDomains(a.Host(), daemonOS, d.Name.Peek(), labels); len(doms) > 0 {
						for i, dom := range doms {
							domain := dom
							target := orbStackDomainURL(domain)
							lbl := tr(lang, "Domain")
							if i > 0 {
								lbl = ""
							}
							ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
								if lbl != "" {
									typography.Caption(lbl).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
								} else {
									ui.Box().Style(s.Width(96), s.NoShrink(true))
								}
								inlineLink("orb-domain:"+domain, domain, "Open "+target, func() {
									if err := a.openExternal(target); err != nil {
										a.notice.Set(notice{text: a.trf("Could not open %s: %s", target, err.Error()), err: true})
									}
								})
								button.CopyButton(tr(lang, "Copy"), domain, button.CopyButtonOptions{}).Key("orb-domain-copy:"+domain).Style(s.Height(20), s.Padding(0, 6), s.FontSize(11))
							})
						}
					}
					if ip := primaryContainerIP(ins.NetworkSettings); ip != "" {
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							typography.Caption("IP").Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
							ui.Text(ip).Selectable().Style(s.Font("monospace"), s.FontSize(12), s.SingleLine(true)).Tooltip(ip)
							button.CopyButton(tr(lang, "Copy"), ip, button.CopyButtonOptions{}).Key("detail-copy-ip").Style(s.Height(20), s.Padding(0, 6), s.FontSize(11))
						})
					}

					hasRuntime := (ins.Config != nil && (len(ins.Config.Entrypoint) > 0 || len(ins.Config.Cmd) > 0 || ins.Config.WorkingDir != "")) ||
						(ins.HostConfig != nil && ins.HostConfig.RestartPolicy.Name != "")
					if hasRuntime {
						ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(3, 0), s.Background(s.Palette.Border.Alpha(0.6)))
						if ins.Config != nil && len(ins.Config.Entrypoint) > 0 {
							inspectRow(tr(lang, "Entrypoint"), strings.Join(ins.Config.Entrypoint, " "), true)
						}
						if ins.Config != nil && len(ins.Config.Cmd) > 0 {
							inspectRow(tr(lang, "Command"), strings.Join(ins.Config.Cmd, " "), true)
						}
						if ins.Config != nil && ins.Config.WorkingDir != "" {
							inspectRow(tr(lang, "Working dir"), ins.Config.WorkingDir, true)
						}
						if ins.HostConfig != nil && ins.HostConfig.RestartPolicy.Name != "" {
							rp := string(ins.HostConfig.RestartPolicy.Name)
							if ins.HostConfig.RestartPolicy.MaximumRetryCount > 0 {
								rp = fmt.Sprintf("%s:%d", rp, ins.HostConfig.RestartPolicy.MaximumRetryCount)
							}
							inspectRow(tr(lang, "Restart policy"), rp, false)
						}
					}
				}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(6))

				// Card 2: Ports & Networks.
				forwards := containerPortForwards(ins.NetworkSettings)
				portsSummary := formatInspectPorts(ins.NetworkSettings)
				hasNetworks := ins.NetworkSettings != nil && len(ins.NetworkSettings.Networks) > 0
				if portsSummary != "—" || len(forwards) > 0 || hasNetworks {
					layout.Panel(func() {
						if portsSummary != "—" || len(forwards) > 0 {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								a.sectionHeading("Port Forwards", "arrow-up-right")
								if len(forwards) > 0 {
									display.Badge(fmt.Sprintf("%d", len(forwards)), display.BadgeOptions{Variant: display.BadgeNeutral})
								}
							})
							inspectRow(tr(lang, "Ports"), portsSummary, true)
							if len(forwards) > 0 {
								ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(6, 10), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6))).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(2, 0, 4, 0), s.BorderColor(s.Palette.Border.Alpha(0.6)), s.BorderWidth(0, 0, 1, 0)).Children(func() {
										typography.Caption(tr(lang, "Host Port")).Style(s.Width(168), s.NoShrink(true), s.FontWeight(600))
										typography.Caption(tr(lang, "Container Port")).Style(s.Width(120), s.NoShrink(true), s.FontWeight(600))
										typography.Caption(tr(lang, "Protocol")).Style(s.Grow(1), s.Basis(0), s.FontWeight(600))
									})
									for _, pf := range forwards {
										row := pf
										hostDisplay := row.HostPort
										if row.HostIP != "" {
											hostDisplay = row.HostIP + ":" + row.HostPort
										}
										ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(3, 0), s.Align(s.Center)).Children(func() {
											if row.URL != "" {
												target := row.URL
												ui.ButtonBase().OnClick(func() {
													if err := a.openExternal(target); err != nil {
														a.notice.Set(notice{text: a.trf("Could not open %s: %s", target, err.Error()), err: true})
													}
												}).Key("open-port:"+target).Label("Open "+target).
													Style(s.Width(168), s.NoShrink(true), s.Height(22), s.Padding(0), s.Justify(s.Start), s.Align(s.Center), s.Background(s.Transparent), s.Cursor(s.CursorPointer)).
													Tooltip("Open " + target).
													Children(func() {
														ui.Text(hostDisplay).Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.SingleLine(true))
													})
											} else {
												ui.Text(hostDisplay).Selectable().Style(s.Width(168), s.NoShrink(true), s.Font("monospace"), s.FontSize(12))
											}
											ui.Text(row.ContainerPort).Selectable().Style(s.Width(120), s.NoShrink(true), s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
											ui.Text(row.Protocol).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0))
										})
									}
								})
							}
						}

						if hasNetworks {
							if portsSummary != "—" || len(forwards) > 0 {
								ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(4, 0), s.Background(s.Palette.Border.Alpha(0.6)))
							}
							names := make([]string, 0, len(ins.NetworkSettings.Networks))
							for k := range ins.NetworkSettings.Networks {
								names = append(names, k)
							}
							sort.Strings(names)
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								a.sectionHeading("Networks", "network")
								display.Badge(fmt.Sprintf("%d", len(names)), display.BadgeOptions{Variant: display.BadgeNeutral})
							})
							for _, name := range names {
								netName := name
								ep := ins.NetworkSettings.Networks[netName]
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
								netID := ep.NetworkID
								ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(2, 0)).Children(func() {
									ui.ButtonBase().OnClick(func() {
										a.openNetworkByName(netID, netName)
									}).Key("detail-net:"+netName).Label(netName).
										Style(s.Width(120), s.NoShrink(true), s.Height(22), s.Padding(0), s.Justify(s.Start), s.Align(s.Center), s.Background(s.Transparent), s.Cursor(s.CursorPointer)).
										Tooltip("Inspect network " + netName).
										Children(func() {
											ui.Text(netName).Style(s.FontSize(12.5), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.Ellipsis("…"))
										})
									ui.Text(val).Selectable().Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(val)
								})
							}
						}
					}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))
				}

				// Card 3: Mounts.
				mounts := formatMounts(ins.Mounts)
				layout.Panel(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						a.sectionHeading("Mounts", "hard-drive")
						if len(mounts) > 0 {
							display.Badge(fmt.Sprintf("%d", len(mounts)), display.BadgeOptions{Variant: display.BadgeNeutral})
						}
					})
					if len(mounts) == 0 {
						typography.Caption(tr(lang, "None"))
					}
					for i, m := range mounts {
						mp := ins.Mounts[i]
						mode := tr(lang, "Read-write")
						if !mp.RW {
							mode = tr(lang, "Read-only")
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(3, 0)).Children(func() {
							if mp.Name != "" {
								volName := mp.Name
								inlineLink("mount-vol:"+volName+":"+mp.Destination, m, "Inspect volume "+volName, func() {
									a.openVolumeByName(volName)
								})
							} else {
								ui.Text(m).Selectable().Style(s.Font("monospace"), s.FontSize(12), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(m)
							}
							ui.Spacer()
							display.Badge(mode, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.NoShrink(true))
						})
					}
				}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(6))

				// Card 4: Environment variables (wide key column + selectable values).
				envCount := 0
				if ins.Config != nil {
					envCount = len(ins.Config.Env)
				}
				layout.Panel(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						a.sectionHeading("Environment variables", "key")
						display.Badge(trPlural(lang, envCount, "variable", "variables", "个变量"), display.BadgeOptions{Variant: display.BadgeNeutral})
					})
					if envCount == 0 {
						typography.Caption(tr(lang, "None"))
					} else {
						envVars := append([]string(nil), ins.Config.Env...)
						sort.Strings(envVars)
						ui.Column().Style(s.Width(s.Fill), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6))).Children(func() {
							for i, kv := range envVars {
								k, v, ok := strings.Cut(kv, "=")
								if !ok {
									k, v = kv, ""
								}
								inspectKVRow(k, v, i > 0)
							}
						})
					}
				}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))

				// Card 5: Labels (wide key column + selectable values).
				if ins.Config != nil && len(ins.Config.Labels) > 0 {
					keys := make([]string, 0, len(ins.Config.Labels))
					for k := range ins.Config.Labels {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					layout.Panel(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							a.sectionHeading("Labels", "tag")
							display.Badge(fmt.Sprintf("%d", len(keys)), display.BadgeOptions{Variant: display.BadgeNeutral})
						})
						ui.Column().Style(s.Width(s.Fill), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6))).Children(func() {
							for i, k := range keys {
								inspectKVRow(k, ins.Config.Labels[k], i > 0)
							}
						})
					}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))
				}
			})
		})
	})
}

// inspectKVRow renders a key/value entry with a generous monospace key column
// (so env var names and label keys don't truncate prematurely) and selectable
// value text.
func inspectKVRow(key, value string, topBorder bool) {
	rowStyle := s.Of(s.Width(s.Fill), s.Gap(12), s.Padding(5, 10), s.Align(s.Start))
	if topBorder {
		rowStyle = s.Of(rowStyle, s.BorderColor(s.Palette.Border.Alpha(0.45)), s.BorderWidth(1, 0, 0, 0))
	}
	ui.Row().Style(rowStyle).Children(func() {
		ui.Text(key).Selectable().Style(
			s.Width(s.Percent(40)), s.MaxWidth(260), s.NoShrink(true), s.Font("monospace"), s.FontSize(11.5),
			s.FontWeight(550), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"),
		).Tooltip(key)
		if value == "" {
			ui.Text("—").Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0))
		} else {
			ui.Text(value).Selectable().Style(
				s.Font("monospace"), s.FontSize(11.5), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…"),
			).Tooltip(value)
		}
	})
}

// inlineLink draws a flush-left clickable accent text link without extra button
// padding so overview values align cleanly with plain text rows.
func inlineLink(key, text, tip string, onClick func()) {
	ui.ButtonBase().OnClick(onClick).Key(key).Label(text).
		Style(s.Height(22), s.Padding(0), s.Justify(s.Start), s.Align(s.Center), s.Background(s.Transparent), s.Cursor(s.CursorPointer)).
		Tooltip(tip).
		Children(func() {
			ui.Text(text).Style(s.FontSize(12.5), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.Ellipsis("…"))
		})
}

// inspectRow is one label/value line of the inspect summary. Long values
// such as the ID keep their full text in a tooltip and can be selected.
func inspectRow(label, value string, mono bool) {
	if value == "" {
		value = "—"
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
		if label != "" {
			typography.Caption(label).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
		} else {
			ui.Box().Style(s.Width(96), s.NoShrink(true))
		}
		el := ui.Text(value).Selectable().Style(s.FontSize(12.5), s.Grow(1), s.Basis(0))
		if mono {
			el.Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"))
		}
		el.Tooltip(value)
	})
}

func (a *App) inspectLinkRow(label, value string, onClick func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		typography.Caption(label).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
		inlineLink("inspect-link:"+label+":"+value, value, value, onClick)
	})
}

func (a *App) healthBadge(status string) {
	variant := display.BadgeNeutral
	switch strings.ToLower(status) {
	case "healthy":
		variant = display.BadgeSuccess
	case "unhealthy":
		variant = display.BadgeDanger
	case "starting":
		variant = display.BadgeWarning
	}
	display.Badge(tr(a.lang.Peek(), strings.ToLower(status)), display.BadgeOptions{Variant: variant}).Style(s.AlignSelf(s.Center), s.Padding(1, 6))
}

func (a *App) openImageByRef(ref, imgID string) {
	repo, tag := splitRepoTag(ref)
	for _, im := range a.images.Peek() {
		if (imgID != "" && im.ID == imgID) || (ref != "" && len(im.RepoTags) > 0 && im.RepoTags[0] == ref) {
			a.openImage(imageRow{img: im, repo: repo, tag: tag, ref: ref})
			return
		}
	}
	a.openImage(imageRow{img: image.Summary{ID: imgID}, repo: repo, tag: tag, ref: ref})
}

func (a *App) openVolumeByName(name string) {
	for _, v := range a.volumes.Peek() {
		if v.Name == name {
			a.openVolume(v)
			return
		}
	}
	a.openVolume(volume.Volume{Name: name, Driver: "local"})
}

func (a *App) openNetworkByName(id, name string) {
	targetID := id
	if targetID == "" {
		for _, n := range a.networks.Peek() {
			if n.Name == name {
				targetID = n.ID
				break
			}
		}
	}
	if targetID == "" {
		targetID = name
	}
	a.openNetwork(targetID, name)
}

func insID(ins container.InspectResponse, fallback string) string {
	if ins.ID != "" {
		return ins.ID
	}
	return fallback
}

func localizedInspectState(lang string, st *container.State) string {
	if st == nil || st.Status == "" {
		return tr(lang, "unknown")
	}
	return tr(lang, string(st.Status))
}

// logsSection draws the log viewer: search, level filter, timestamps, tail
// size, follow control, clear, reload and the streaming lines.
func (a *App) logsSection() {
	lang := a.lang.Peek()
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		a.sectionHeading("Container output", "scroll-text")
		ui.Spacer()

		button.CopyButton(tr(lang, "Copy"), a.visibleLogText, button.CopyButtonOptions{}).Key("logs-copy").Tooltip(tr(lang, "Copy matching lines")).Style(s.Height(26), s.Padding(2, 8))
		button.IconLabel(tr(lang, "Export"), "download", a.exportLogs).Key("logs-export").Tooltip(tr(lang, "Export matching lines")).Style(s.Height(26), s.Padding(2, 8))
		button.Ghost(tr(lang, "Clear"), a.clearLogs).Key("logs-clear").Style(s.Height(26), s.Padding(2, 8))
		choice.Dropdown("Log lines", logTailOptions, d.LogsTail).Key("logs-tail").Style(s.Width(76), s.MinWidth(76), s.Height(28), s.Padding(2, 6)).OnChange(a.loadLogs)
		ui.Show(compactWindow(), func() {
			ui.Show(d.LogsFollow, func() {
				button.IconButton(tr(lang, "Stop following"), "pause", a.stopFollowing).Key("logs-stop").Tooltip(tr(lang, "Stop following")).Style(s.Size(28))
			}, func() {
				button.IconButton(tr(lang, "Follow"), "play", a.startFollowing).Key("logs-follow").Tooltip(tr(lang, "Follow")).Style(s.Size(28))
			})
			button.IconButton(tr(lang, "Reload logs"), "refresh-cw", a.loadLogs).Key("logs-reload").Tooltip(tr(lang, "Reload logs")).Disabled(func() bool { return d.LogsState.Get() == LoadLoading }).Style(s.Size(28))
		}, func() {
			ui.Show(d.LogsFollow, func() {
				button.Soft(tr(lang, "Stop following"), a.stopFollowing).Key("logs-stop").Style(s.Height(28), s.Padding(2, 8))
			}, func() {
				button.Outline(tr(lang, "Follow"), a.startFollowing).Key("logs-follow").Style(s.Height(28), s.Padding(2, 8))
			})
			button.RefreshButton(tr(lang, "Reload logs"), func() bool { return d.LogsState.Get() == LoadLoading }, a.loadLogs).Key("logs-reload").Style(s.Height(28), s.Padding(2, 8))
		})
	})

	// Filters stay mounted while the follow and reload controls change.
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		filterField(d.LogsFilter, tr(lang, "Filter logs")).Key("logs-filter").Style(s.Grow(1), s.Basis(0), s.MaxWidth(260))
		translatedDropdown("Log stream", logStreamOptions, d.LogsStream, lang, a.loadLogs).Key("logs-stream").Style(s.Width(80), s.MinWidth(74), s.Height(28), s.Padding(2, 6))
		translatedDropdown("Log level", logLevelOptions, d.LogsLevel, lang, nil).Key("logs-level").Style(s.Width(80), s.MinWidth(74), s.Height(28), s.Padding(2, 6))
		choice.Toggle(tr(lang, "Timestamps"), d.LogsTimestamps).Key("logs-timestamps").OnChange(a.loadLogs)
		choice.Toggle(tr(lang, "Wrap"), d.LogsWrap).Key("logs-wrap")

	})

	ui.Dynamic(func() {
		switch d.LogsState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Waiting for the container details before loading logs…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			layout.Panel(func() {
				ui.Text(tr(lang, d.LogsErr.Get())).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.MaxWidth(640), s.LineHeight(1.35))
				button.Solid(tr(lang, "Retry logs"), a.loadLogs)
			}).Style(s.Width(s.Fill), s.Padding(12, 14))
			return
		case LoadLoading:
			ui.Text(tr(lang, "Loading logs…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		logs := d.Logs.Get()
		if len(logs) == 0 {
			text := tr(lang, "No log output yet.")
			if !d.LogsStreaming.Get() {
				text = tr(lang, "No logs to show.")
			}
			ui.Text(text).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		lines := a.visibleLogLines()
		if len(lines) == 0 {
			msg := fmt.Sprintf("0 of %d lines match the filter.", len(logs))
			if lang == langZH {
				msg = fmt.Sprintf("0 / %d 行匹配筛选条件。", len(logs))
			}
			typography.Caption(msg).Style(s.NoShrink(true))
			button.Outline(tr(lang, "Clear filter"), func() { d.LogsFilter.Set(""); d.LogsLevel.Set(logLevelAll) })
			return
		}
		q, lvl := strings.TrimSpace(d.LogsFilter.Get()), d.LogsLevel.Get()
		if q != "" || (lvl != "" && lvl != logLevelAll) {
			msg := fmt.Sprintf("%d of %d lines", len(lines), len(logs))
			if lang == langZH {
				msg = fmt.Sprintf("%d / %d 行", len(lines), len(logs))
			}
			typography.Caption(msg).Style(s.NoShrink(true))
		}

		wrap := d.LogsWrap.Get()
		followEnd := d.LogsFollow.Get() && d.LogsState.Get() == LoadLoaded && q == "" && (lvl == "" || lvl == logLevelAll)
		// Docker supplies raw lines without levels. LogList would add INFO to
		// each line and force follow mode even after Stop following.
		layout.Panel(func() {
			list := ui.List(lines, func(l logLine) int { return l.num }, func(l logLine, r ui.ListRow) {
				var lineStyle s.Attr
				if wrap {
					lineStyle = s.Of(s.Font("monospace"), s.FontSize(11.5), s.LineHeight(1.3))
				} else {
					lineStyle = s.Of(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"))
				}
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
			list.Style(s.Grow(1), s.Basis(0)).Label("Container logs").Selectable()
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

func (a *App) visibleLogLines() []logLine {
	d := &a.detail
	logs := d.Logs.Get()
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

	return lines
}

func (a *App) visibleLogText() string {
	return logText(a.visibleLogLines())
}

func logText(lines []logLine) string {
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line.text)
	}
	return b.String()
}

// Export the same snapshot and filter as Copy, before opening the save dialog.
func (a *App) exportLogs() {
	lines := a.visibleLogLines()
	if len(lines) == 0 {
		a.notice.Set(notice{text: a.tr("No logs to export."), err: true})
		return
	}
	title := a.tr("Export container logs")
	text := logText(lines)
	name := a.detail.Name.Get()
	if name == "" {
		name = shortID(a.detail.ID.Get())
	}
	a.runDaemonTask(func(task daemonTask) {
		dst, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       title,
			DefaultPath: name + ".log",
		})
		if err != nil {
			task.post(func() {
				a.notice.Set(notice{text: a.trf("Could not open save dialog: %s", err), err: true})
			})
			return
		}
		if strings.TrimSpace(dst) == "" {
			return
		}
		_, writeErr := saveExport(task.ctx, dst, strings.NewReader(text+"\n"))
		task.post(func() {
			if writeErr != nil {
				a.notice.Set(notice{text: a.trf("Could not save logs: %s", writeErr), err: true})
			} else {
				a.notice.Set(notice{text: a.trf("Exported %s to %s.", trPlural(a.lang.Peek(), len(lines), "log line", "log lines", "行日志"), dst)})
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
	lang := a.lang.Peek()
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		a.sectionHeading("Running processes", "cpu")
		ui.Spacer()
		button.RefreshButton(tr(lang, "Refresh processes"), func() bool { return d.TopState.Get() == LoadLoading }, a.loadTop).Key("top-refresh").Style(s.Height(28), s.Padding(2, 8))
	})
	ui.Dynamic(func() {
		switch d.TopState.Get() {
		case LoadIdle, LoadLoading:
			ui.Text(tr(lang, "Loading processes…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			ui.Text(tr(lang, d.TopErr.Get())).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
			return
		}
		res := d.Top.Get()
		if len(res.Processes) == 0 {
			ui.Text(tr(lang, "No running processes reported.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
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
		appTable("Processes", nil, rows, func(r procRow) int { return r.idx }, cols, func(r procRow, col int) {
			val := ""
			if col < len(r.cols) {
				val = r.cols[col]
			}
			ui.Text(val).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(val)
		}, nil, a.activeTopRow, nil).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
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
	lang := a.lang.Peek()
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		a.sectionHeading("Filesystem changes", "file-diff")
		ui.Spacer()
		button.RefreshButton(tr(lang, "Refresh changes"), func() bool { return d.DiffState.Get() == LoadLoading }, a.loadDiff).Key("diff-refresh").Style(s.Height(28), s.Padding(2, 8))
	})
	ui.Dynamic(func() {
		switch d.DiffState.Get() {
		case LoadIdle, LoadLoading:
			ui.Text(tr(lang, "Loading filesystem changes…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			ui.Text(tr(lang, d.DiffErr.Get())).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
			return
		}
		changes := d.Diff.Get()
		if len(changes) == 0 {
			ui.Text(tr(lang, "No filesystem changes in this container's writable layer.")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		typography.Caption(trPlural(lang, len(changes), "change", "changes", "项变更")).Style(s.NoShrink(true))
		cols := []ui.TableColumn{
			{Title: tr(lang, "Change"), Width: 96},
			{Title: tr(lang, "Path"), MinWidth: 200},
		}
		appTable("Filesystem changes", nil, changes, func(c container.FilesystemChange) string { return c.Path }, cols, func(c container.FilesystemChange, col int) {
			if col == 0 {
				lbl, variant := diffKindBadge(c.Kind)
				display.Badge(tr(lang, lbl), display.BadgeOptions{Variant: variant})
				return
			}
			ui.Text(c.Path).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(c.Path)
		}, nil, a.activeDiffRow, nil).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}
