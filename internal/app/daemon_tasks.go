package app

import (
	"context"

	"github.com/egoist/mygo/ui"
)

// A task belongs to one connection, even when the user switches away and
// back to the same socket before a result reaches the UI thread.
type daemonTask struct {
	ctx context.Context
	app *App
}

func (a *App) runDaemonTask(work func(daemonTask)) {
	task := daemonTask{ctx: a.daemonCtx, app: a}
	a.runAsync(func() {
		if task.ctx.Err() == nil {
			work(task)
		}
	})
}

func (task daemonTask) post(update func()) {
	task.app.post(func() {
		if task.ctx.Err() == nil {
			update()
		}
	})
}

// Clear progress immediately. Callbacks from the previous daemon are discarded,
// so they can neither clear a newer action nor finish resetting the old UI.
func (a *App) resetDaemonActions() {
	for _, pending := range []*ui.Signal[map[string]string]{a.pending, a.pendingImg, a.pendingNetworks, a.pendingVolumes, a.composePending} {
		pending.Set(map[string]string{})
	}
	for _, busy := range []*ui.Signal[bool]{a.bulkBusy, a.bulkImgBusy, a.bulkVolBusy, a.bulkNetBusy,
		a.pruningContainers, a.pruning, a.pruningNetworks, a.pruningVolumes, a.pruningBuilds,
		a.storagePruning, a.imgTransferBusy, a.netConnectBusy} {
		busy.Set(false)
	}
	a.netConnectSeq++
	a.netConnectTarget.Set("")
	a.composeCollapsed.Set(map[string]bool{})
	a.pullRef.Set("")
	a.pullActiveRef.Set("")
	a.hubSearch.State.Set(LoadIdle)
	a.hubSearch.Results.Set(nil)
	a.hubSearch.Err.Set("")
	a.hubSearch.Open.Set(false)
	a.create.HubSeq++
	a.resetDialogs()
}
