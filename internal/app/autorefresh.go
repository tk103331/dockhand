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
					a.sidebarRefreshTick()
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
	if a.closed || !a.autoRefresh.Get() || a.engine == nil || a.hasOpenDialog() {
		return
	}
	switch a.page.Get() {
	case pageContainers, pageCompose, pageComposeDetail:
		a.refreshContainers(true)
	case pageImages:
		a.refreshImages(true)
	case pageVolumes:
		a.refreshVolumes(true)
	case pageNetworks:
		a.refreshNetworks(true)
	case pageBuilds:
		a.refreshBuilds(true)
	}
}

// sidebarRefreshTick quietly refreshes the sidebar badge counts of non-active
// resource lists so menu counters stay up to date automatically.
func (a *App) sidebarRefreshTick() {
	if a.closed || !a.autoRefresh.Get() || a.engine == nil || a.hasOpenDialog() {
		return
	}
	a.refreshTicks++
	includeBuilds := a.refreshTicks%3 == 1
	a.refreshSidebarCounts(includeBuilds)
}

// refreshSidebarCounts quietly refreshes every resource list that drives a
// sidebar count badge (skipping any list already busy).
func (a *App) refreshSidebarCounts(includeBuilds bool) {
	if a.closed || a.engine == nil {
		return
	}
	a.refreshContainers(true)
	a.refreshImages(true)
	a.refreshVolumes(true)
	a.refreshNetworks(true)
	if includeBuilds {
		a.refreshBuilds(true)
	}
}
