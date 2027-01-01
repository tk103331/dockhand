// Package app is Dockhand's native user interface, built with MyGo's ui package.
package app

import (
	"context"
	"sync"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/sound"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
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
	pageContainers    Page = "containers"
	pageCompose       Page = "compose"
	pageComposeDetail Page = "compose_detail"
	pageDetail        Page = "detail"
	pageImages        Page = "images"
	pageImageDetail   Page = "image_detail"
	pageVolumes       Page = "volumes"
	pageVolumeDetail  Page = "volume_detail"
	pageBuilds        Page = "builds"
	pageNetworks      Page = "networks"
	pageNetworkDetail Page = "network_detail"
	pageEvents        Page = "events"
	pageStorage       Page = "storage"
)

// Options configures New.
type Options struct {
	// Engine is the Docker engine the app talks to. Nil is allowed: refreshes
	// then fail with a user-presentable error instead of panicking.
	Engine docker.Engine
	// Version is shown in the status bar.
	Version string
	// CheckForUpdates opens the updater when the title-bar indicator is clicked.
	CheckForUpdates func()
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
	// Optional platform hooks (default to MyGo / docker package functions).
	OpenExternal      func(string) error
	SaveDialog        func(mygo.SaveDialogOptions) (string, error)
	OpenDialog        func(mygo.OpenDialogOptions) ([]string, error)
	NewEngine         func(host string) docker.Engine
	DiscoverEndpoints func() []docker.EndpointOption
	// SettingsPath persists theme, language, auto-refresh, and daemon host.
	// Empty disables disk persistence (the default in tests).
	SettingsPath string
}

// Confirm is a pending confirmation alert.
type Confirm struct {
	Title       string
	Body        string
	Buttons     []string
	Destructive bool
	DaemonWide  bool // Docker applies this operation independently of the visible rows.
	OnConfirm   func()
}

// notice is the outcome banner of the last action.
type notice struct {
	details string
	text    string
	err     bool
}

// detailState holds the open container and its tab state.
// Every field the view reads is a signal so that, when a background fetch
// posts its result on the UI thread and sets one, the bound element updates.
// The plain fields (sequences and cancel funcs) are internal bookkeeping.
type detailState struct {
	Tab  *ui.Signal[string]
	ID   *ui.Signal[string]
	Name *ui.Signal[string]
	Tty  *ui.Signal[bool] // set once Inspect loaded; decides whether logs are multiplexed

	Inspect        *ui.Signal[container.InspectResponse]
	InspectState   *ui.Signal[LoadState]
	InspectErr     *ui.Signal[string]
	InspectErrKind *ui.Signal[docker.Kind]
	InspectSeq     int

	Logs           *ui.Signal[[]string] // at most maxLogLines, oldest first
	LogsBase       *ui.Signal[int]      // count of lines dropped from the front; Logs[i] has key LogsBase+i
	LogsState      *ui.Signal[LoadState]
	LogsErr        *ui.Signal[string]
	LogsSeq        int
	LogsTail       *ui.Signal[string] // number of lines from the end, as the daemon's tail parameter
	LogsFollow     *ui.Signal[bool]   // stream with Follow when true, fetch once when false
	LogsStreaming  *ui.Signal[bool]
	LogsFilter     *ui.Signal[string] // substring filter on displayed log lines
	LogsLevel      *ui.Signal[string] // "All", "Error", "Warn", "Info"
	LogsStream     *ui.Signal[string] // "All", "stdout", "stderr"
	LogsTimestamps *ui.Signal[bool]   // whether to request daemon timestamps
	LogsWrap       *ui.Signal[bool]   // whether long log lines wrap instead of truncating
	logsCancel     context.CancelFunc

	ShowRawJSON *ui.Signal[bool]

	Top      *ui.Signal[docker.ContainerTopResult]
	TopState *ui.Signal[LoadState]
	TopErr   *ui.Signal[string]
	TopSeq   int

	Diff      *ui.Signal[[]container.FilesystemChange]
	DiffState *ui.Signal[LoadState]
	DiffErr   *ui.Signal[string]
	DiffSeq   int

	stats statsState
	shell terminalState
	files filesState
}

// newDetailState builds the signal fields of a fresh detail view.
func newDetailState() detailState {
	return detailState{
		Tab:            ui.NewSignal(tabOverview),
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
		LogsFilter:     ui.NewSignal(""),
		LogsLevel:      ui.NewSignal(logLevelAll),
		LogsStream:     ui.NewSignal(logStreamAll),
		LogsTimestamps: ui.NewSignal(false),
		LogsWrap:       ui.NewSignal(false),
		ShowRawJSON:    ui.NewSignal(false),
		Top:            ui.NewSignalFunc(docker.ContainerTopResult{}, nil),
		TopState:       ui.NewSignal(LoadIdle),
		TopErr:         ui.NewSignal(""),
		Diff:           ui.NewSignalFunc([]container.FilesystemChange(nil), nil),
		DiffState:      ui.NewSignal(LoadIdle),
		DiffErr:        ui.NewSignal(""),
		stats:          newStatsState(),
		shell:          newTerminalState(),
		files:          newFilesState(),
	}
}

// eventEntry is one row of the events view, numbered so its list key stays
// stable as newer events are prepended.
type eventEntry struct {
	num int
	ev  docker.Event
}

type envRow struct {
	ID    int
	Key   *ui.Signal[string]
	Value *ui.Signal[string]
}

