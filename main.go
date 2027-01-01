// Dockhand is a Docker desktop client built with MyGo's native ui package.
// It runs as a single Go binary with no cgo and no WebView.
package main

import (
	_ "embed"
	"log"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"dockhand/internal/app"
	"dockhand/internal/docker"
)

// version is the app version, matching mygo.json. Release builds may
// override it with -ldflags "-X main.version=...".
var version = "0.5.0"

//go:embed resources/icon.png
var appIcon []byte

func main() {
	mygo.App.SetName("Dockhand")
	mygo.App.SetVersion(version)

	// The updater plugin checks for signed releases in the background and
	// draws the "A new version is available" window in native UI. It reads
	// updates.publicKey and updates.github from mygo.json at build time.
	mygo.Use(updater.Plugin)
	mygo.App.SetMenu(appMenu())

	settingsPath := app.DefaultSettingsPath()
	saved := app.LoadSettings(settingsPath)

	engine := docker.New(docker.Options{Host: saved.Host})
	defer func() { _ = engine.Close() }()

	a := app.New(app.Options{
		Engine:          engine,
		Version:         version,
		Icon:            appIcon,
		RuntimeOS:       runtime.GOOS,
		SettingsPath:    settingsPath,
		CheckForUpdates: updater.CheckForUpdates,
	})
	var unsubscribeUpdate func()
	mygo.App.WhenReady(func() {
		syncUpdate := func() { a.SetAvailableUpdate(updater.AvailableVersion()) }
		unsubscribeUpdate = updater.OnChange(syncUpdate)
		syncUpdate()
		a.OpenWindow()
	})
	err := mygo.App.Run()
	if unsubscribeUpdate != nil {
		unsubscribeUpdate()
	}
	a.WaitForTerminals()
	if err != nil {
		log.Fatal(err)
	}
}

// appMenu is the menu bar: About and Check for Updates… in the app menu, and
// the Edit and Window menus MyGo's default menu has. SetMenu replaces the
// default, so list them again.
func appMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Dockhand", Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	})
}
