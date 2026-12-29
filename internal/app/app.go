// Package app is Dockhand's native user interface, built with MyGo's ui package.
package app

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"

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

// DaemonState is the connection state shown in the status bar.
type DaemonState int

const (
	// DaemonConnecting means the daemon has not answered yet.
	DaemonConnecting DaemonState = iota
	// DaemonConnected means Ping and Info succeeded.
	DaemonConnected
	// DaemonUnreachable means the daemon could not be reached.
	DaemonUnreachable
)

// Page identifies the view shown in the main pane.
type Page string

const (
	pageContainers Page = "containers"
	pageDetail     Page = "detail" // one container: inspect summary and logs
	pageImages     Page = "images"
	pageVolumes    Page = "volumes"
	pageNetworks   Page = "networks"
	pageEvents     Page = "events"
)

// Options configures New.
type Options struct {
	// Engine is the Docker engine the app talks to. Nil is allowed: refreshes
	// then fail with a user-presentable error instead of panicking.
	Engine docker.Engine
	// Version is shown in the status bar.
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

// Confirm is a pending confirmation alert.
type Confirm struct {
	Title       string
	Body        string
	Buttons     []string
	Destructive bool
	OnConfirm   func()
}

// notice is the outcome banner of the last action.
type notice struct {
	text string
	err  bool
}

// detailState is the container detail view: inspect summary and log stream.
type detailState struct {
	ID   string
	Name string // display name, no leading slash
	Tty  bool   // set once Inspect loaded; decides whether logs are multiplexed

	Inspect        container.InspectResponse
	InspectState   LoadState
	InspectErr     string
	InspectErrKind docker.Kind
	InspectSeq     int

	Logs          []string // at most maxLogLines, oldest first
	LogsBase      int      // count of lines dropped from the front; Logs[i] has key LogsBase+i
	LogsState     LoadState
	LogsErr       string
	LogsSeq       int
	LogsTail      string // number of lines from the end, as the daemon's tail parameter
	LogsFollow    bool   // stream with Follow when true, fetch once when false
	LogsStreaming bool
	LogsList      ui.ListState
	logsCancel    context.CancelFunc

	// Stats and one-shot exec state while the detail page is open.
	stats statsState
	exec  execState
}

// eventEntry is one row of the events view, numbered so its list key stays
// stable as newer events are prepended.
type eventEntry struct {
	num int
	ev  docker.Event
}

// createForm is the state of the Run container dialog.
type createForm struct {
	Open      bool
	Image     string
	Name      string
	Command   string
	Env       string // one KEY=value per line
	Ports     string // one host:container mapping per line
	AutoStart bool
	Running   bool
	Err       string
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

	page    Page
	confirm *Confirm
	notice  notice

	// Daemon connection state.
	daemonState   DaemonState
	daemonVersion string
	daemonAPI     string
	daemonErr     string
	daemonSeq     int

	// Containers state.
	containers        []container.Summary
	containersState   LoadState
	containersErr     string
	containersErrKind docker.Kind
	containersSeq     int
	containersBusy    bool
	containerFilter   string
	containerList     ui.ListState
	pending           map[string]string // container ID -> action in flight

	// Images state.
	images        []image.Summary
	imagesState   LoadState
	imagesErr     string
	imagesErrKind docker.Kind
	imagesSeq     int
	imagesBusy    bool
	imageFilter   string
	imageList     ui.ListState
	pendingImg    map[string]string // image reference -> action in flight
	pruning       bool

	// Volumes state.
	volumes        []volume.Volume
	volumesState   LoadState
	volumesErr     string
	volumesErrKind docker.Kind
	volumesSeq     int
	volumeFilter   string
	volumeList     ui.ListState
	pendingVolumes map[string]string // volume name -> action in flight

	// Networks state.
	networks        []network.Summary
	networksState   LoadState
	networksErr     string
	networksErrKind docker.Kind
	networksSeq     int
	networkList     ui.ListState

	// Container detail state.
	detail    detailState
	detailGen int // monotonically increasing; invalidates in-flight detail work on reopen/close

	// Events view state.
	events          []eventEntry // newest first, at most maxEvents
	eventsNextID    int
	eventsState     LoadState
	eventsErr       string
	eventsErrKind   docker.Kind
	eventsPaused    bool
	eventsStreaming bool
	eventsSeq       int
	eventsCancel    context.CancelFunc
	eventsList      ui.ListState

	// Image pull state.
	pullRef       string
	pullActiveRef string
	pullRunning   bool
	pullProgress  float64
	pullStatus    []string // last few progress lines, oldest first
	pullErr       string
	pullSeq       int
	pullCancel    context.CancelFunc

	// Run container dialog state.
	create    createForm
	createGen int // monotonically increasing; survives form resets so a stale create is dropped

	// Auto-refresh state.
	autoRefresh     bool
	refreshInterval time.Duration
	refreshCancel   context.CancelFunc
	statsInterval   time.Duration
}

// New creates an App. It never returns nil.
func New(opts Options) *App {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = docker.DefaultTimeout
	}
	return &App{
		engine:         opts.Engine,
		version:        opts.Version,
		icon:           opts.Icon,
		runtimeOS:      opts.RuntimeOS,
		asyncFn:        opts.Async,
		postFn:         opts.Post,
		timeout:        timeout,
		page:           pageContainers,
		autoRefresh:    true,
		pending:        map[string]string{},
		pendingImg:     map[string]string{},
		pendingVolumes: map[string]string{},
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

// ImageState returns where the image list is in its lifecycle.
func (a *App) ImageState() LoadState { return a.imagesState }

// ImageError returns the user-presentable error of the last failed image refresh.
func (a *App) ImageError() string { return a.imagesErr }

// Images returns the loaded images (do not mutate the slice).
func (a *App) Images() []image.Summary { return a.images }

// VolumeState returns where the volume list is in its lifecycle.
func (a *App) VolumeState() LoadState { return a.volumesState }

// VolumeError returns the user-presentable error of the last failed volume refresh.
func (a *App) VolumeError() string { return a.volumesErr }

// Volumes returns the loaded volumes (do not mutate the slice).
func (a *App) Volumes() []volume.Volume { return a.volumes }

// NetworkState returns where the network list is in its lifecycle.
func (a *App) NetworkState() LoadState { return a.networksState }

// NetworkError returns the user-presentable error of the last failed network refresh.
func (a *App) NetworkError() string { return a.networksErr }

// Networks returns the loaded networks (do not mutate the slice).
func (a *App) Networks() []network.Summary { return a.networks }

// Page returns the view currently shown.
func (a *App) Page() Page { return a.page }

// OpenWindow opens the main window and starts loading the daemon status and
// the container list. Call it from mygo.App.WhenReady on the UI thread.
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
	a.RefreshStatus()
	a.RefreshContainers()
	a.startAutoRefresh()
}

// RefreshStatus pings the daemon and reads its version in the background.
func (a *App) RefreshStatus() {
	a.daemonSeq++
	seq := a.daemonSeq
	if a.engine == nil {
		a.daemonState = DaemonUnreachable
		a.daemonErr = "Docker is not configured: no engine is available."
		a.daemonVersion, a.daemonAPI = "", ""
		a.invalidate()
		return
	}
	if a.daemonState != DaemonConnected {
		a.daemonState = DaemonConnecting
	}
	a.daemonErr = ""
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		ping, pingErr := engine.Ping(ctx)
		var info system.Info
		var infoErr error
		if pingErr == nil {
			info, infoErr = engine.Info(ctx)
		}
		a.post(func() {
			if a.closed || seq != a.daemonSeq {
				return
			}
			if pingErr != nil {
				a.daemonState = DaemonUnreachable
				a.daemonErr = docker.UserMessage(pingErr)
				return
			}
			a.daemonState = DaemonConnected
			a.daemonAPI = ping.APIVersion
			if infoErr == nil {
				a.daemonVersion = info.ServerVersion
			}
			a.daemonErr = ""
		})
	})
}