type portRow struct {
	ID        int
	Host      *ui.Signal[string]
	Container *ui.Signal[string]
	Protocol  *ui.Signal[string] // "tcp", "udp", "sctp"
}

type volumeRow struct {
	ID     int
	Source *ui.Signal[string]
	Target *ui.Signal[string]
	Mode   *ui.Signal[string] // "rw", "ro"
}

// createForm is the state of the Run container dialog. Its fields are signals
// so the dialog's inputs bind to them directly and so the dialog re-renders
// when a create finishes.
type createForm struct {
	Open          *ui.Signal[bool]
	Image         *ui.Signal[string]
	LocalOpen     *ui.Signal[bool]
	HubOpen       *ui.Signal[bool]
	HubQuery      *ui.Signal[string]
	HubResults    *ui.Signal[[]registry.SearchResult]
	HubState      *ui.Signal[LoadState]
	HubErr        *ui.Signal[string]
	HubSeq        int
	Name          *ui.Signal[string]
	Command       *ui.Signal[string]
	WorkingDir    *ui.Signal[string]
	Env           *ui.Signal[string] // raw mode: one KEY=value per line
	EnvRows       *ui.Signal[[]envRow]
	EnvRaw        *ui.Signal[bool]
	Ports         *ui.Signal[string] // raw mode: one host:container mapping per line
	PortRows      *ui.Signal[[]portRow]
	PortsRaw      *ui.Signal[bool]
	Volumes       *ui.Signal[string] // raw mode: one host:container[:ro] mapping per line
	VolumeRows    *ui.Signal[[]volumeRow]
	VolumesRaw    *ui.Signal[bool]
	NextRowID     int
	RestartPolicy *ui.Signal[string] // "no", "unless-stopped", "always", "on-failure"
	AutoStart     *ui.Signal[bool]
	Running       *ui.Signal[bool]
	Err           *ui.Signal[string]
}

// newCreateForm builds the signal fields of a fresh Run container form.
func newCreateForm() createForm {
	return createForm{
		Open:          ui.NewSignal(false),
		Image:         ui.NewSignal(""),
		LocalOpen:     ui.NewSignal(false),
		HubOpen:       ui.NewSignal(false),
		HubQuery:      ui.NewSignal(""),
		HubResults:    ui.NewSignalFunc([]registry.SearchResult(nil), nil),
		HubState:      ui.NewSignal(LoadIdle),
		HubErr:        ui.NewSignal(""),
		Name:          ui.NewSignal(""),
		Command:       ui.NewSignal(""),
		WorkingDir:    ui.NewSignal(""),
		Env:           ui.NewSignal(""),
		EnvRows:       ui.NewSignalFunc([]envRow(nil), nil),
		EnvRaw:        ui.NewSignal(false),
		Ports:         ui.NewSignal(""),
		PortRows:      ui.NewSignalFunc([]portRow(nil), nil),
		PortsRaw:      ui.NewSignal(false),
		Volumes:       ui.NewSignal(""),
		VolumeRows:    ui.NewSignalFunc([]volumeRow(nil), nil),
		VolumesRaw:    ui.NewSignal(false),
		RestartPolicy: ui.NewSignal("no"),
		AutoStart:     ui.NewSignal(true),
		Running:       ui.NewSignal(false),
		Err:           ui.NewSignal(""),
	}
}

// renameForm is the state of the Rename container modal.
type renameForm struct {
	Open        *ui.Signal[bool]
	ContainerID *ui.Signal[string]
	CurrentName *ui.Signal[string]
	NewName     *ui.Signal[string]
	Running     *ui.Signal[bool]
	Err         *ui.Signal[string]
}

func newRenameForm() renameForm {
	return renameForm{
		Open:        ui.NewSignal(false),
		ContainerID: ui.NewSignal(""),
		CurrentName: ui.NewSignal(""),
		NewName:     ui.NewSignal(""),
		Running:     ui.NewSignal(false),
		Err:         ui.NewSignal(""),
	}
}

// volumeCreateForm is the state of the Create volume modal.
type volumeCreateForm struct {
	Open    *ui.Signal[bool]
	Name    *ui.Signal[string]
	Driver  *ui.Signal[string]
	Running *ui.Signal[bool]
	Err     *ui.Signal[string]
}

func newVolumeCreateForm() volumeCreateForm {
	return volumeCreateForm{
		Open:    ui.NewSignal(false),
		Name:    ui.NewSignal(""),
		Driver:  ui.NewSignal("local"),
		Running: ui.NewSignal(false),
		Err:     ui.NewSignal(""),
	}
}

// networkCreateForm is the state of the Create network modal.
type networkCreateForm struct {
	Open     *ui.Signal[bool]
	Name     *ui.Signal[string]
	Driver   *ui.Signal[string]
	Internal *ui.Signal[bool]
	Running  *ui.Signal[bool]
	Err      *ui.Signal[string]
}

func newNetworkCreateForm() networkCreateForm {
	return networkCreateForm{
		Open:     ui.NewSignal(false),
		Name:     ui.NewSignal(""),
		Driver:   ui.NewSignal("bridge"),
		Internal: ui.NewSignal(false),
		Running:  ui.NewSignal(false),
		Err:      ui.NewSignal(""),
	}
}

// imageDetailState holds the open image detail view state.
type imageDetailState struct {
	Tab     *ui.Signal[string]
	Ref     *ui.Signal[string]
	ID      *ui.Signal[string]
	Inspect *ui.Signal[image.InspectResponse]
	History *ui.Signal[[]image.HistoryResponseItem]
	State   *ui.Signal[LoadState]
	Err     *ui.Signal[string]
	ErrKind *ui.Signal[docker.Kind]
	Seq     int
	files   resourceFilesState
}

