package app

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/moby/moby/api/types/container"
)

const maxTrayContainers = 12

// setupTray creates the menu bar / notification area tray item when running
// with a real window. Failures (such as headless environments) are ignored.
func (a *App) setupTray() {
	if a.win == nil || a.tray != nil {
		return
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "dev.dockhand.tray",
		Icon:    a.icon,
		ToolTip: "Dockhand",
		Menu:    mygo.NewMenu(a.buildTrayMenuItems()),
	})
	if err != nil {
		return
	}
	a.tray = tray
}

func (a *App) destroyTray() {
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
}

func (a *App) updateTrayMenu() {
	if a.tray == nil || a.closed {
		return
	}
	a.tray.SetMenu(mygo.NewMenu(a.buildTrayMenuItems()))
}

// buildTrayMenuItems constructs the menu bar items reflecting daemon status
// and containers with quick Start/Stop controls, matching Kiri's tray UX.
func (a *App) buildTrayMenuItems() []*mygo.MenuItem {
	lang := a.lang.Peek()
	engineName := friendlyDaemonName(a.Host(), a.systemInfo.Peek().OperatingSystem)
	if engineName == "" {
		engineName = "Docker"
	}
	statusLabel := engineName + ": " + tr(lang, "Connecting…")
	switch a.daemonState.Peek() {
	case DaemonConnected:
		running := 0
		for _, ct := range a.containers.Peek() {
			if ct.State == container.StateRunning {
				running++
			}
		}
		if lang == langZH {
			statusLabel = fmt.Sprintf("%s：已连接（%d 运行中）", engineName, running)
		} else {
			statusLabel = fmt.Sprintf("%s: Connected (%d running)", engineName, running)
		}
	case DaemonUnreachable:
		if lang == langZH {
			statusLabel = engineName + "：不可达"
		} else {
			statusLabel = engineName + ": Unreachable"
		}
	}

	items := []*mygo.MenuItem{
		{Label: statusLabel, Disabled: true},
		mygo.Separator(),
		{
			Label: tr(lang, "Show Dockhand"),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if a.win != nil {
					a.win.Show()
					a.win.Focus()
				}
			},
		},
		{
			Label: tr(lang, "Refresh"),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.RefreshStatus()
				a.refreshPage(a.page.Peek())
			},
		},
	}

	ctrs := a.containers.Peek()
	if len(ctrs) > 0 {
		items = append(items, mygo.Separator())
		shown := ctrs
		if len(shown) > maxTrayContainers {
			shown = shown[:maxTrayContainers]
		}
		for _, ct := range shown {
			c := ct
			name := displayContainerName(c)
			running := c.State == container.StateRunning
			stateMark := "○"
			actionLabel := tr(lang, "Start")
			actionVerb := actionStart
			if running {
				stateMark = "●"
				actionLabel = tr(lang, "Stop")
				actionVerb = actionStop
			}
			items = append(items, &mygo.MenuItem{
				Label: fmt.Sprintf("%s %s", stateMark, name),
				Submenu: []*mygo.MenuItem{
					{
						Label: actionLabel,
						Click: func(*mygo.MenuItem, *mygo.Window) {
							a.containerAction(c.ID, actionVerb)
						},
					},
					{
						Label: tr(lang, "Open Details"),
						Click: func(*mygo.MenuItem, *mygo.Window) {
							if a.win != nil {
								a.win.Show()
								a.win.Focus()
							}
							a.openContainer(c.ID, name)
						},
					},
				},
			})
		}
		if len(ctrs) > maxTrayContainers {
			moreLabel := fmt.Sprintf("… and %d more", len(ctrs)-maxTrayContainers)
			if lang == langZH {
				moreLabel = fmt.Sprintf("… 以及另外 %d 项", len(ctrs)-maxTrayContainers)
			}
			items = append(items, &mygo.MenuItem{
				Label:    moreLabel,
				Disabled: true,
			})
		}
	}

	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Role: mygo.RoleQuit, Label: tr(lang, "Quit Dockhand")},
	)
	return items
}
