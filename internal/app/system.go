package app

import (
	"context"
	"fmt"

	"github.com/ELY-Open-Source/CrychicUI/button"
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
	layout.Panel(func() {
		a.sectionHeading("Docker daemon", "server")
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			if info.ServerVersion != "" {
				inspectRow(tr(lang, "Engine"), info.ServerVersion, false)
			}
			if apiVersion != "" {
				inspectRow(tr(lang, "API version"), apiVersion, false)
			}
			if host := a.Host(); host != "" {
				inspectRow(tr(lang, "Endpoint"), host, true)
			}
			if info.OperatingSystem != "" {
				inspectRow("OS", info.OperatingSystem, false)
			}
			if info.KernelVersion != "" {
				inspectRow(tr(lang, "Kernel"), info.KernelVersion, true)
			}
			if info.Architecture != "" {
				inspectRow(tr(lang, "Arch"), info.Architecture, false)
			}
			if info.NCPU > 0 {
				inspectRow("CPUs", fmt.Sprintf("%d", info.NCPU), false)
			}
			if info.MemTotal > 0 {
				inspectRow(tr(lang, "Memory"), formatBytes(info.MemTotal), false)
			}
			if info.Driver != "" {
				inspectRow(tr(lang, "Storage"), info.Driver, false)
			}
			if info.Containers > 0 || info.ContainersRunning > 0 {
				ctrSummary := fmt.Sprintf("%d running · %d paused · %d stopped", info.ContainersRunning, info.ContainersPaused, info.ContainersStopped)
				if lang == langZH {
					ctrSummary = fmt.Sprintf("%d 运行中 · %d 已暂停 · %d 已停止", info.ContainersRunning, info.ContainersPaused, info.ContainersStopped)
				}
				inspectRow(tr(lang, "Containers"), ctrSummary, false)
			}
		})
	}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
}