func newImageDetailState() imageDetailState {
	return imageDetailState{
		Tab:     ui.NewSignal("Info"),
		Ref:     ui.NewSignal(""),
		ID:      ui.NewSignal(""),
		Inspect: ui.NewSignalFunc(image.InspectResponse{}, nil),
		History: ui.NewSignalFunc([]image.HistoryResponseItem(nil), nil),
		State:   ui.NewSignal(LoadIdle),
		Err:     ui.NewSignal(""),
		ErrKind: ui.NewSignal(docker.Kind("")),
		files:   newResourceFilesState(),
	}
}

// volumeDetailState holds the open volume detail view state.
type volumeDetailState struct {
	Tab    *ui.Signal[string]
	Name   *ui.Signal[string]
	Volume *ui.Signal[volume.Volume]
	files  resourceFilesState
}

func newVolumeDetailState() volumeDetailState {
	return volumeDetailState{
		Tab:    ui.NewSignal(volTabInfo),
		Name:   ui.NewSignal(""),
		Volume: ui.NewSignalFunc(volume.Volume{}, nil),
		files:  newResourceFilesState(),
	}
}

// networkDetailState holds the open network detail view state.
type networkDetailState struct {
	ID      *ui.Signal[string]
	Name    *ui.Signal[string]
	Inspect *ui.Signal[network.Inspect]
	State   *ui.Signal[LoadState]
	Err     *ui.Signal[string]
	ErrKind *ui.Signal[docker.Kind]
	Seq     int
}

func newNetworkDetailState() networkDetailState {
	return networkDetailState{
		ID:      ui.NewSignal(""),
		Name:    ui.NewSignal(""),
		Inspect: ui.NewSignalFunc(network.Inspect{}, nil),
		State:   ui.NewSignal(LoadIdle),
		Err:     ui.NewSignal(""),
		ErrKind: ui.NewSignal(docker.Kind("")),
	}
}

// endpointForm is the state of the Docker daemon / context switcher modal.
type endpointForm struct {
	Open       *ui.Signal[bool]
	Options    *ui.Signal[[]docker.EndpointOption]
	CustomHost *ui.Signal[string]
	Err        *ui.Signal[string]
}

func newEndpointForm() endpointForm {
	return endpointForm{
		Open:       ui.NewSignal(false),
		Options:    ui.NewSignalFunc([]docker.EndpointOption(nil), nil),
		CustomHost: ui.NewSignal(""),
		Err:        ui.NewSignal(""),
	}
}

// commitForm is the state of the Commit container to image modal.
type commitForm struct {
	Open        *ui.Signal[bool]
	ContainerID *ui.Signal[string]
	Ref         *ui.Signal[string]
	Comment     *ui.Signal[string]
	Running     *ui.Signal[bool]
	Err         *ui.Signal[string]
}

func newCommitForm() commitForm {
	return commitForm{
		Open:        ui.NewSignal(false),
		ContainerID: ui.NewSignal(""),
		Ref:         ui.NewSignal(""),
		Comment:     ui.NewSignal(""),
		Running:     ui.NewSignal(false),
		Err:         ui.NewSignal(""),
	}
}

// updateForm is the state of the Update container resource limits modal.
type updateForm struct {
	Open          *ui.Signal[bool]
	ContainerID   *ui.Signal[string]
	MemoryMB      *ui.Signal[string] // integer MiB, optional
	CPUs          *ui.Signal[string] // decimal CPUs (e.g. 1.5), optional
	RestartPolicy *ui.Signal[string] // "no", "unless-stopped", "always", "on-failure"
	Running       *ui.Signal[bool]
	Err           *ui.Signal[string]
}

func newUpdateForm() updateForm {
	return updateForm{
		Open:          ui.NewSignal(false),
		ContainerID:   ui.NewSignal(""),
		MemoryMB:      ui.NewSignal(""),
		CPUs:          ui.NewSignal(""),
		RestartPolicy: ui.NewSignal("no"),
		Running:       ui.NewSignal(false),
		Err:           ui.NewSignal(""),
	}
}

// imageTagForm is the state of the Tag image modal.
type imageTagForm struct {
	Open    *ui.Signal[bool]
	Source  *ui.Signal[string]
	Target  *ui.Signal[string]
	Running *ui.Signal[bool]
	Err     *ui.Signal[string]
}

func newImageTagForm() imageTagForm {
	return imageTagForm{
		Open:    ui.NewSignal(false),
		Source:  ui.NewSignal(""),
		Target:  ui.NewSignal(""),
		Running: ui.NewSignal(false),
		Err:     ui.NewSignal(""),
	}
}

// hubSearchState holds Docker Hub image search results on the Images page.
type hubSearchState struct {
	Open    *ui.Signal[bool]
	Query   *ui.Signal[string]
	Results *ui.Signal[[]registry.SearchResult]
	State   *ui.Signal[LoadState]
	Err     *ui.Signal[string]
	Seq     int
}

