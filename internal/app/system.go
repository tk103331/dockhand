package app

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/system"

	"dockhand/internal/docker"
)

// RefreshStorage loads daemon system info and Docker disk usage (`system df`).
func (a *App) RefreshStorage() {
	a.storageSeq++
	seq := a.storageSeq
	if a.engine == nil {
		a.storageState.Set(LoadError)
		a.storageErr.Set("Docker is not configured: no engine is available.")
		a.storageErrKind.Set(docker.KindUnavailable)
		a.invalidate()
		return
	}
	a.storageState.Set(LoadLoading)
	a.storageErr.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		info, infoErr := engine.Info(ctx)
		du, duErr := engine.DiskUsage(ctx)
		a.post(func() {
			if a.closed || seq != a.storageSeq {
				return
			}
			if duErr != nil && infoErr != nil {
				a.storageState.Set(LoadError)
				a.storageErr.Set(docker.UserMessage(duErr))
				a.storageErrKind.Set(docker.KindOf(duErr))
				a.noteDaemonError(duErr)
				return
			}
			if infoErr == nil {
				a.systemInfo.Set(info)
				if info.ServerVersion != "" {
					a.daemonVersion.Set(info.ServerVersion)
				}
			}
			if duErr != nil {
				a.storageState.Set(LoadError)
				a.storageErr.Set(docker.UserMessage(duErr))
				a.storageErrKind.Set(docker.KindOf(duErr))
				a.noteDaemonError(duErr)
				return
			}
			a.diskUsage.Set(du)
			a.storageState.Set(LoadLoaded)
			a.storageErr.Set("")
			a.storageErrKind.Set(docker.Kind(""))
		})
	})
}

func (a *App) askPruneStorage() {
	if a.storagePruning.Get() {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       "Reclaim unused Docker storage?",
		Body:        "Prunes unused build cache, stopped containers, dangling images, and unused networks. Volumes are kept.",
		Buttons:     []string{"Cancel", "Reclaim"},
		DaemonWide:  true,
		Destructive: true,
		OnConfirm:   a.pruneStorage,
	})
}

// pruneStorage runs the Kiri-inspired cleanup sequence: build cache, stopped
// containers, dangling images, and unused networks.
func (a *App) pruneStorage() {
	if a.storagePruning.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	a.storagePruning.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		var freed uint64
		var ctrs, imgs, nets int

		if res, err := engine.PruneBuildCache(ctx); err != nil {
			a.finishStoragePrune(task, 0, 0, 0, 0, err)
			return
		} else {
			freed += res.Reclaimed
		}
		if res, err := engine.PruneContainers(ctx); err != nil {
			a.finishStoragePrune(task, freed, 0, 0, 0, err)
			return
		} else {
			freed += res.Reclaimed
			ctrs = res.Deleted
		}
		if res, err := engine.PruneImages(ctx); err != nil {
			a.finishStoragePrune(task, freed, ctrs, 0, 0, err)
			return
		} else {
			freed += res.Reclaimed
			imgs = res.Deleted
		}
		if res, err := engine.PruneNetworks(ctx); err != nil {
			a.finishStoragePrune(task, freed, ctrs, imgs, 0, err)
			return
		} else {
			nets = res.Deleted
		}
		a.finishStoragePrune(task, freed, ctrs, imgs, nets, nil)
	})
}

func (a *App) finishStoragePrune(task daemonTask, freed uint64, ctrs, imgs, nets int, err error) {
	task.post(func() {
		a.storagePruning.Set(false)
		if err != nil {
			a.noteDaemonError(err)
			a.notice.Set(notice{text: a.trf("Could not reclaim storage: %s", docker.UserMessage(err)), err: true})
		} else if freed == 0 && ctrs == 0 && imgs == 0 && nets == 0 {
			a.notice.Set(notice{text: a.tr("Nothing unused to reclaim.")})
		} else {
			a.notice.Set(notice{
				text: fmt.Sprintf("Reclaimed %s (removed %s, %s, %s).",
					formatBytes(int64(freed)),
					plural(ctrs, "container", "containers"),
					plural(imgs, "image", "images"),
					plural(nets, "network", "networks")),
			})
		}
		a.RefreshStorage()
	})
}

// storageView draws daemon system information, disk usage breakdown, and space reclamation.
func (a *App) storageView() {
	lang := a.lang.Peek()
	a.listToolbar("System", "hard-drive", nil, a.storageState, a.RefreshStorage, nil, func() {
		button.LoadingButton(tr(lang, "Reclaim space"), a.storagePruning, a.askPruneStorage).
			Key("storage-prune").
			Disabled(func() bool { return a.storagePruning.Get() || a.storageState.Get() != LoadLoaded })
	})

	ui.Dynamic(func() {
		switch a.storageState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Storage usage has not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text(tr(lang, "Calculating storage usage…")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load storage usage", a.storageErr.Get(), a.storageErrKind.Get() == docker.KindUnavailable, a.retry(pageStorage))
		case LoadLoaded:
			a.storageContent()
		}
	})
}