// RefreshContainers starts an asynchronous fetch of all containers and
// returns immediately. Only the newest request's result is applied.
func (a *App) RefreshContainers() { a.refreshContainers(false) }

// refreshContainers fetches the container list. A quiet refresh (the
// auto-refresh ticker) keeps the loaded table on screen instead of flashing
// the loading state, and is skipped while a request is already in flight so a
// slow daemon cannot lose every response to the next tick.
func (a *App) refreshContainers(quiet bool) {
	if quiet && a.containersBusy {
		return
	}
	a.containersSeq++
	seq := a.containersSeq
	if a.engine == nil {
		a.containers = nil
		a.containersState = LoadError
		a.containersErr = "Docker is not configured: no engine is available."
		a.containersErrKind = docker.KindUnavailable
		a.containersBusy = false
		a.invalidate()
		return
	}
	if !quiet || a.containersState != LoadLoaded {
		a.containersState = LoadLoading
	}
	a.containersErr = ""
	a.containersBusy = true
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
			a.containersBusy = false
			if err != nil {
				a.containers = nil
				a.containersState = LoadError
				a.containersErr = docker.UserMessage(err)
				a.containersErrKind = docker.KindOf(err)
				a.noteDaemonError(err)
				return
			}
			a.containers = items
			a.containersState = LoadLoaded
			a.containersErr = ""
			a.containersErrKind = ""
		})
	})
}

