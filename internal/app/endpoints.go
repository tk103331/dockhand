package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/overlay"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/system"

	"dockhand/internal/docker"
)

func (a *App) discoverEndpoints() []docker.EndpointOption {
	if a.discoverEndptsFn != nil {
		return a.discoverEndptsFn()
	}
	return docker.DiscoverEndpoints()
}

func (a *App) openExternal(url string) error {
	if a.openExternalFn != nil {
		return a.openExternalFn(url)
	}
	if a.win != nil {
		return mygo.Shell.OpenExternal(url)
	}
	return nil
}

func (a *App) saveDialog(opts mygo.SaveDialogOptions) (string, error) {
	if a.saveDialogFn != nil {
		return a.saveDialogFn(opts)
	}
	if a.win != nil {
		opts.Parent = a.win
		return mygo.Dialog.Save(opts)
	}
	return "", nil
}

func (a *App) openDialog(opts mygo.OpenDialogOptions) ([]string, error) {
	if a.openDialogFn != nil {
		return a.openDialogFn(opts)
	}
	if a.win != nil {
		opts.Parent = a.win
		return mygo.Dialog.Open(opts)
	}
	return nil, nil
}

// openEndpointSwitcher discovers local Docker sockets and CLI contexts and
// opens the daemon switcher modal.
func (a *App) openEndpointSwitcher() {
	f := &a.endpointDlg
	f.Options.Set(a.discoverEndpoints())
	f.CustomHost.Set(a.Host())
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

func (a *App) closeEndpointSwitcher() {
	a.endpointDlg.Open.Set(false)
	a.endpointDlg.Err.Set("")
	a.invalidate()
}

// switchHost replaces the active Docker engine with one pointing at newHost,
// stops in-flight streams, resets cached lists, and refreshes the active view.
func (a *App) switchHost(newHost string) {
	h := strings.TrimSpace(newHost)
	if h == "" {
		a.endpointDlg.Err.Set("Enter a Docker daemon endpoint (e.g. unix:///var/run/docker.sock or tcp://host:2375).")
		a.invalidate()
		return
	}
	var eng docker.Engine
	if a.newEngineFn != nil {
		eng = a.newEngineFn(h)
	} else {
		eng = docker.New(docker.Options{Host: h})
	}
	a.cancelDaemon()
	a.daemonCtx, a.cancelDaemon = context.WithCancel(context.Background())
	a.resetDaemonActions()
	old := a.engine
	a.engine = eng
	if old != nil {
		_ = old.Close()
	}

	resolved := h
	if eng != nil && eng.Host() != "" {
		resolved = eng.Host()
	}
	a.host.Set(resolved)
	a.endpointDlg.Open.Set(false)
	a.endpointDlg.Err.Set("")

	// Cancel streams and clear stale data from the previous daemon.
	a.stopDetailActivity()
	a.stopComposeDetailActivity()
	a.closeComposeLogs()
	a.imgDetail.files.stop()
	a.volDetail.files.stop()
	a.stopEvents()
	a.stopPull()
	a.containersSeq++
	a.imagesSeq++
	a.volumesSeq++
	a.networksSeq++
	a.buildsSeq++
	a.storageSeq++
	a.imgDetail.Seq++
	a.netDetail.Seq++
	a.containersBusy, a.imagesBusy, a.volumesBusy, a.networksBusy, a.buildsBusy = false, false, false, false, false
	a.diskUsage.Set(docker.DiskUsageSummary{})
	a.systemInfo.Set(system.Info{})
	a.daemonState.Set(DaemonConnecting)
	a.daemonVersion.Set("")
	a.daemonAPI.Set("")
	a.daemonErr.Set("")
	a.containers.Set(nil)
	a.containersState.Set(LoadIdle)
	a.selectedContainers.Set(map[string]bool{})
	a.selectedImages.Set(map[string]bool{})
	a.selectedVolumes.Set(map[string]bool{})
	a.selectedNetworks.Set(map[string]bool{})
	for _, scroll := range a.listScroll {
		scroll.ScrollTo(0, 0)
	}
	a.activeContainerRow.Set("")
	a.activeImageRow.Set("")
	a.activeVolumeRow.Set("")
	a.activeNetworkRow.Set("")
	a.activeEventRow.Set(0)
	a.images.Set(nil)
	a.imagesState.Set(LoadIdle)
	a.volumes.Set(nil)
	a.volumesState.Set(LoadIdle)
	a.builds.Set(nil)
	a.buildsState.Set(LoadIdle)
	a.selectedBuildID.Set("")
	a.networks.Set(nil)
	a.networksState.Set(LoadIdle)
	a.events.Set(nil)
	a.eventFilter.Set("")
	a.eventsState.Set(LoadIdle)
	a.storageState.Set(LoadIdle)

	// Return to the parent list if a detail page for the old daemon was open.
	switch a.page.Get() {
	case pageDetail:
		a.page.Set(pageContainers)
		a.sidebarSel.Set(string(pageContainers))
	case pageComposeDetail:
		a.page.Set(pageCompose)
		a.sidebarSel.Set(string(pageCompose))
	case pageImageDetail:
		a.page.Set(pageImages)
		a.sidebarSel.Set(string(pageImages))
	case pageVolumeDetail:
		a.page.Set(pageVolumes)
		a.sidebarSel.Set(string(pageVolumes))
	case pageNetworkDetail:
		a.page.Set(pageNetworks)
		a.sidebarSel.Set(string(pageNetworks))
	}

	a.notice.Set(notice{text: fmt.Sprintf(a.tr("Switched Docker daemon to %s."), resolved)})
	a.persistSettings()
	a.RefreshStatus()
	a.refreshPage(a.page.Get())
	a.refreshSidebarCounts(true)
	a.updateTrayMenu()
}

func (a *App) endpointDialog() {
	lang := a.lang.Peek()
	f := &a.endpointDlg
	overlay.Modal(tr(lang, "Switch Docker daemon"), f.Open, overlay.ModalOptions{OnClose: a.closeEndpointSwitcher}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10), s.Padding(3)).Children(func() {
			typography.Caption(tr(lang, "Choose a discovered engine or Docker CLI context, or enter a custom endpoint."))
			ui.Dynamic(func() {
				opts := f.Options.Get()
				cur := a.Host()
				if len(opts) == 0 {
					typography.Caption(tr(lang, "No local Docker sockets or contexts were detected."))
					return
				}
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						for _, opt := range opts {
							ep := opt
							active := ep.Host == cur
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(6, 8), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
								ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
									ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
										ui.Text(ep.Name).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0)).Tooltip(ep.Name)
										if active {
											display.Badge(tr(lang, "Active"), display.BadgeOptions{Variant: display.BadgeSuccess})
										}
									})
									ui.Text(ep.Host).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ep.Host)
								})
								if !active {
									button.Outline(tr(lang, "Use"), func() { a.switchHost(ep.Host) }).Key("ep-use:"+ep.Host).Style(s.Height(26), s.Padding(2, 10))
								}
							})
						}
					})
				})
			})

			createField(tr(lang, "Custom endpoint"), func() {
				ui.TextInput(f.CustomHost).Placeholder("unix:///var/run/docker.sock or tcp://host:2375").
					OnSubmit(func() { a.switchHost(f.CustomHost.Get()) }).
					Key("ep-custom").Label("Custom endpoint").
					Style(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeEndpointSwitcher).Key("ep-cancel")
			button.Solid(tr(lang, "Connect"), func() { a.switchHost(f.CustomHost.Get()) }).Key("ep-connect")
		})
	})
}
