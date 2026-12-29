// Package app is Dockhand's native user interface, built with MyGo's ui package.
package app

import (
	"context"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/sound"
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
// Every field the view reads is a signal so that, when a background fetch
// posts its result on the UI thread and sets one, the bound element updates.
// The plain fields (sequences and cancel funcs) are internal bookkeeping.
type detailState struct {
	ID   *ui.Signal[string]
	Name *ui.Signal[string]
	Tty  *ui.Signal[bool] // set once Inspect loaded; decides whether logs are multiplexed

	Inspect        *ui.Signal[container.InspectResponse]
	InspectState   *ui.Signal[LoadState]
	InspectErr     *ui.Signal[string]
	InspectErrKind *ui.Signal[docker.Kind]
	InspectSeq     int

	Logs          *ui.Signal[[]string] // at most maxLogLines, oldest first
	LogsBase      *ui.Signal[int]      // count of lines dropped from the front; Logs[i] has key LogsBase+i
	LogsState     *ui.Signal[LoadState]
	LogsErr       *ui.Signal[string]
	LogsSeq       int
	LogsTail      *ui.Signal[string] // number of lines from the end, as the daemon's tail parameter
	LogsFollow    *ui.Signal[bool]   // stream with Follow when true, fetch once when false
	LogsStreaming *ui.Signal[bool]
	logsCancel    context.CancelFunc

	// Stats and one-shot exec state while the detail page is open.
	stats statsState
	exec  execState
}

// newDetailState builds the signal fields of a fresh detail view.
func newDetailState() detailState {
	return detailState{
		ID:             ui.NewSignal(""),
		Name:           ui.NewSignal(""),
		Tty:            ui.NewSignal(false),
		Inspect:        ui.NewSignalFunc(container.InspectResponse{}, nil),
		InspectState:   ui.NewSignal(LoadIdle),
		InspectErr:     ui.NewSignal(""),
		InspectErrKind: ui.NewSignal(docker.Kind("")),
		Logs:           ui.NewSignalFunc([]string(nil), nil),
		LogsBase:       ui.NewSignal(0),
		LogsState:      ui.NewSignal(LoadIdle),
		LogsErr:        ui.NewSignal(""),
		LogsTail:       ui.NewSignal(defaultLogTail),
		LogsFollow:     ui.NewSignal(true),
		LogsStreaming:  ui.NewSignal(false),
		stats:          newStatsState(),
		exec:           newExecState(),
	}
}

// eventEntry is one row of the events view, numbered so its list key stays
// stable as newer events are prepended.
type eventEntry struct {
	num int
	ev  docker.Event
}

// createForm is the state of the Run container dialog. Its fields are signals
// so the dialog's inputs bind to them directly and so the dialog re-renders
// when a create finishes.
type createForm struct {
	Open      *ui.Signal[bool]
	Image     *ui.Signal[string]
	Name      *ui.Signal[string]
	Command   *ui.Signal[string]
	Env       *ui.Signal[string] // one KEY=value per line
	Ports     *ui.Signal[string] // one host:container mapping per line
	AutoStart *ui.Signal[bool]
	Running   *ui.Signal[bool]
	Err       *ui.Signal[string]
}

// newCreateForm builds the signal fields of a fresh Run container form.
func newCreateForm() createForm {
	return createForm{
		Open:      ui.NewSignal(false),
		Image:     ui.NewSignal(""),
		Name:      ui.NewSignal(""),
		Command:   ui.NewSignal(""),
		Env:       ui.NewSignal(""),
		Ports:     ui.NewSignal(""),
		AutoStart: ui.NewSignal(true),
		Running:   ui.NewSignal(false),
		Err:       ui.NewSignal(""),
	}
}

// App is the window's state and view.
//
// State that the view renders is held in signals, written on the UI thread
// only: background fetches publish their results through post, which hops onto
// the UI thread (Window.Update) and discards results that arrive after a newer
// request or after the window closed. Setting a signal wakes the window so the
// bound elements update; plain fields are internal bookkeeping.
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

	page *ui.Signal[Page]
	// sidebarSel is the sidebar's selected value, kept in sync with page. The
	// sidebar's items are string page values, so it needs its own string
	// signal; pageDetail ("detail") matches no item, which is what lets a click
	// on "Containers" navigate back from the detail view.
	sidebarSel *ui.Signal[string]
	confirm    *ui.Signal[*Confirm]
	notice     *ui.Signal[notice]

	// Daemon connection state.
	daemonState   *ui.Signal[DaemonState]
	daemonVersion *ui.Signal[string]
	daemonAPI     *ui.Signal[string]
	daemonErr     *ui.Signal[string]
	daemonSeq     int

	// Containers state.
	containers        *ui.Signal[[]container.Summary]
	containersState   *ui.Signal[LoadState]
	containersErr     *ui.Signal[string]
	containersErrKind *ui.Signal[docker.Kind]
	containersSeq     int
	containersBusy    bool
	containerFilter   *ui.Signal[string]
	pending           *ui.Signal[map[string]string] // container ID -> action in flight

	// Images state.
	images        *ui.Signal[[]image.Summary]
	imagesState   *ui.Signal[LoadState]
	imagesErr     *ui.Signal[string]
	imagesErrKind *ui.Signal[docker.Kind]
	imagesSeq     int
	imagesBusy    bool
	imageFilter   *ui.Signal[string]
	pendingImg    *ui.Signal[map[string]string] // image reference -> action in flight
	pruning       *ui.Signal[bool]

	// Volumes state.
	volumes        *ui.Signal[[]volume.Volume]
	volumesState   *ui.Signal[LoadState]
	volumesErr     *ui.Signal[string]
	volumesErrKind *ui.Signal[docker.Kind]
	volumesSeq     int
	volumeFilter   *ui.Signal[string]
	pendingVolumes *ui.Signal[map[string]string] // volume name -> action in flight

	// Networks state.
	networks        *ui.Signal[[]network.Summary]
	networksState   *ui.Signal[LoadState]
	networksErr     *ui.Signal[string]
	networksErrKind *ui.Signal[docker.Kind]
	networksSeq     int

	// Container detail state.
	detail    detailState
	detailGen int // monotonically increasing; invalidates in-flight detail work on reopen/close

	// Events view state.
	events          *ui.Signal[[]eventEntry] // newest first, at most maxEvents
	eventsNextID    int
	eventsState     *ui.Signal[LoadState]
	eventsErr       *ui.Signal[string]
	eventsErrKind   *ui.Signal[docker.Kind]
	eventsPaused    *ui.Signal[bool]
	eventsStreaming *ui.Signal[bool]
	eventsSeq       int
	eventsCancel    context.CancelFunc

	// Image pull state.
	pullRef       *ui.Signal[string]
	pullActiveRef *ui.Signal[string]
	pullRunning   *ui.Signal[bool]
	pullProgress  *ui.Signal[float64]
	pullStatus    *ui.Signal[[]string] // last few progress lines, oldest first
	pullErr       *ui.Signal[string]
	pullSeq       int
	pullCancel    context.CancelFunc

	// Run container dialog state.
	create    createForm
	createGen int // monotonically increasing; survives form resets so a stale create is dropped

	// Auto-refresh state.
	autoRefresh     *ui.Signal[bool]
	refreshInterval time.Duration
	refreshCancel   context.CancelFunc
	statsInterval   time.Duration
}