// RefreshImages starts an asynchronous fetch of the daemon's images.
func (a *App) RefreshImages() { a.refreshImages(false) }

// refreshImages fetches the image list; a quiet refresh keeps the loaded
// table on screen while the new data is in flight, and is skipped while a
// request is already in flight.
func (a *App) refreshImages(quiet bool) {
	if quiet && a.imagesBusy {
		return
	}
	a.imagesSeq++
	seq := a.imagesSeq
	if a.engine == nil {
		a.images = nil
		a.imagesState = LoadError
		a.imagesErr = "Docker is not configured: no engine is available."
		a.imagesBusy = false
		a.invalidate()
		return
	}
	if !quiet || a.imagesState != LoadLoaded {
		a.imagesState = LoadLoading
	}
	a.imagesErr = ""
	a.imagesBusy = true
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		items, err := engine.ListImages(ctx, false)
		a.post(func() {
			if a.closed || seq != a.imagesSeq {
				return
			}
			a.imagesBusy = false
			if err != nil {
				a.images = nil
				a.imagesState = LoadError
				a.imagesErr = docker.UserMessage(err)
				a.imagesErrKind = docker.KindOf(err)
				a.noteDaemonError(err)
				return
			}
			a.images = items
			a.imagesState = LoadLoaded
			a.imagesErr = ""
			a.imagesErrKind = ""
		})
	})
}

// RefreshVolumes starts an asynchronous fetch of the daemon's volumes.
func (a *App) RefreshVolumes() {
	a.volumesSeq++
	seq := a.volumesSeq
	if a.engine == nil {
		a.volumes = nil
		a.volumesState = LoadError
		a.volumesErr = "Docker is not configured: no engine is available."
		a.invalidate()
		return
	}
	a.volumesState = LoadLoading
	a.volumesErr = ""
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		items, err := engine.ListVolumes(ctx)
		a.post(func() {
			if a.closed || seq != a.volumesSeq {
				return
			}
			if err != nil {
				a.volumes = nil
				a.volumesState = LoadError
				a.volumesErr = docker.UserMessage(err)
				a.volumesErrKind = docker.KindOf(err)
				a.noteDaemonError(err)
				return
			}
			a.volumes = items
			a.volumesState = LoadLoaded
			a.volumesErr = ""
			a.volumesErrKind = ""
		})
	})
}

