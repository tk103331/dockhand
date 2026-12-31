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
	a.stopDetailActivity()
	a.detail = newDetailState()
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
		typography.Heading(d.Name, 3).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.Name)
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
						display.Badge("Compose: "+proj, display.BadgeOptions{Variant: display.BadgeNeutral})
					}
				}
			}
		})
		ui.Spacer()
		button.RefreshButton(tr(lang, "Refresh"), func() bool { return d.InspectState.Get() == LoadLoading }, a.refreshDetail)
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
			ui.Text(pending+"…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}
		st := d.Inspect.Get().State
		running := st != nil && st.Running && !st.Paused
		paused := st != nil && st.Paused
		ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			switch {
			case paused:
				a.actionButton(false, actionUnpause, "detail-unpause", func() { a.containerAction(d.ID.Get(), actionUnpause) })
				a.actionButton(false, actionStop, "detail-stop", func() { a.containerAction(d.ID.Get(), actionStop) })
			case running:
				a.actionButton(false, actionPause, "detail-pause", func() { a.containerAction(d.ID.Get(), actionPause) })
				a.actionButton(false, actionStop, "detail-stop", func() { a.containerAction(d.ID.Get(), actionStop) })
				a.actionButton(false, actionRestart, "detail-restart", func() { a.containerAction(d.ID.Get(), actionRestart) })
			default:
				a.actionButton(false, actionStart, "detail-start", func() { a.containerAction(d.ID.Get(), actionStart) })
			}
			button.IconLabel(tr(lang, "Clone"), "copy", func() {
				a.openCloneContainer(d.Inspect.Get())
			}).Key("detail-clone").Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent))
			button.IconLabel(tr(lang, "Rename"), "pencil", func() {
				a.openRenameForm(d.ID.Get(), d.Name.Get())
			}).Key("detail-rename").Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent))
			button.IconLabel(tr(lang, "Commit"), "git-commit-horizontal", func() {
				a.openCommitForm(d.ID.Get(), d.Name.Get()+":snapshot")
			}).Key("detail-commit").Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent))
			button.IconLabel(tr(lang, "Limits"), "sliders-horizontal", func() {
				a.openUpdateForm(d.Inspect.Get())
			}).Key("detail-limits").Style(s.Height(25), s.Gap(3), s.Padding(1, 4), s.FontSize(11.5), s.BorderWidth(0), s.Background(s.Transparent))
			a.actionButton(false, actionRemove, "detail-remove", func() {
				a.askRemoveContainer(d.ID.Get(), d.Name.Get())
			})
		})
	})
}

