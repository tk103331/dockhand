package app

import (
	"context"
	"time"
)

// defaultRefreshInterval is how often list pages refresh themselves.
const defaultRefreshInterval = 5 * time.Second

// startAutoRefresh starts the ticker that refreshes the visible list page
// every refreshInterval while autoRefresh is on. It exits when stopAutoRefresh
// cancels its context. The ticker goroutine only posts ticks to the UI
// thread; all state checks and refreshes happen there.
func (a *App) startAutoRefresh() {
	if a.refreshCancel != nil {
		return
	}
	interval := a.refreshInterval
	if interval <= 0 {
		interval = defaultRefreshInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.refreshCancel = cancel
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.post(func() {
					if ctx.Err() != nil {
						return
					}
					a.autoRefreshTick()
				})
			}
		}
	}()
}

// stopAutoRefresh cancels the auto-refresh ticker, if running.
func (a *App) stopAutoRefresh() {
	if a.refreshCancel != nil {
		a.refreshCancel()
		a.refreshCancel = nil
	}
}

// autoRefreshTick refreshes the visible list page unless the window is
// closed, auto-refresh is paused, or a dialog is open. It runs on the UI
// thread and uses the quiet refresh so a loaded table stays on screen.
func (a *App) autoRefreshTick() {
	if a.closed || !a.autoRefresh.Get() || a.engine == nil {
		return
	}
	if a.confirm.Get() != nil || a.create.Open.Get() || a.rename.Open.Get() || a.volCreate.Open.Get() || a.netCreate.Open.Get() || a.commit.Open.Get() || a.update.Open.Get() || a.imgTag.Open.Get() || a.endpointDlg.Open.Get() {
		return
	}
	switch a.page.Get() {
	case pageContainers, pageCompose:
		a.refreshContainers(true)
	case pageImages:
		a.refreshImages(true)
	}
}
