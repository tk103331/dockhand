package app

import (
	"context"
	"fmt"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/data"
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
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	a.storagePruning.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		var freed uint64
		var ctrs, imgs, nets int

		if res, err := engine.PruneBuildCache(ctx); err != nil {
			a.finishStoragePrune(0, 0, 0, 0, err)
			return
		} else {
			freed += res.Reclaimed
		}
		if res, err := engine.PruneContainers(ctx); err != nil {
			a.finishStoragePrune(freed, 0, 0, 0, err)
			return
		} else {
			freed += res.Reclaimed
			ctrs = res.Deleted
		}
		if res, err := engine.PruneImages(ctx); err != nil {
			a.finishStoragePrune(freed, ctrs, 0, 0, err)
			return
		} else {
			freed += res.Reclaimed
			imgs = res.Deleted
		}
		if res, err := engine.PruneNetworks(ctx); err != nil {
			a.finishStoragePrune(freed, ctrs, imgs, 0, err)
			return
		} else {
			nets = res.Deleted
		}
		a.finishStoragePrune(freed, ctrs, imgs, nets, nil)
	})
}

func (a *App) finishStoragePrune(freed uint64, ctrs, imgs, nets int, err error) {
	a.post(func() {
		if a.closed {
			return
		}
		a.storagePruning.Set(false)
		if err != nil {
			a.noteDaemonError(err)
			a.notice.Set(notice{text: "Could not reclaim storage: " + docker.UserMessage(err), err: true})
		} else if freed == 0 && ctrs == 0 && imgs == 0 && nets == 0 {
			a.notice.Set(notice{text: "Nothing unused to reclaim."})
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
	listToolbar("Storage", nil, a.storageState, a.RefreshStorage, func() {
		button.LoadingButton("Reclaim space", a.storagePruning, a.askPruneStorage).
			Key("storage-prune").
			Disabled(func() bool { return a.storagePruning.Get() || a.storageState.Get() != LoadLoaded })
	})

	ui.Dynamic(func() {
		switch a.storageState.Get() {
		case LoadIdle:
			ui.Text("Storage usage has not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Calculating storage usage…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load storage usage", a.storageErr.Get(), a.storageErrKind.Get() == docker.KindUnavailable, a.retry(pageStorage))
		case LoadLoaded:
			a.storageContent()
		}
	})
}

func (a *App) storageContent() {
	du := a.diskUsage.Get()
	info := a.systemInfo.Get()
	apiVersion := a.daemonAPI.Get()

	type duRow struct {
		name   string
		bucket docker.DiskUsageBucket
	}
	rows := []duRow{
		{name: "Images", bucket: du.Images},
		{name: "Containers", bucket: du.Containers},
		{name: "Volumes", bucket: du.Volumes},
		{name: "Build cache", bucket: du.BuildCache},
	}

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			// Disk usage breakdown panel.
			layout.Panel(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					sectionHeading("Disk usage", "hard-drive")
					ui.Spacer()
					typography.Caption(fmt.Sprintf("Total %s · Reclaimable %s", formatBytes(du.TotalSize()), formatBytes(du.TotalReclaimable()))).Style(s.SingleLine(true))
				})
				cols := []ui.TableColumn{
					{Title: "Resource", MinWidth: 120},
					{Title: "Total", Width: 72, Align: s.End},
					{Title: "Active", Width: 72, Align: s.End},
					{Title: "Size", Width: 100, Align: s.End},
					{Title: "Reclaimable", Width: 112, Align: s.End},
				}
				data.DataTable("Disk usage", rows, func(r duRow) string { return r.name }, cols, func(r duRow, col int) {
					switch col {
					case 0:
						ui.Text(r.name).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true))
					case 1:
						ui.Text(fmt.Sprintf("%d", r.bucket.TotalCount)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					case 2:
						ui.Text(fmt.Sprintf("%d", r.bucket.ActiveCount)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					case 3:
						ui.Text(formatBytes(r.bucket.TotalSize)).Style(s.FontSize(12), s.SingleLine(true))
					case 4:
						ui.Text(formatBytes(r.bucket.Reclaimable)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
				}, data.DataTableOptions[string]{}).Style(s.Height(188), s.NoShrink(true))
			}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(8))

			// Daemon & host system info panel.
			a.systemInfoPanel(info, apiVersion)
		})
	})
}

func (a *App) systemInfoPanel(info system.Info, apiVersion string) {
	layout.Panel(func() {
		sectionHeading("Docker daemon", "server")
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			if info.ServerVersion != "" {
				inspectRow("Engine", info.ServerVersion, false)
			}
			if apiVersion != "" {
				inspectRow("API version", apiVersion, false)
			}
			if host := a.Host(); host != "" {
				inspectRow("Endpoint", host, true)
			}
			if info.OperatingSystem != "" {
				inspectRow("OS", info.OperatingSystem, false)
			}
			if info.KernelVersion != "" {
				inspectRow("Kernel", info.KernelVersion, true)
			}
			if info.Architecture != "" {
				inspectRow("Arch", info.Architecture, false)
			}
			if info.NCPU > 0 {
				inspectRow("CPUs", fmt.Sprintf("%d", info.NCPU), false)
			}
			if info.MemTotal > 0 {
				inspectRow("Memory", formatBytes(info.MemTotal), false)
			}
			if info.Driver != "" {
				inspectRow("Storage", info.Driver, false)
			}
			if info.Containers > 0 || info.ContainersRunning > 0 {
				inspectRow("Containers", fmt.Sprintf("%d running · %d paused · %d stopped", info.ContainersRunning, info.ContainersPaused, info.ContainersStopped), false)
			}
		})
	}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
}
