// Dockhand is a Docker desktop client built with MyGo's native ui package.
// It runs as a single Go binary with no cgo and no WebView.
package main

import (
	_ "embed"
	"log"
	"runtime"

	"github.com/egoist/mygo"

	"dockhand/internal/app"
	"dockhand/internal/docker"
)

// version is the app version, matching mygo.json. Release builds may
// override it with -ldflags "-X main.version=...".
var version = "0.1.0"

//go:embed resources/icon.png
var appIcon []byte

func main() {
	engine := docker.New(docker.Options{})
	defer func() { _ = engine.Close() }()

	a := app.New(app.Options{
		Engine:    engine,
		Version:   version,
		Icon:      appIcon,
		RuntimeOS: runtime.GOOS,
	})
	mygo.App.SetName("Dockhand")
	mygo.App.SetVersion(version)
	mygo.App.WhenReady(func() {
		a.OpenWindow()
	})
	err := mygo.App.Run()
	a.WaitForTerminals()
	if err != nil {
		log.Fatal(err)
	}
}