func newHubSearchState() hubSearchState {
	return hubSearchState{
		Open:    ui.NewSignal(false),
		Query:   ui.NewSignal(""),
		Results: ui.NewSignalFunc([]registry.SearchResult(nil), nil),
		State:   ui.NewSignal(LoadIdle),
		Err:     ui.NewSignal(""),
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
	engine           docker.Engine
	daemonCtx        context.Context
	cancelDaemon     context.CancelFunc
	version          string
	availableUpdate  *ui.Signal[string]
	checkForUpdates  func()
	icon             []byte
	logoBitmap       *ui.Bitmap
	runtimeOS        string
	asyncFn          func(func())
	postFn           func(func())
	openExternalFn   func(string) error
	saveDialogFn     func(mygo.SaveDialogOptions) (string, error)
	openDialogFn     func(mygo.OpenDialogOptions) ([]string, error)
	newEngineFn      func(string) docker.Engine
	discoverEndptsFn func() []docker.EndpointOption
	settingsPath     string
	timeout          time.Duration

	win    *mygo.Window
	tray   *mygo.Tray
	closed bool
	host   *ui.Signal[string]

	page           *ui.Signal[Page]
	detailRevision *ui.Signal[int]
	// sidebarSel tracks the top-level menu for the current page.
	sidebarSel    *ui.Signal[string]
	confirm       *ui.Signal[*Confirm]
	notice        *ui.Signal[notice]
	noticeDetails *ui.Signal[*notice]

	// Daemon connection state.
	daemonState   *ui.Signal[DaemonState]
	daemonVersion *ui.Signal[string]
	daemonAPI     *ui.Signal[string]
	daemonErr     *ui.Signal[string]
	daemonSeq     int

	// Containers state.
	containers            *ui.Signal[[]container.Summary]
	containersState       *ui.Signal[LoadState]
	containersErr         *ui.Signal[string]
	containersErrKind     *ui.Signal[docker.Kind]
	containersSeq         int
	containersBusy        bool
	containerFilter       *ui.Signal[string]
	containerStateFilter  *ui.Signal[string] // "All", "Running", "Stopped"
	hideComposeContainers *ui.Signal[bool]
	containerSort         *ui.Signal[ui.SortOrder]
	pending               *ui.Signal[map[string]string] // container ID -> action in flight
	pruningContainers     *ui.Signal[bool]
	selectedContainers    *ui.Signal[map[string]bool]
	bulkBusy              *ui.Signal[bool]
	rename                renameForm
	renameGen             int
	commit                commitForm
	commitGen             int
	update                updateForm
	updateGen             int
	endpointDlg           endpointForm

	// Compose projects state.
	composeFilter    *ui.Signal[string]
	composeCollapsed *ui.Signal[map[string]bool]
	composePending   *ui.Signal[map[string]string] // project name -> action in flight
	composeLogs      composeLogsState
	composeDetail    composeDetailState
	composeDetailGen int

	// Images state.
	images           *ui.Signal[[]image.Summary]
	imagesState      *ui.Signal[LoadState]
	imagesErr        *ui.Signal[string]
	imagesErrKind    *ui.Signal[docker.Kind]
	imagesSeq        int
	imagesBusy       bool
	imageFilter      *ui.Signal[string]
	imageUsageFilter *ui.Signal[string] // "All", "In Use", "Unused", "Dangling"
	imageSort        *ui.Signal[ui.SortOrder]
	selectedImages   *ui.Signal[map[string]bool]
	bulkImgBusy      *ui.Signal[bool]
	pendingImg       *ui.Signal[map[string]string] // image reference -> action in flight
	pruning          *ui.Signal[bool]
	imgDetail        imageDetailState
	hubSearch        hubSearchState
	imgTag           imageTagForm
	imgTagGen        int
	imgTransferBusy  *ui.Signal[bool]

	// Volumes state.
	volumes           *ui.Signal[[]volume.Volume]
	volumesState      *ui.Signal[LoadState]
	volumesErr        *ui.Signal[string]
	volumesErrKind    *ui.Signal[docker.Kind]
	volumesSeq        int
	volumeFilter      *ui.Signal[string]
	volumeUsageFilter *ui.Signal[string] // "All", "In Use", "Unused"
	volumeSort        *ui.Signal[ui.SortOrder]
	selectedVolumes   *ui.Signal[map[string]bool]
	bulkVolBusy       *ui.Signal[bool]
	pendingVolumes    *ui.Signal[map[string]string] // volume name -> action in flight
	pruningVolumes    *ui.Signal[bool]
	volCreate         volumeCreateForm
	volCreateGen      int
	volDetail         volumeDetailState

	// Builds / Build Cache state.
	builds            *ui.Signal[[]build.CacheRecord]
	buildsState       *ui.Signal[LoadState]
	buildsErr         *ui.Signal[string]
	buildsErrKind     *ui.Signal[docker.Kind]
	buildsSeq         int
	buildFilter       *ui.Signal[string]
	buildStatusFilter *ui.Signal[string] // "All", "In Use", "Unused", "Shared"
	buildSort         *ui.Signal[ui.SortOrder]
	pruningBuilds     *ui.Signal[bool]
	selectedBuildID   *ui.Signal[string]

	// Command Palette (Cmd+K).
	palette paletteState

	// Networks state.
	networks         *ui.Signal[[]network.Summary]
	networksState    *ui.Signal[LoadState]
	networksErr      *ui.Signal[string]
	networksErrKind  *ui.Signal[docker.Kind]
	networksSeq      int
	networkFilter    *ui.Signal[string]
	networkSort      *ui.Signal[ui.SortOrder]
	selectedNetworks *ui.Signal[map[string]bool]
	bulkNetBusy      *ui.Signal[bool]
	pendingNetworks  *ui.Signal[map[string]string]
	pruningNetworks  *ui.Signal[bool]
	netCreate        networkCreateForm
	netCreateGen     int
	netDetail        networkDetailState
	netConnectTarget *ui.Signal[string]
	netConnectBusy   *ui.Signal[bool]
	netConnectSeq    int

	// Storage / System state.
	systemInfo         *ui.Signal[system.Info]
	diskUsage          *ui.Signal[docker.DiskUsageSummary]
	storageState       *ui.Signal[LoadState]
	storageInfoSection *ui.Signal[string]
	storageErr         *ui.Signal[string]
	storageErrKind     *ui.Signal[docker.Kind]
	storageSeq         int
	storagePruning     *ui.Signal[bool]

	// Theme and language preferences.
	themeSource *ui.Signal[mygo.ThemeSource]
	lang        *ui.Signal[string]

	// Container detail state.
	shellWorkers sync.WaitGroup
	detail       detailState
	detailGen    int // monotonically increasing; invalidates in-flight detail work on reopen/close

	// Events view state.
	events          *ui.Signal[[]eventEntry] // newest first, at most maxEvents
	eventsNextID    int
	eventFilter     *ui.Signal[string]
	eventsState     *ui.Signal[LoadState]
	eventsErr       *ui.Signal[string]
	eventsErrKind   *ui.Signal[docker.Kind]
	eventsPaused    *ui.Signal[bool]
	eventsStreaming *ui.Signal[bool]
	eventsSeq       int
	eventsCancel    context.CancelFunc

	// Image pull state.
	pullDlgOpen   *ui.Signal[bool]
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

	// File preview split percentage (right preview pane share, 0..100).
	filePreviewPercent *ui.Signal[float32]

	listScroll map[Page]*ui.ScrollState

	// Active/highlighted table rows (persist across auto-refreshes).
	activeContainerRow *ui.Signal[string]
	activeImageRow     *ui.Signal[string]
	activeVolumeRow    *ui.Signal[string]
	activeNetworkRow   *ui.Signal[string]
	activeEventRow     *ui.Signal[int]
	activeStorageRow   *ui.Signal[string]
	activeTopRow       *ui.Signal[int]
	activeDiffRow      *ui.Signal[string]

	// Auto-refresh state.
	autoRefresh     *ui.Signal[bool]
	refreshInterval time.Duration
	refreshCancel   context.CancelFunc
	refreshTicks    int
	volumesBusy     bool
	networksBusy    bool
	buildsBusy      bool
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
	initHost := ""
	if opts.Engine != nil {
		initHost = opts.Engine.Host()
	}
	saved := LoadSettings(opts.SettingsPath)
	initTheme := parseThemeSource(saved.Theme)
	initLang := langEN
	if saved.Lang == langZH {
		initLang = langZH
	}
	initAutoRefresh := true
	if saved.AutoRefresh != nil {
		initAutoRefresh = *saved.AutoRefresh
	}
	var logoBitmap *ui.Bitmap
	if len(opts.Icon) > 0 {
		logoBitmap, _ = ui.DecodeBitmapScaled(opts.Icon, 64)
	}
	listScroll := make(map[Page]*ui.ScrollState)
	for _, page := range []Page{pageContainers, pageImages, pageVolumes, pageNetworks, pageBuilds, pageCompose} {
		listScroll[page] = ui.NewScrollState()
	}
	daemonCtx, cancelDaemon := context.WithCancel(context.Background())
	return &App{
		listScroll:            listScroll,
		daemonCtx:             daemonCtx,
		cancelDaemon:          cancelDaemon,
		engine:                opts.Engine,
		version:               opts.Version,
		availableUpdate:       ui.NewSignal(""),
		checkForUpdates:       opts.CheckForUpdates,
		icon:                  opts.Icon,
		logoBitmap:            logoBitmap,
		runtimeOS:             opts.RuntimeOS,
		asyncFn:               opts.Async,
		postFn:                opts.Post,
		openExternalFn:        opts.OpenExternal,
		saveDialogFn:          opts.SaveDialog,
		openDialogFn:          opts.OpenDialog,
		newEngineFn:           opts.NewEngine,
		discoverEndptsFn:      opts.DiscoverEndpoints,
		settingsPath:          opts.SettingsPath,
		timeout:               timeout,
		host:                  ui.NewSignal(initHost),
		page:                  ui.NewSignal(pageContainers),
		detailRevision:        ui.NewSignal(0),
		sidebarSel:            ui.NewSignal(string(pageContainers)),
		confirm:               ui.NewSignal[*Confirm](nil),
		notice:                ui.NewSignal(notice{}),
		noticeDetails:         ui.NewSignal[*notice](nil),
		daemonState:           ui.NewSignal(DaemonConnecting),
		daemonVersion:         ui.NewSignal(""),
		daemonAPI:             ui.NewSignal(""),
		daemonErr:             ui.NewSignal(""),
		containers:            ui.NewSignalFunc([]container.Summary(nil), nil),
		containersState:       ui.NewSignal(LoadIdle),
		containersErr:         ui.NewSignal(""),
		containersErrKind:     ui.NewSignal(docker.Kind("")),
		containerFilter:       ui.NewSignal(""),
		containerStateFilter:  ui.NewSignal(containerFilterAll),
		hideComposeContainers: ui.NewSignal(false),
		containerSort:         ui.NewSignal(ui.SortOrder{}),
		pending:               ui.NewSignalFunc(map[string]string{}, nil),
		pruningContainers:     ui.NewSignal(false),
		selectedContainers:    ui.NewSignalFunc(map[string]bool{}, nil),
		bulkBusy:              ui.NewSignal(false),
		rename:                newRenameForm(),
		commit:                newCommitForm(),
		update:                newUpdateForm(),
		endpointDlg:           newEndpointForm(),
		composeFilter:         ui.NewSignal(""),
		composeCollapsed:      ui.NewSignalFunc(map[string]bool{}, nil),
		composePending:        ui.NewSignalFunc(map[string]string{}, nil),
		composeLogs:           newComposeLogsState(),
		composeDetail:         newComposeDetailState(),
		images:                ui.NewSignalFunc([]image.Summary(nil), nil),
		imagesState:           ui.NewSignal(LoadIdle),
		imagesErr:             ui.NewSignal(""),
		imagesErrKind:         ui.NewSignal(docker.Kind("")),
		imageFilter:           ui.NewSignal(""),
		imageUsageFilter:      ui.NewSignal(imgFilterAll),
		imageSort:             ui.NewSignal(ui.SortOrder{}),
		selectedImages:        ui.NewSignalFunc(map[string]bool{}, nil),
		bulkImgBusy:           ui.NewSignal(false),
		pendingImg:            ui.NewSignalFunc(map[string]string{}, nil),
		pruning:               ui.NewSignal(false),
		imgDetail:             newImageDetailState(),
		hubSearch:             newHubSearchState(),
		imgTag:                newImageTagForm(),
		imgTransferBusy:       ui.NewSignal(false),
		volumes:               ui.NewSignalFunc([]volume.Volume(nil), nil),
		volumesState:          ui.NewSignal(LoadIdle),
		volumesErr:            ui.NewSignal(""),
		volumesErrKind:        ui.NewSignal(docker.Kind("")),
		volumeFilter:          ui.NewSignal(""),
		volumeUsageFilter:     ui.NewSignal(volFilterAll),
		volumeSort:            ui.NewSignal(ui.SortOrder{}),
		selectedVolumes:       ui.NewSignalFunc(map[string]bool{}, nil),
		bulkVolBusy:           ui.NewSignal(false),
		pendingVolumes:        ui.NewSignalFunc(map[string]string{}, nil),
		pruningVolumes:        ui.NewSignal(false),
		volCreate:             newVolumeCreateForm(),
		volDetail:             newVolumeDetailState(),
		builds:                ui.NewSignalFunc([]build.CacheRecord(nil), nil),
		buildsState:           ui.NewSignal(LoadIdle),
		buildsErr:             ui.NewSignal(""),
		buildsErrKind:         ui.NewSignal(docker.Kind("")),
		buildFilter:           ui.NewSignal(""),
		buildStatusFilter:     ui.NewSignal(buildFilterAll),
		buildSort:             ui.NewSignal(ui.SortOrder{}),
		pruningBuilds:         ui.NewSignal(false),
		selectedBuildID:       ui.NewSignal(""),
		palette:               newPaletteState(),
		networks:              ui.NewSignalFunc([]network.Summary(nil), nil),
		networksState:         ui.NewSignal(LoadIdle),
		networksErr:           ui.NewSignal(""),
		networksErrKind:       ui.NewSignal(docker.Kind("")),
		networkFilter:         ui.NewSignal(""),
		networkSort:           ui.NewSignal(ui.SortOrder{Column: "name"}),
		selectedNetworks:      ui.NewSignalFunc(map[string]bool{}, nil),
		bulkNetBusy:           ui.NewSignal(false),
		pendingNetworks:       ui.NewSignalFunc(map[string]string{}, nil),
		pruningNetworks:       ui.NewSignal(false),
		netCreate:             newNetworkCreateForm(),
		netDetail:             newNetworkDetailState(),
		netConnectTarget:      ui.NewSignal(""),
		netConnectBusy:        ui.NewSignal(false),
		systemInfo:            ui.NewSignalFunc(system.Info{}, nil),
		diskUsage:             ui.NewSignalFunc(docker.DiskUsageSummary{}, nil),
		storageState:          ui.NewSignal(LoadIdle),
		storageInfoSection:    ui.NewSignal(""),
		storageErr:            ui.NewSignal(""),
		storageErrKind:        ui.NewSignal(docker.Kind("")),
		storagePruning:        ui.NewSignal(false),
		themeSource:           ui.NewSignal(initTheme),
		lang:                  ui.NewSignal(initLang),
		detail:                newDetailState(),
		events:                ui.NewSignalFunc([]eventEntry(nil), nil),
		eventFilter:           ui.NewSignal(""),
		eventsState:           ui.NewSignal(LoadIdle),
		eventsErr:             ui.NewSignal(""),
		eventsErrKind:         ui.NewSignal(docker.Kind("")),
		eventsPaused:          ui.NewSignal(false),
		eventsStreaming:       ui.NewSignal(false),
		pullDlgOpen:           ui.NewSignal(false),
		pullRef:               ui.NewSignal(""),
		pullActiveRef:         ui.NewSignal(""),
		pullRunning:           ui.NewSignal(false),
		pullProgress:          ui.NewSignal(-1.0),
		pullStatus:            ui.NewSignalFunc([]string(nil), nil),
		pullErr:               ui.NewSignal(""),
		create:                newCreateForm(),
		filePreviewPercent:    ui.NewSignal(float32(40)),
		activeContainerRow:    ui.NewSignal(""),
		activeImageRow:        ui.NewSignal(""),
		activeVolumeRow:       ui.NewSignal(""),
		activeNetworkRow:      ui.NewSignal(""),
		activeEventRow:        ui.NewSignal(0),
		activeStorageRow:      ui.NewSignal(""),
		activeTopRow:          ui.NewSignal(-1),
		activeDiffRow:         ui.NewSignal(""),
		autoRefresh:           ui.NewSignal(initAutoRefresh),
	}
}

// Host returns the Docker daemon endpoint the app talks to, or "".
func (a *App) Host() string {
	if a.host != nil {
		if h := a.host.Get(); h != "" {
			return h
		}
	}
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

// titleBarHeight is the height of Dockhand's custom-drawn title bar in DIPs.
// On macOS the traffic lights center within it; on Windows the native caption
// buttons fill it; on Linux GTK centers its window controls within it.
const titleBarHeight = 40

// windowOptions returns the WindowOptions used to create the main window.
func (a *App) windowOptions() mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:          "Dockhand",
		Width:          1160,
		Height:         740,
		MinWidth:       760,
		MinHeight:      520,
		TitleBarStyle:  mygo.TitleBarHiddenInset,
		TitleBarHeight: titleBarHeight,
		StateKey:       "main",
		Content:        ui.View(a.view),
	}
}