// New creates an App. It never returns nil.
func New(opts Options) *App {
	// CrychicUI plays synthesized cues on interactions by default.
	sound.SetEnabled(false)
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = docker.DefaultTimeout
	}
	return &App{
		engine:            opts.Engine,
		version:           opts.Version,
		icon:              opts.Icon,
		runtimeOS:         opts.RuntimeOS,
		asyncFn:           opts.Async,
		postFn:            opts.Post,
		timeout:           timeout,
		page:              ui.NewSignal(pageContainers),
		sidebarSel:        ui.NewSignal(string(pageContainers)),
		confirm:           ui.NewSignal[*Confirm](nil),
		notice:            ui.NewSignal(notice{}),
		daemonState:       ui.NewSignal(DaemonConnecting),
		daemonVersion:     ui.NewSignal(""),
		daemonAPI:         ui.NewSignal(""),
		daemonErr:         ui.NewSignal(""),
		containers:        ui.NewSignalFunc([]container.Summary(nil), nil),
		containersState:   ui.NewSignal(LoadIdle),
		containersErr:     ui.NewSignal(""),
		containersErrKind: ui.NewSignal(docker.Kind("")),
		containerFilter:   ui.NewSignal(""),
		pending:           ui.NewSignalFunc(map[string]string{}, nil),
		images:            ui.NewSignalFunc([]image.Summary(nil), nil),
		imagesState:       ui.NewSignal(LoadIdle),
		imagesErr:         ui.NewSignal(""),
		imagesErrKind:     ui.NewSignal(docker.Kind("")),
		imageFilter:       ui.NewSignal(""),
		pendingImg:        ui.NewSignalFunc(map[string]string{}, nil),
		pruning:           ui.NewSignal(false),
		volumes:           ui.NewSignalFunc([]volume.Volume(nil), nil),
		volumesState:      ui.NewSignal(LoadIdle),
		volumesErr:        ui.NewSignal(""),
		volumesErrKind:    ui.NewSignal(docker.Kind("")),
		volumeFilter:      ui.NewSignal(""),
		pendingVolumes:    ui.NewSignalFunc(map[string]string{}, nil),
		networks:          ui.NewSignalFunc([]network.Summary(nil), nil),
		networksState:     ui.NewSignal(LoadIdle),
		networksErr:       ui.NewSignal(""),
		networksErrKind:   ui.NewSignal(docker.Kind("")),
		detail:            newDetailState(),
		events:            ui.NewSignalFunc([]eventEntry(nil), nil),
		eventsState:       ui.NewSignal(LoadIdle),
		eventsErr:         ui.NewSignal(""),
		eventsErrKind:     ui.NewSignal(docker.Kind("")),
		eventsPaused:      ui.NewSignal(false),
		eventsStreaming:   ui.NewSignal(false),
		pullRef:           ui.NewSignal(""),
		pullActiveRef:     ui.NewSignal(""),
		pullRunning:       ui.NewSignal(false),
		pullProgress:      ui.NewSignal(-1.0),
		pullStatus:        ui.NewSignalFunc([]string(nil), nil),
		pullErr:           ui.NewSignal(""),
		create:            newCreateForm(),
		autoRefresh:       ui.NewSignal(true),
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
func (a *App) ContainersState() LoadState { return a.containersState.Get() }

// ContainersError returns the user-presentable error of the last failed refresh.
func (a *App) ContainersError() string { return a.containersErr.Get() }

// Containers returns the loaded containers (do not mutate the slice).
func (a *App) Containers() []container.Summary { return a.containers.Get() }

// ImageState returns where the image list is in its lifecycle.
func (a *App) ImageState() LoadState { return a.imagesState.Get() }

// ImageError returns the user-presentable error of the last failed image refresh.
func (a *App) ImageError() string { return a.imagesErr.Get() }

// Images returns the loaded images (do not mutate the slice).
func (a *App) Images() []image.Summary { return a.images.Get() }

// VolumeState returns where the volume list is in its lifecycle.
func (a *App) VolumeState() LoadState { return a.volumesState.Get() }

// VolumeError returns the user-presentable error of the last failed volume refresh.
func (a *App) VolumeError() string { return a.volumesErr.Get() }

// Volumes returns the loaded volumes (do not mutate the slice).
func (a *App) Volumes() []volume.Volume { return a.volumes.Get() }

// NetworkState returns where the network list is in its lifecycle.
func (a *App) NetworkState() LoadState { return a.networksState.Get() }

// NetworkError returns the user-presentable error of the last failed network refresh.
func (a *App) NetworkError() string { return a.networksErr.Get() }

// Networks returns the loaded networks (do not mutate the slice).
func (a *App) Networks() []network.Summary { return a.networks.Get() }

// Page returns the view currently shown.
func (a *App) Page() Page { return a.page.Get() }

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
		a.daemonState.Set(DaemonUnreachable)
		a.daemonErr.Set("Docker is not configured: no engine is available.")
		a.daemonVersion.Set("")
		a.daemonAPI.Set("")
		a.invalidate()
		return
	}
	if a.daemonState.Get() != DaemonConnected {
		a.daemonState.Set(DaemonConnecting)
	}
	a.daemonErr.Set("")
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
				a.daemonState.Set(DaemonUnreachable)
				a.daemonErr.Set(docker.UserMessage(pingErr))
				return
			}
			a.daemonState.Set(DaemonConnected)
			a.daemonAPI.Set(ping.APIVersion)
			if infoErr == nil {
				a.daemonVersion.Set(info.ServerVersion)
			}
			a.daemonErr.Set("")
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
		a.containers.Set(nil)
		a.containersState.Set(LoadError)
		a.containersErr.Set("Docker is not configured: no engine is available.")
		a.containersErrKind.Set(docker.KindUnavailable)
		a.containersBusy = false
		a.invalidate()
		return
	}
	if !quiet || a.containersState.Get() != LoadLoaded {
		a.containersState.Set(LoadLoading)
	}
	a.containersErr.Set("")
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
				a.containers.Set(nil)
				a.containersState.Set(LoadError)
				a.containersErr.Set(docker.UserMessage(err))
				a.containersErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.containers.Set(items)
			a.containersState.Set(LoadLoaded)
			a.containersErr.Set("")
			a.containersErrKind.Set(docker.Kind(""))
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
		a.images.Set(nil)
		a.imagesState.Set(LoadError)
		a.imagesErr.Set("Docker is not configured: no engine is available.")
		a.imagesBusy = false
		a.invalidate()
		return
	}
	if !quiet || a.imagesState.Get() != LoadLoaded {
		a.imagesState.Set(LoadLoading)
	}
	a.imagesErr.Set("")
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
				a.images.Set(nil)
				a.imagesState.Set(LoadError)
				a.imagesErr.Set(docker.UserMessage(err))
				a.imagesErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.images.Set(items)
			a.imagesState.Set(LoadLoaded)
			a.imagesErr.Set("")
			a.imagesErrKind.Set(docker.Kind(""))
		})
	})
}