// RefreshNetworks starts an asynchronous fetch of the daemon's networks.
func (a *App) RefreshNetworks() {
	a.networksSeq++
	seq := a.networksSeq
	if a.engine == nil {
		a.networks = nil
		a.networksState = LoadError
		a.networksErr = "Docker is not configured: no engine is available."
		a.invalidate()
		return
	}
	a.networksState = LoadLoading
	a.networksErr = ""
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		items, err := engine.ListNetworks(ctx)
		a.post(func() {
			if a.closed || seq != a.networksSeq {
				return
			}
			if err != nil {
				a.networks = nil
				a.networksState = LoadError
				a.networksErr = docker.UserMessage(err)
				a.networksErrKind = docker.KindOf(err)
				a.noteDaemonError(err)
				return
			}
			a.networks = items
			a.networksState = LoadLoaded
			a.networksErr = ""
			a.networksErrKind = ""
		})
	})
}

// refreshPage loads the data of the page shown, if it is not loaded yet.
func (a *App) refreshPage(p Page) {
	switch p {
	case pageContainers:
		a.RefreshContainers()
	case pageImages:
		a.RefreshImages()
	case pageVolumes:
		a.RefreshVolumes()
	case pageNetworks:
		a.RefreshNetworks()
	case pageEvents:
		a.startEvents()
	}
}

// stopExec cancels any one-shot exec still in flight and discards its result.
func (a *App) stopExec() {
	if a.detail.exec.cancel != nil {
		a.detail.exec.cancel()
		a.detail.exec.cancel = nil
	}
	a.detail.exec.Seq++
	a.detail.exec.Running = false
}

// stopDetailActivity cancels the streams and pending work tied to the open
// container detail view: the log stream, the stats poller and any running
// exec. It runs on the UI thread.
func (a *App) stopDetailActivity() {
	a.detailGen++
	a.stopLogs()
	a.stopStatsPoll()
	a.stopExec()
	a.detail.LogsSeq++
	a.detail.InspectSeq++
}

// navigate switches the main pane to p and refreshes its data.
func (a *App) navigate(p Page) {
	switch p {
	case pageContainers, pageImages, pageVolumes, pageNetworks, pageEvents:
	default:
		return
	}
	if a.page == pageDetail {
		a.stopDetailActivity()
	}
	if a.page == pageEvents {
		a.stopEvents()
	}
	if a.page == pageImages {
		a.stopPull()
	}
	a.page = p
	a.notice = notice{}
	a.refreshPage(p)
}

// backToContainers closes the detail view and returns to the container list.
func (a *App) backToContainers() {
	if a.page == pageDetail {
		a.stopDetailActivity()
	}
	a.page = pageContainers
	a.notice = notice{}
	a.RefreshContainers()
}

// retry returns a Retry callback that pings the daemon again and reloads
// the given page.
func (a *App) retry(p Page) func() {
	return func() {
		a.RefreshStatus()
		a.refreshPage(p)
	}
}

// noteDaemonError marks the daemon unreachable when err says so.
func (a *App) noteDaemonError(err error) {
	if docker.KindOf(err) == docker.KindUnavailable {
		a.daemonState = DaemonUnreachable
		a.daemonErr = docker.UserMessage(err)
	}
}

// markClosed records that the window closed and discards any fetch still in
// flight. It runs on the UI thread.
func (a *App) markClosed() {
	a.closed = true
	a.containersSeq++
	a.containersBusy = false
	a.imagesSeq++
	a.imagesBusy = false
	a.volumesSeq++
	a.networksSeq++
	a.daemonSeq++
	a.detailGen++
	a.detail.InspectSeq++
	a.detail.LogsSeq++
	a.stopExec()
	a.confirm = nil
	a.create.Open = false
	a.createGen++
	a.create.Running = false
	a.stopLogs()
	a.stopStatsPoll()
	a.stopEvents()
	a.stopAutoRefresh()
	a.stopPull()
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