// OpenWindow opens the main window and starts loading the daemon status and
// the container list. Call it from mygo.App.WhenReady on the UI thread.
func (a *App) OpenWindow() {
	a.win = mygo.NewWindow(a.windowOptions())
	a.win.OnClosed(a.markClosed)
	if len(a.icon) > 0 {
		if a.runtimeOS == "darwin" {
			_ = mygo.App.Dock.SetIcon(a.icon)
		} else {
			_ = a.win.SetIcon(a.icon)
		}
	}
	if src := a.themeSource.Peek(); src != mygo.ThemeSystem {
		mygo.Theme.SetSource(src)
	}
	a.setupTray()
	a.RefreshStatus()
	a.RefreshContainers()
	a.refreshSidebarCounts(true)
	a.startAutoRefresh()
}

// SetAvailableUpdate reflects the release reported by the updater on the UI thread.
func (a *App) SetAvailableUpdate(version string) {
	if !a.closed {
		a.availableUpdate.Set(version)
	}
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
				a.updateTrayMenu()
				return
			}
			a.daemonState.Set(DaemonConnected)
			a.daemonAPI.Set(ping.APIVersion)
			if infoErr == nil {
				a.daemonVersion.Set(info.ServerVersion)
				a.systemInfo.Set(info)
			}
			a.daemonErr.Set("")
			a.updateTrayMenu()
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
	if !quiet {
		a.containersState.Set(LoadLoading)
		a.containersErr.Set("")
		a.invalidate()
	}
	a.containersBusy = true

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
				if quiet && a.page.Get() != pageContainers && a.page.Get() != pageCompose && a.page.Get() != pageComposeDetail {
					return
				}
				a.containers.Set(nil)
				a.containersState.Set(LoadError)
				a.containersErr.Set(docker.UserMessage(err))
				a.containersErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.containers.Set(items)
			switch a.page.Peek() {
			case pageVolumeDetail:
				a.refreshVolumeFiles(false)
			case pageImageDetail:
				a.syncImageFiles(false)
			}
			a.containersState.Set(LoadLoaded)
			a.containersErr.Set("")
			a.containersErrKind.Set(docker.Kind(""))
			a.pruneSelection(items)
			a.updateTrayMenu()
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
	if !quiet {
		a.imagesState.Set(LoadLoading)
		a.imagesErr.Set("")
		a.invalidate()
	}
	a.imagesBusy = true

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
				if quiet && a.page.Get() != pageImages {
					return
				}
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
func (a *App) RefreshVolumes() { a.refreshVolumes(false) }