func (a *App) storageContent() {
	lang := a.lang.Peek()
	du := a.diskUsage.Get()
	info := a.systemInfo.Get()
	apiVersion := a.daemonAPI.Get()

	type duRow struct {
		name   string
		page   Page
		color  s.Color
		bucket docker.DiskUsageBucket
	}
	rows := []duRow{
		{name: "Images", page: pageImages, color: s.Palette.Accent, bucket: du.Images},
		{name: "Containers", page: pageContainers, color: s.Palette.Success, bucket: du.Containers},
		{name: "Volumes", page: pageVolumes, color: s.Palette.Warning, bucket: du.Volumes},
		{name: "Build cache", page: pageBuilds, color: s.Palette.TextMuted, bucket: du.BuildCache},
	}

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			// Disk usage breakdown panel.
			layout.Panel(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					a.sectionHeading("Disk usage", "hard-drive")
					ui.Spacer()
					summary := fmt.Sprintf("Total %s · Reclaimable %s", formatBytes(du.TotalSize()), formatBytes(du.TotalReclaimable()))
					if lang == langZH {
						summary = fmt.Sprintf("总计 %s · 可回收 %s", formatBytes(du.TotalSize()), formatBytes(du.TotalReclaimable()))
					}
					typography.Caption(summary).Style(s.SingleLine(true))
				})
				if total := du.TotalSize(); total > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Height(7), s.Radius(4), s.Overflow(s.Clip), s.Background(s.Palette.Border)).Children(func() {
						for _, row := range rows {
							if row.bucket.TotalSize <= 0 {
								continue
							}

							pct := float32(row.bucket.TotalSize) * 100 / float32(total)
							ui.Box().Style(s.Width(s.Percent(pct)), s.Height(s.Fill), s.Background(row.color)).Tooltip(fmt.Sprintf("%s · %s · %.1f%%", tr(lang, row.name), formatBytes(row.bucket.TotalSize), pct))
						}
					})
				}
				activeColTitle := "Active"
				if lang == langZH {
					activeColTitle = "活跃"
				}
				cols := []ui.TableColumn{
					{Title: tr(lang, "Resource"), MinWidth: 112},
					{Title: tr(lang, "Total"), Width: 72, Align: s.End},
					{Title: activeColTitle, Width: 72, Align: s.End},
					{Title: tr(lang, "Size"), Width: 100, Align: s.End},
					{Title: tr(lang, "Reclaimable"), Width: 112, Align: s.End},
				}
				appTable("Disk usage", nil, rows, func(r duRow) string { return r.name }, cols, func(r duRow, col int) {
					switch col {
					case 0:
						ui.Box().Style(s.Size(7), s.Radius(2), s.Background(r.color), s.NoShrink(true))
						ui.Text(tr(lang, r.name)).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true))
					case 1:
						ui.Text(fmt.Sprintf("%d", r.bucket.TotalCount)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					case 2:
						ui.Text(fmt.Sprintf("%d", r.bucket.ActiveCount)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					case 3:
						ui.Text(formatBytes(r.bucket.TotalSize)).Style(s.FontSize(12), s.SingleLine(true))
					case 4:
						ui.Text(formatBytes(r.bucket.Reclaimable)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
				}, nil, a.activeStorageRow, func(r duRow) { a.navigate(r.page) }).Style(s.Height(188), s.NoShrink(true))
			}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(8))

			// Daemon & host system info panel.
			a.systemInfoPanel(info, apiVersion)
		})
	})
}