// RefreshVolumes starts an asynchronous fetch of the daemon's volumes.
func (a *App) RefreshVolumes() {
	a.volumesSeq++
	seq := a.volumesSeq
	if a.engine == nil {
		a.volumes.Set(nil)
		a.volumesState.Set(LoadError)
		a.volumesErr.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	a.volumesState.Set(LoadLoading)
	a.volumesErr.Set("")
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
				a.volumes.Set(nil)
				a.volumesState.Set(LoadError)
				a.volumesErr.Set(docker.UserMessage(err))
				a.volumesErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.volumes.Set(items)
			a.volumesState.Set(LoadLoaded)
			a.volumesErr.Set("")
			a.volumesErrKind.Set(docker.Kind(""))
		})
	})
}

// RefreshNetworks starts an asynchronous fetch of the daemon's networks.
func (a *App) RefreshNetworks() {
	a.networksSeq++
	seq := a.networksSeq
	if a.engine == nil {
		a.networks.Set(nil)
		a.networksState.Set(LoadError)
		a.networksErr.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	a.networksState.Set(LoadLoading)
	a.networksErr.Set("")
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
				a.networks.Set(nil)
				a.networksState.Set(LoadError)
				a.networksErr.Set(docker.UserMessage(err))
				a.networksErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.networks.Set(items)
			a.networksState.Set(LoadLoaded)
			a.networksErr.Set("")
			a.networksErrKind.Set(docker.Kind(""))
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
	a.detail.exec.Running.Set(false)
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
	if a.page.Get() == pageDetail {
		a.stopDetailActivity()
	}
	if a.page.Get() == pageEvents {
		a.stopEvents()
	}
	if a.page.Get() == pageImages {
		a.stopPull()
	}
	a.page.Set(p)
	a.sidebarSel.Set(string(p))
	a.notice.Set(notice{})
	a.refreshPage(p)
}

// backToContainers closes the detail view and returns to the container list.
func (a *App) backToContainers() {
	if a.page.Get() == pageDetail {
		a.stopDetailActivity()
	}
	a.page.Set(pageContainers)
	a.sidebarSel.Set(string(pageContainers))
	a.notice.Set(notice{})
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
		a.daemonState.Set(DaemonUnreachable)
		a.daemonErr.Set(docker.UserMessage(err))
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
	a.confirm.Set(nil)
	a.create.Open.Set(false)
	a.createGen++
	a.create.Running.Set(false)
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

// post runs fn on the UI thread, where it may write signals.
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

// invalidate asks the window for a repaint. With the signal engine, state
// changes wake the window on their own; this remains as a repaint hint for
// the few paths that touch plain fields.
func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

// updateMap applies fn to a copy of the map a signal holds and sets it back,
// so mutating the stored map in place never races with the UI thread.
func updateMap[K comparable, V any](s *ui.Signal[map[K]V], fn func(map[K]V)) {
	s.Update(func(m map[K]V) map[K]V {
		next := make(map[K]V, len(m)+1)
		for k, v := range m {
			next[k] = v
		}
		fn(next)
		return next
	})
}