func (a *App) refreshVolumes(quiet bool) {
	if quiet && a.volumesBusy {
		return
	}
	detailName := ""
	if !quiet && a.page.Peek() == pageVolumeDetail {
		detailName = a.volDetail.Name.Peek()
	}
	a.volumesSeq++
	seq := a.volumesSeq
	if a.engine == nil {
		if quiet {
			return
		}
		a.volumes.Set(nil)
		a.volumesState.Set(LoadError)
		a.volumesErr.Set("Docker is not configured: no engine is available.")
		if detailName != "" {
			a.notice.Set(notice{text: a.tr(a.volumesErr.Peek()), err: true})
		}
		a.volumesBusy = false
		a.invalidate()
		return
	}
	if !quiet {
		a.volumesState.Set(LoadLoading)
		a.volumesErr.Set("")
		a.invalidate()
	}
	a.volumesBusy = true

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
			a.volumesBusy = false
			if err != nil {
				if quiet && a.page.Get() != pageVolumes {
					return
				}
				a.volumes.Set(nil)
				a.volumesState.Set(LoadError)
				a.volumesErr.Set(docker.UserMessage(err))
				if detailName != "" && a.page.Get() == pageVolumeDetail && a.volDetail.Name.Peek() == detailName {
					a.notice.Set(notice{text: a.tr(docker.UserMessage(err)), err: true})
				}
				a.volumesErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			items = mergeVolumeUsage(items, a.diskUsage.Peek().VolumeItems)
			a.volumes.Set(items)
			if detailName != "" && a.page.Get() == pageVolumeDetail && a.volDetail.Name.Peek() == detailName {
				a.updateVolumeDetail(items)
			}
			a.volumesState.Set(LoadLoaded)
			a.volumesErr.Set("")
			a.volumesErrKind.Set(docker.Kind(""))
		})
	})
}