// inspectSection shows the inspect summary: ID, image, created, state,
// ports, environment count and mounts.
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
		layout.Panel(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				a.sectionHeading("Inspect", "clipboard-list")
				ui.Spacer()
				rawLabel := tr(lang, "Raw JSON")
				if showRaw {
					rawLabel = tr(lang, "Summary")
				}
				button.CopyButton(tr(lang, "Copy docker run"), buildDockerRunCommand(ins), button.CopyButtonOptions{}).Key("detail-copy-run").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
				button.CopyButton(tr(lang, "Copy exec"), buildDockerExecCommand(d.Name.Peek(), d.shell.shellCmd.Peek()), button.CopyButtonOptions{}).Key("detail-copy-exec").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
				button.IconLabel(rawLabel, "code", func() {
					d.ShowRawJSON.Set(!d.ShowRawJSON.Get())
				}).Key("detail-raw-json").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
				button.CopyButton(tr(lang, "Copy ID"), insID(ins, d.ID.Peek()), button.CopyButtonOptions{}).Key("detail-copy-id").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
			})
			if showRaw {
				rawBytes, _ := json.MarshalIndent(ins, "", "  ")
				rawStr := string(rawBytes)
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.NoShrink(true)).Children(func() {
					button.CopyButton(tr(lang, "Copy JSON"), rawStr, button.CopyButtonOptions{}).Key("detail-copy-json").Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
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
					a.inspectLinkRow(tr(lang, "Image"), imgName, func() {
						a.openImageByRef(imgName, ins.Image)
					})
					inspectRow(tr(lang, "Created"), formatTimeRFC3339(ins.Created), false)
					inspectRow(tr(lang, "State"), inspectStateLabel(ins.State), false)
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
									typography.Caption(lbl).Style(s.Width(92), s.NoShrink(true), s.SingleLine(true))
								} else {
									ui.Box().Style(s.Width(92), s.NoShrink(true))
								}
								button.Ghost(domain, func() {
									if err := a.openExternal(target); err != nil {
										a.notice.Set(notice{text: "Could not open " + target + ": " + err.Error(), err: true})
									}
								}).Key("orb-domain:"+domain).
									Style(s.Height(22), s.Padding(1, 2), s.FontSize(12.5), s.FontWeight(550), s.TextColor(s.Palette.Accent)).
									Tooltip("Open " + target)
								button.CopyButton(tr(lang, "Copy"), domain, button.CopyButtonOptions{}).Key("orb-domain-copy:"+domain).Style(s.Height(20), s.Padding(0, 6), s.FontSize(11))
							})
						}
					}
					if ip := primaryContainerIP(ins.NetworkSettings); ip != "" {
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							typography.Caption("IP").Style(s.Width(92), s.NoShrink(true), s.SingleLine(true))
							ui.Text(ip).Style(s.Font("monospace"), s.FontSize(12), s.SingleLine(true)).Tooltip(ip)
							button.CopyButton(tr(lang, "Copy"), ip, button.CopyButtonOptions{}).Key("detail-copy-ip").Style(s.Height(20), s.Padding(0, 6), s.FontSize(11))
						})
					}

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
						inspectRow(tr(lang, "Restart"), rp, false)
					}
					inspectRow(tr(lang, "Ports"), formatInspectPorts(ins.NetworkSettings), false)
					if forwards := containerPortForwards(ins.NetworkSettings); len(forwards) > 0 {
						ui.Box().Style(s.Height(4))
						a.sectionHeading("Port Forwards", "arrow-up-right")
						ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(6, 8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(2, 4)).Children(func() {
								typography.Caption(tr(lang, "Host Port")).Style(s.Width(140), s.NoShrink(true), s.FontWeight(600))
								typography.Caption(tr(lang, "Container Port")).Style(s.Width(120), s.NoShrink(true), s.FontWeight(600))
								typography.Caption(tr(lang, "Protocol")).Style(s.Grow(1), s.Basis(0), s.FontWeight(600))
							})
							for _, pf := range forwards {
								row := pf
								hostDisplay := row.HostPort
								if row.HostIP != "" {
									hostDisplay = row.HostIP + ":" + row.HostPort
								}
								ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(2, 4), s.Align(s.Center)).Children(func() {
									if row.URL != "" {
										target := row.URL
										button.Ghost(hostDisplay, func() {
											if err := a.openExternal(target); err != nil {
												a.notice.Set(notice{text: "Could not open " + target + ": " + err.Error(), err: true})
											}
										}).Key("open-port:"+target).Label("Open "+target).
											Style(s.Width(140), s.NoShrink(true), s.Height(22), s.Padding(0, 2), s.TextAlign(s.Start), s.FontSize(12), s.FontWeight(550), s.TextColor(s.Palette.Accent)).
											Tooltip("Open " + target)
									} else {
										ui.Text(hostDisplay).Style(s.Width(140), s.NoShrink(true), s.FontSize(12))
									}
									ui.Text(row.ContainerPort).Style(s.Width(120), s.NoShrink(true), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
									ui.Text(row.Protocol).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(0))
								})
							}
						})
					}
					envCount := 0
					if ins.Config != nil {
						envCount = len(ins.Config.Env)
					}
					inspectRow(tr(lang, "Environment"), trPlural(lang, envCount, "variable", "variables", "个变量"), false)
					mounts := formatMounts(ins.Mounts)
					if len(mounts) == 0 {
						inspectRow(tr(lang, "Mounts"), tr(lang, "None"), false)
					}
					for i, m := range mounts {
						label := tr(lang, "Mounts")
						if i > 0 {
							label = ""
						}
						mp := ins.Mounts[i]
						if mp.Name != "" {
							volName := mp.Name
							ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
								if label != "" {
									typography.Caption(label).Style(s.Width(92), s.NoShrink(true), s.SingleLine(true))
								} else {
									ui.Box().Style(s.Width(92), s.NoShrink(true))
								}
								button.Ghost(m, func() {
									a.openVolumeByName(volName)
								}).Key("mount-vol:"+volName+":"+mp.Destination).
									Style(s.Height(22), s.Padding(0, 2), s.FontSize(12.5), s.TextColor(s.Palette.Accent), s.TextAlign(s.Start)).
									Tooltip("Inspect volume " + volName)
							})
						} else {
							inspectRow(label, m, false)
						}
					}

					// Detailed environment variables list.
					if ins.Config != nil && len(ins.Config.Env) > 0 {
						ui.Box().Style(s.Height(6))
						a.sectionHeading("Environment variables", "key")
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

					// Attached networks (clickable to open network detail).
					if ins.NetworkSettings != nil && len(ins.NetworkSettings.Networks) > 0 {
						ui.Box().Style(s.Height(6))
						a.sectionHeading("Networks", "network")
						names := make([]string, 0, len(ins.NetworkSettings.Networks))
						for k := range ins.NetworkSettings.Networks {
							names = append(names, k)
						}
						sort.Strings(names)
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
							ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
								button.Ghost(netName, func() {
									a.openNetworkByName(netID, netName)
								}).Key("detail-net:"+netName).
									Style(s.Width(92), s.NoShrink(true), s.Height(22), s.Padding(0, 2), s.FontSize(12), s.TextAlign(s.Start), s.TextColor(s.Palette.Accent)).
									Tooltip("Inspect network " + netName)
								ui.Text(val).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(val)
							})
						}
					}

					// Container labels.
					if ins.Config != nil && len(ins.Config.Labels) > 0 {
						ui.Box().Style(s.Height(6))
						a.sectionHeading("Labels", "tag")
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

func (a *App) inspectLinkRow(label, value string, onClick func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		typography.Caption(label).Style(s.Width(92), s.NoShrink(true), s.SingleLine(true))
		button.Ghost(value, onClick).Key("inspect-link:"+label+":"+value).
			Style(s.Height(22), s.Padding(0, 2), s.FontSize(12.5), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.TextAlign(s.Start)).
			Tooltip(value)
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
	if a.page.Get() == pageDetail {
		a.stopDetailActivity()
	}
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
	if a.page.Get() == pageDetail {
		a.stopDetailActivity()
	}
	for _, v := range a.volumes.Peek() {
		if v.Name == name {
			a.openVolume(v)
			return
		}
	}
	a.openVolume(volume.Volume{Name: name, Driver: "local"})
}

func (a *App) openNetworkByName(id, name string) {
	if a.page.Get() == pageDetail {
		a.stopDetailActivity()
	}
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
	lang := a.lang.Peek()
	d := &a.detail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		a.sectionHeading("Container output", "scroll-text")
		ui.Spacer()
		choice.Dropdown("Log lines", logTailOptions, d.LogsTail).Key("logs-tail").Style(s.Width(76), s.MinWidth(76), s.Height(28), s.Padding(2, 6)).OnChange(a.loadLogs)
		ui.Show(compactWindow(), func() {
			ui.Show(d.LogsFollow, func() {
				button.IconButton(tr(lang, "Stop following"), "pause", a.stopFollowing).Key("logs-stop").Style(s.Size(28))
			}, func() {
				button.IconButton(tr(lang, "Follow"), "play", a.startFollowing).Key("logs-follow").Style(s.Size(28))
			})
			button.IconButton(tr(lang, "Reload logs"), "refresh-cw", a.loadLogs).Key("logs-reload").Style(s.Size(28))
		}, func() {
			ui.Show(d.LogsFollow, func() {
				button.Soft(tr(lang, "Stop following"), a.stopFollowing).Key("logs-stop").Style(s.Height(28), s.Padding(2, 8))
			}, func() {
				button.Outline(tr(lang, "Follow"), a.startFollowing).Key("logs-follow").Style(s.Height(28), s.Padding(2, 8))
			})
			button.RefreshButton(tr(lang, "Reload logs"), func() bool { return d.LogsState.Get() == LoadLoading }, a.loadLogs).Key("logs-reload").Style(s.Height(28), s.Padding(2, 8))
		})
	})

	// Second bar: search, stream filter, level filter, timestamps, wrap, copy, export and clear.
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		input.SearchInput(d.LogsFilter, input.SearchInputOptions{Placeholder: tr(lang, "Filter logs")}).Key("logs-filter").Style(s.Grow(1), s.Basis(0), s.MaxWidth(260))
		translatedDropdown("Log stream", logStreamOptions, d.LogsStream, lang, a.loadLogs).Key("logs-stream").Style(s.Width(80), s.MinWidth(74), s.Height(28), s.Padding(2, 6))
		translatedDropdown("Log level", logLevelOptions, d.LogsLevel, lang, nil).Key("logs-level").Style(s.Width(80), s.MinWidth(74), s.Height(28), s.Padding(2, 6))
		choice.Toggle(tr(lang, "Timestamps"), d.LogsTimestamps).Key("logs-timestamps").OnChange(a.loadLogs)
		choice.Toggle(tr(lang, "Wrap"), d.LogsWrap).Key("logs-wrap")
		ui.Spacer()
		button.CopyButton(tr(lang, "Copy"), func() string { return strings.Join(d.Logs.Peek(), "\n") }, button.CopyButtonOptions{}).Key("logs-copy").Style(s.Height(26), s.Padding(2, 8))
		button.IconLabel(tr(lang, "Export"), "download", a.exportLogs).Key("logs-export").Style(s.Height(26), s.Padding(2, 8))
		button.Ghost(tr(lang, "Clear"), a.clearLogs).Key("logs-clear").Style(s.Height(26), s.Padding(2, 8))
	})

	ui.Dynamic(func() {
		switch d.LogsState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Waiting for the container details before loading logs…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			layout.Panel(func() {
				ui.Text(d.LogsErr).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.MaxWidth(640), s.LineHeight(1.35))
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
			msg := fmt.Sprintf("0 of %d lines match the filter.", len(logs))
			if lang == langZH {
				msg = fmt.Sprintf("0 / %d 行匹配筛选条件。", len(logs))
			}
			typography.Caption(msg).Style(s.NoShrink(true))
			return
		}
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
			ui.Text(d.TopErr.Get()).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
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
			ui.Text(d.DiffErr.Get()).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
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
		data.DataTable("Filesystem changes", changes, func(c container.FilesystemChange) string { return c.Path }, cols, func(c container.FilesystemChange, col int) {
			if col == 0 {
				lbl, variant := diffKindBadge(c.Kind)
				display.Badge(tr(lang, lbl), display.BadgeOptions{Variant: variant})
				return
			}
			ui.Text(c.Path).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(c.Path)
		}, data.DataTableOptions[string]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}