func (a *App) systemInfoPanel(info system.Info, apiVersion string) {
	lang := a.lang.Peek()
	type field struct {
		label, value string
	}
	renderFields := func(fields []field) {
		for _, entry := range fields {
			if entry.value == "" {
				continue
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(10)).Children(func() {
				typography.Caption(tr(lang, entry.label)).Style(s.Width(138), s.NoShrink(true))
				ui.Text(entry.value).Selectable().Style(s.FontSize(12.5), s.Grow(1), s.Basis(0), s.MinWidth(0))
			})
		}
	}
	section := func(title, glyph string, fields []field) {
		hasData := false
		for _, entry := range fields {
			if entry.value != "" {
				hasData = true
				break
			}
		}
		if !hasData {
			return
		}
		expanded := func() bool { return a.storageInfoSection.Get() == title }
		ui.ButtonBase().Key("docker-info:"+title).Label(tr(lang, title)).Expanded(expanded).OnClick(func() {
			if a.storageInfoSection.Peek() == title {
				a.storageInfoSection.Set("")
			} else {
				a.storageInfoSection.Set(title)
			}
		}).Style(s.Width(s.Fill), s.Height(32), s.Align(s.Center), s.Justify(s.Start), s.Padding(0, 6), s.Radius(5), s.Gap(8),
			s.Hover(s.Background(s.Palette.SurfaceHover))).Children(func() {
			ui.Icon(icon.Must(glyph)).Style(s.Size(15), s.TextColor(s.Palette.Accent))
			ui.Text(tr(lang, title)).Style(s.FontSize(12.5), s.FontWeight(600), s.Grow(1), s.Basis(0))
			ui.DynamicOn(expanded, func(open bool) {
				chevron := "chevron-right"
				if open {
					chevron = "chevron-down"
				}
				ui.Icon(icon.Must(chevron)).Style(s.Size(13), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Show(expanded, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(5, 8, 9, 8), s.Gap(5)).Children(func() { renderFields(fields) })
		})
	}
	count := func(n int) string {
		if n <= 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	platform := strings.Trim(info.OSType+"/"+info.Architecture, "/")
	memory := ""
	if info.MemTotal > 0 {
		memory = formatBytes(info.MemTotal)
	}

	daemon := []field{
		{"Daemon name", info.Name}, {"Daemon ID", info.ID},
	}
	runtimeNames := make([]string, 0, len(info.Runtimes))
	for name := range info.Runtimes {
		runtimeNames = append(runtimeNames, name)
	}
	sort.Strings(runtimeNames)
	runtime := []field{
		{"Default runtime", info.DefaultRuntime},
		{"Available runtimes", strings.Join(runtimeNames, ", ")},
		{"Cgroup driver", info.CgroupDriver}, {"Cgroup version", info.CgroupVersion},
		{"Logging driver", info.LoggingDriver},
		{"Init binary", info.InitBinary},
		{"Containerd version", info.ContainerdCommit.ID}, {"runc version", info.RuncCommit.ID},
		{"Container isolation", string(info.Isolation)},
	}
	if info.ServerVersion != "" || info.ID != "" {
		status := func(enabled bool) string {
			if enabled {
				return tr(lang, "Enabled")
			}
			return tr(lang, "Disabled")
		}
		ctrSummary := fmt.Sprintf("%d running · %d paused · %d stopped", info.ContainersRunning, info.ContainersPaused, info.ContainersStopped)
		if lang == langZH {
			ctrSummary = fmt.Sprintf("%d 运行中 · %d 已暂停 · %d 已停止", info.ContainersRunning, info.ContainersPaused, info.ContainersStopped)
		}
		daemon = append(daemon, field{"Containers", ctrSummary}, field{"Images", strconv.Itoa(info.Images)})
		runtime = append(runtime,
			field{"Live restore", status(info.LiveRestoreEnabled)},
			field{"Debug mode", status(info.Debug)},
			field{"Experimental features", status(info.ExperimentalBuild)},
		)
	}
	size := ui.Current().Size()
	wide := func() bool { return size.Get().Width >= 1060 }
	layout.Panel(func() {
		a.sectionHeading("Docker daemon", "server")
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Direction(func() s.Axis {
			if wide() {
				return s.Horizontal
			}
			return s.Vertical
		})).Children(func() {
			column := func(fields []field) {
				ui.Column().Style(s.MinWidth(0), s.Gap(5), s.Dynamic(func() s.Attr {
					if wide() {
						return s.Of(s.Grow(1), s.Basis(0))
					}
					return s.Width(s.Fill)
				})).Children(func() { renderFields(fields) })
			}
			column([]field{{"Engine", info.ServerVersion}, {"API version", apiVersion}, {"Endpoint", a.Host()}})
			column([]field{{"OS", info.OperatingSystem}, {"Platform", platform}, {"Storage driver", info.Driver}})
		})
	}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(8))

	storage := []field{{"Docker root directory", info.DockerRootDir}}
	for _, entry := range info.DriverStatus {
		if entry[0] != "" {
			storage = append(storage, field{entry[0], entry[1]})
		}
	}
	addressPools := make([]string, 0, len(info.DefaultAddressPools))
	for _, pool := range info.DefaultAddressPools {
		addressPools = append(addressPools, fmt.Sprintf("%s → /%d", pool.Base, pool.Size))
	}
	if len(info.Warnings) > 0 {
		layout.Panel(func() {
			a.sectionHeading("Daemon warnings", "triangle-alert")
			for _, warning := range info.Warnings {
				ui.Text(warning).Selectable().Style(s.Width(s.Fill), s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			}
		}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
	}
	layout.Panel(func() {
		a.sectionHeading("Docker details", "sliders-horizontal")
		section("Daemon details", "server", daemon)
		section("Host environment", "monitor", []field{
			{"OS version", info.OSVersion}, {"Kernel", info.KernelVersion},
			{"CPUs", count(info.NCPU)}, {"Memory", memory}, {"System time", info.SystemTime},
		})
		section("Docker storage", "database", storage)
		section("Container runtime", "box", runtime)
		section("Docker plugins", "plug", []field{
			{"Volume plugins", strings.Join(info.Plugins.Volume, ", ")},
			{"Network plugins", strings.Join(info.Plugins.Network, ", ")},
			{"Logging plugins", strings.Join(info.Plugins.Log, ", ")},
			{"Authorization plugins", strings.Join(info.Plugins.Authorization, ", ")},
		})
		section("Network and security", "shield", []field{
			{"Swarm state", tr(lang, string(info.Swarm.LocalNodeState))},
			{"Default address pools", strings.Join(addressPools, "\n")},
			{"Security options", strings.Join(info.SecurityOptions, "\n")},
		})
	}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(3))

}