// RefreshNetworks starts an asynchronous fetch of the daemon's networks.
func (a *App) RefreshNetworks() { a.refreshNetworks(false) }

func (a *App) refreshNetworks(quiet bool) {
	if quiet && a.networksBusy {
		return
	}
	a.networksSeq++
	seq := a.networksSeq
	if a.engine == nil {
		if quiet {
			return
		}
		a.networks.Set(nil)
		a.networksState.Set(LoadError)
		a.networksErr.Set("Docker is not configured: no engine is available.")
		a.networksBusy = false
		a.invalidate()
		return
	}
	if !quiet {
		a.networksState.Set(LoadLoading)
		a.networksErr.Set("")
		a.invalidate()
	}
	a.networksBusy = true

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
			a.networksBusy = false
			if err != nil {
				if quiet && a.page.Get() != pageNetworks {
					return
				}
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

// refreshPage reloads the active list or restarts the event stream.
func (a *App) refreshPage(p Page) {
	switch p {
	case pageContainers, pageCompose:
		a.RefreshContainers()
	case pageImages:
		a.RefreshImages()
	case pageVolumes:
		a.RefreshVolumes()
	case pageBuilds:
		a.RefreshBuilds()
	case pageNetworks:
		a.RefreshNetworks()
	case pageEvents:
		a.startEvents()
	case pageStorage:
		a.RefreshStorage()
	}
}

// stopDetailActivity cancels the streams and pending work tied to the open
// container detail view: the log stream, the stats poller and any running
// exec. It runs on the UI thread.
func (a *App) stopDetailActivity() {
	a.detailGen++
	a.stopLogs()
	a.stopStatsPoll()
	a.stopTerminal()
	a.stopFiles()
	a.detail.LogsSeq++
	a.detail.InspectSeq++
	a.detail.TopSeq++
	a.detail.DiffSeq++
}

// Direct links and Quick Jump must release the same resources as sidebar navigation.
func (a *App) leavePage() {
	switch a.page.Get() {
	case pageDetail:
		a.stopDetailActivity()
	case pageCompose:
		a.closeComposeLogs()
	case pageComposeDetail:
		a.stopComposeDetailActivity()
	case pageImages:
		a.stopPull()
	case pageImageDetail:
		a.imgDetail.Seq++
		a.imgDetail.files.stop()
	case pageVolumeDetail:
		a.volDetail.files.stop()
	case pageNetworkDetail:
		a.netDetail.Seq++
	case pageEvents:
		a.stopEvents()
	}
}

// setPage keeps sidebar selection on the parent menu when showing a detail.
func (a *App) setPage(page Page) {
	a.page.Set(page)
	menu := page
	switch page {
	case pageDetail:
		menu = pageContainers
	case pageComposeDetail:
		menu = pageCompose
	case pageImageDetail:
		menu = pageImages
	case pageVolumeDetail:
		menu = pageVolumes
	case pageNetworkDetail:
		menu = pageNetworks
	}
	a.sidebarSel.Set(string(menu))
}

// navigate switches the main pane to p and refreshes its data.
func (a *App) navigate(p Page) {
	switch p {
	case pageContainers, pageCompose, pageImages, pageVolumes, pageBuilds, pageNetworks, pageEvents, pageStorage:
	default:
		return
	}
	a.leavePage()
	a.setPage(p)
	a.notice.Set(notice{})
	a.refreshPage(p)
}

// backToContainers closes the detail view and returns to the container list.
func (a *App) backToContainers() {
	if a.page.Get() == pageDetail {
		a.stopDetailActivity()
	}
	a.setPage(pageContainers)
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
	a.cancelDaemon()
	a.containersSeq++
	a.containersBusy = false
	a.imagesSeq++
	a.imagesBusy = false
	a.volumesSeq++
	a.volumesBusy = false
	a.networksSeq++
	a.networksBusy = false
	a.daemonSeq++
	a.storageSeq++
	a.buildsSeq++
	a.buildsBusy = false
	a.imgDetail.Seq++
	a.imgDetail.files.stop()
	a.volDetail.files.stop()
	a.netDetail.Seq++
	a.stopDetailActivity()
	a.stopComposeDetailActivity()
	a.stopComposeLogs()
	a.resetDialogs()
	a.destroyTray()
	a.stopEvents()
	a.stopAutoRefresh()
	a.stopPull()
}

func (a *App) resetDialogs() {
	a.noticeDetails.Set(nil)
	a.palette.Open.Set(false)
	a.confirm.Set(nil)
	a.create.Open.Set(false)
	a.createGen++
	a.create.Running.Set(false)
	a.rename.Open.Set(false)
	a.renameGen++
	a.rename.Running.Set(false)
	a.volCreate.Open.Set(false)
	a.volCreateGen++
	a.volCreate.Running.Set(false)
	a.netCreate.Open.Set(false)
	a.netCreateGen++
	a.netCreate.Running.Set(false)
	a.commit.Open.Set(false)
	a.commitGen++
	a.commit.Running.Set(false)
	a.update.Open.Set(false)
	a.updateGen++
	a.update.Running.Set(false)
	a.imgTag.Open.Set(false)
	a.imgTagGen++
	a.imgTag.Running.Set(false)
	a.endpointDlg.Open.Set(false)
	a.pullDlgOpen.Set(false)
	a.hubSearch.Seq++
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
