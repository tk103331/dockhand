// Package app is Dockhand's native user interface, built with MyGo's ui package.
package app

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

// LoadState is where an asynchronous list is in its lifecycle.
type LoadState int

const (
	// LoadIdle means nothing has been requested yet.
	LoadIdle LoadState = iota
	// LoadLoading means a request is in flight.
	LoadLoading
	// LoadLoaded means the list holds the latest result.
	LoadLoaded
	// LoadError means the last request failed; Err holds the user-presentable message.
	LoadError
)

// Options configures New.
type Options struct {
	// Engine is the Docker engine the app talks to. Nil is allowed: refreshes
	// then fail with a user-presentable error instead of panicking.
	Engine docker.Engine
	// Version is shown in the placeholder header.
	Version string
	// Icon is the optional PNG used for the Dock or window icon.
	Icon []byte
	// RuntimeOS is the GOOS the app runs on ("darwin", "windows", ...).
	RuntimeOS string
	// Async runs background work. Nil means "go fn()".
	Async func(func())
	// Post publishes a state change to the UI thread. Nil means
	// Window.Update, or running fn inline when there is no window.
	Post func(func())
	// Timeout bounds each request. Zero uses docker.DefaultTimeout.
	Timeout time.Duration
}

// App is the window's state and view.
//
// State is written on the UI thread only: background fetches publish their
// results through post, which hops onto the UI thread (Window.Update) and
// discards results that arrive after a newer request or after the window closed.
type App struct {
	engine    docker.Engine
	version   string
	icon      []byte
	runtimeOS string
	asyncFn   func(func())
	postFn    func(func())
	timeout   time.Duration

	win    *mygo.Window
	closed bool

	// Containers state.
	containers      []container.Summary
	containersState LoadState
	containersErr   string
	containersSeq   int
}

// New creates an App. It never returns nil.
func New(opts Options) *App {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = docker.DefaultTimeout
	}
	return &App{
		engine:    opts.Engine,
		version:   opts.Version,
		icon:      opts.Icon,
		runtimeOS: opts.RuntimeOS,
		asyncFn:   opts.Async,
		postFn:    opts.Post,
		timeout:   timeout,
	}
}

// Host returns the Docker daemon endpoint the app talks to, or "".
func (a *App) Host() string {
	if a.engine == nil {
		return ""
	}
	return a.engine.Host()
}

// ContainersState returns where the container list is in its lifecycle.
func (a *App) ContainersState() LoadState { return a.containersState }

// ContainersError returns the user-presentable error of the last failed refresh.
func (a *App) ContainersError() string { return a.containersErr }

// Containers returns the loaded containers (do not mutate the slice).
func (a *App) Containers() []container.Summary { return a.containers }

// OpenWindow opens the main window and starts loading the container list.
// Call it from mygo.App.WhenReady on the UI thread.
func (a *App) OpenWindow() {
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Dockhand",
		Width:     1040,
		Height:    720,
		MinWidth:  760,
		MinHeight: 520,
		StateKey:  "main",
		Content:   ui.View(a.view),
	})
	a.win.OnClosed(a.markClosed)
	if len(a.icon) > 0 {
		if a.runtimeOS == "darwin" {
			_ = mygo.App.Dock.SetIcon(a.icon)
		} else {
			_ = a.win.SetIcon(a.icon)
		}
	}
	a.RefreshContainers()
}

// RefreshContainers starts an asynchronous fetch of all containers and
// returns immediately. Only the newest request's result is applied.
func (a *App) RefreshContainers() {
	a.containersSeq++
	seq := a.containersSeq
	if a.engine == nil {
		a.containers = nil
		a.containersState = LoadError
		a.containersErr = "Docker is not configured: no engine is available."
		a.invalidate()
		return
	}
	a.containersState = LoadLoading
	a.containersErr = ""
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		items, err := engine.ListContainers(ctx, true)
		a.post(func() {
			if a.closed || seq != a.containersSeq {
				return
			}
			if err != nil {
				a.containers = nil
				a.containersState = LoadError
				a.containersErr = docker.UserMessage(err)
				return
			}
			a.containers = items
			a.containersState = LoadLoaded
			a.containersErr = ""
		})
	})
}

// markClosed records that the window closed and discards any fetch still in
// flight. It runs on the UI thread.
func (a *App) markClosed() {
	a.closed = true
	a.containersSeq++
}

// runAsync runs background work without blocking the UI thread.
func (a *App) runAsync(fn func()) {
	if a.asyncFn != nil {
		a.asyncFn(fn)
		return
	}
	go fn()
}

// post runs fn on the UI thread and asks for a new frame.
func (a *App) post(fn func()) {
	if a.postFn != nil {
		a.postFn(fn)
		a.invalidate()
		return
	}
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	fn()
}

// invalidate asks the window for a repaint without synchronizing state.
func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}
