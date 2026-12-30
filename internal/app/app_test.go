package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

// fakeEngine is a scripted docker.Engine that needs no daemon.
type fakeEngine struct {
	host string
	list func(ctx context.Context, all bool) ([]container.Summary, error)

	inspect      func(ctx context.Context, id string) (container.InspectResponse, error)
	start        func(ctx context.Context, id string) error
	stop         func(ctx context.Context, id string, timeout *int) error
	restart      func(ctx context.Context, id string, timeout *int) error
	remove       func(ctx context.Context, id string, opts docker.RemoveOptions) error
	pause        func(ctx context.Context, id string) error
	unpause      func(ctx context.Context, id string) error
	rename       func(ctx context.Context, id, newName string) error
	pruneCtrs    func(ctx context.Context) (docker.PruneResult, error)
	copyFromCtr  func(ctx context.Context, id, path string) (io.ReadCloser, error)
	copyToCtr    func(ctx context.Context, id, dstDir string, content io.Reader) error
	ctrTop       func(ctx context.Context, id string) (docker.ContainerTopResult, error)
	ctrDiff      func(ctx context.Context, id string) ([]container.FilesystemChange, error)
	ctrCommit    func(ctx context.Context, id, ref, comment string) (string, error)
	ctrUpdate    func(ctx context.Context, id string, spec docker.ContainerUpdateSpec) error
	logs         func(ctx context.Context, id string, opts docker.LogOptions) (io.ReadCloser, error)
	listImages   func(ctx context.Context, all bool) ([]image.Summary, error)
	imageInspect func(ctx context.Context, id string) (image.InspectResponse, error)
	imageHistory func(ctx context.Context, id string) ([]image.HistoryResponseItem, error)
	imageSearch  func(ctx context.Context, term string, limit int) ([]registry.SearchResult, error)
	imageTag     func(ctx context.Context, source, target string) error
	imageSave    func(ctx context.Context, refs []string) (io.ReadCloser, error)
	imageLoad    func(ctx context.Context, input io.Reader) (string, error)
	listVolumes  func(ctx context.Context) ([]volume.Volume, error)
	createVolume func(ctx context.Context, name, driver string) (volume.Volume, error)
	pruneVolumes func(ctx context.Context) (docker.PruneResult, error)
	listNetworks func(ctx context.Context) ([]network.Summary, error)
	inspectNet   func(ctx context.Context, id string) (network.Inspect, error)
	createNet    func(ctx context.Context, spec docker.NetworkCreateSpec) (string, error)
	removeNet    func(ctx context.Context, id string) error
	pruneNets    func(ctx context.Context) (docker.PruneResult, error)
	netConnect   func(ctx context.Context, networkID, containerID string) error
	netDisconn   func(ctx context.Context, networkID, containerID string, force bool) error
	ping         func(ctx context.Context) (docker.PingInfo, error)
	info         func(ctx context.Context) (system.Info, error)
	diskUsage    func(ctx context.Context) (docker.DiskUsageSummary, error)
	pruneBuild   func(ctx context.Context) (docker.PruneResult, error)
	removeImage  func(ctx context.Context, id string, opts docker.ImageRemoveOptions) error
	pruneImages  func(ctx context.Context) (docker.PruneResult, error)
	removeVolume func(ctx context.Context, name string, force bool) error

	interactive func(context.Context, string, []string) (docker.ExecSession, error)
	exec        func(ctx context.Context, containerID string, cmd []string, tty bool) (docker.ExecResult, error)
	stats       func(ctx context.Context, containerID string) (docker.StatsSample, error)
	events      func(ctx context.Context, since string) (docker.EventStream, error)
	pull        func(ctx context.Context, ref string, progress func(docker.PullProgress)) (docker.PullResult, error)
	create      func(ctx context.Context, spec docker.ContainerSpec) (docker.ContainerCreateResult, error)
}

func (f *fakeEngine) Host() string { return f.host }
func (f *fakeEngine) Close() error { return nil }
func (f *fakeEngine) Ping(ctx context.Context) (docker.PingInfo, error) {
	if f.ping != nil {
		return f.ping(ctx)
	}
	return docker.PingInfo{APIVersion: "1.56"}, nil
}
func (f *fakeEngine) ListContainers(ctx context.Context, all bool) ([]container.Summary, error) {
	if f.list != nil {
		return f.list(ctx, all)
	}
	return nil, nil
}
func (f *fakeEngine) Inspect(ctx context.Context, id string) (container.InspectResponse, error) {
	if f.inspect != nil {
		return f.inspect(ctx, id)
	}
	return container.InspectResponse{}, nil
}
func (f *fakeEngine) Start(ctx context.Context, id string) error {
	if f.start != nil {
		return f.start(ctx, id)
	}
	return nil
}
func (f *fakeEngine) Stop(ctx context.Context, id string, timeout *int) error {
	if f.stop != nil {
		return f.stop(ctx, id, timeout)
	}
	return nil
}
func (f *fakeEngine) Restart(ctx context.Context, id string, timeout *int) error {
	if f.restart != nil {
		return f.restart(ctx, id, timeout)
	}
	return nil
}
func (f *fakeEngine) Remove(ctx context.Context, id string, opts docker.RemoveOptions) error {
	if f.remove != nil {
		return f.remove(ctx, id, opts)
	}
	return nil
}
func (f *fakeEngine) Pause(ctx context.Context, id string) error {
	if f.pause != nil {
		return f.pause(ctx, id)
	}
	return nil
}
func (f *fakeEngine) Unpause(ctx context.Context, id string) error {
	if f.unpause != nil {
		return f.unpause(ctx, id)
	}
	return nil
}
func (f *fakeEngine) Rename(ctx context.Context, id, newName string) error {
	if f.rename != nil {
		return f.rename(ctx, id, newName)
	}
	return nil
}
func (f *fakeEngine) PruneContainers(ctx context.Context) (docker.PruneResult, error) {
	if f.pruneCtrs != nil {
		return f.pruneCtrs(ctx)
	}
	return docker.PruneResult{}, nil
}
func (f *fakeEngine) CopyFromContainer(ctx context.Context, id, path string) (io.ReadCloser, error) {
	if f.copyFromCtr != nil {
		return f.copyFromCtr(ctx, id, path)
	}
	return nil, &docker.Error{Op: "CopyFromContainer", Kind: docker.KindNotFound, Message: "not found"}
}
func (f *fakeEngine) CopyToContainer(ctx context.Context, id, dstDir string, content io.Reader) error {
	if f.copyToCtr != nil {
		return f.copyToCtr(ctx, id, dstDir, content)
	}
	return nil
}
func (f *fakeEngine) ContainerTop(ctx context.Context, id string) (docker.ContainerTopResult, error) {
	if f.ctrTop != nil {
		return f.ctrTop(ctx, id)
	}
	return docker.ContainerTopResult{}, nil
}
func (f *fakeEngine) ContainerDiff(ctx context.Context, id string) ([]container.FilesystemChange, error) {
	if f.ctrDiff != nil {
		return f.ctrDiff(ctx, id)
	}
	return nil, nil
}
func (f *fakeEngine) ContainerCommit(ctx context.Context, id, ref, comment string) (string, error) {
	if f.ctrCommit != nil {
		return f.ctrCommit(ctx, id, ref, comment)
	}
	return "sha256:commit", nil
}
func (f *fakeEngine) ContainerUpdate(ctx context.Context, id string, spec docker.ContainerUpdateSpec) error {
	if f.ctrUpdate != nil {
		return f.ctrUpdate(ctx, id, spec)
	}
	return nil
}
func (f *fakeEngine) Logs(ctx context.Context, id string, opts docker.LogOptions) (io.ReadCloser, error) {
	if f.logs != nil {
		return f.logs(ctx, id, opts)
	}
	return io.NopCloser(strings.NewReader("")), nil
}
func (f *fakeEngine) ListImages(ctx context.Context, all bool) ([]image.Summary, error) {
	if f.listImages != nil {
		return f.listImages(ctx, all)
	}
	return nil, nil
}
func (f *fakeEngine) ImageInspect(ctx context.Context, id string) (image.InspectResponse, error) {
	if f.imageInspect != nil {
		return f.imageInspect(ctx, id)
	}
	return image.InspectResponse{}, nil
}
func (f *fakeEngine) ImageHistory(ctx context.Context, id string) ([]image.HistoryResponseItem, error) {
	if f.imageHistory != nil {
		return f.imageHistory(ctx, id)
	}
	return nil, nil
}
func (f *fakeEngine) ImageSearch(ctx context.Context, term string, limit int) ([]registry.SearchResult, error) {
	if f.imageSearch != nil {
		return f.imageSearch(ctx, term, limit)
	}
	return nil, nil
}
func (f *fakeEngine) ImageTag(ctx context.Context, source, target string) error {
	if f.imageTag != nil {
		return f.imageTag(ctx, source, target)
	}
	return nil
}
func (f *fakeEngine) ImageSave(ctx context.Context, refs []string) (io.ReadCloser, error) {
	if f.imageSave != nil {
		return f.imageSave(ctx, refs)
	}
	return io.NopCloser(strings.NewReader("tar")), nil
}
func (f *fakeEngine) ImageLoad(ctx context.Context, input io.Reader) (string, error) {
	if f.imageLoad != nil {
		return f.imageLoad(ctx, input)
	}
	return "Loaded image", nil
}
func (f *fakeEngine) ListVolumes(ctx context.Context) ([]volume.Volume, error) {
	if f.listVolumes != nil {
		return f.listVolumes(ctx)
	}
	return nil, nil
}
func (f *fakeEngine) CreateVolume(ctx context.Context, name, driver string) (volume.Volume, error) {
	if f.createVolume != nil {
		return f.createVolume(ctx, name, driver)
	}
	return volume.Volume{Name: name, Driver: driver}, nil
}
func (f *fakeEngine) PruneVolumes(ctx context.Context) (docker.PruneResult, error) {
	if f.pruneVolumes != nil {
		return f.pruneVolumes(ctx)
	}
	return docker.PruneResult{}, nil
}
func (f *fakeEngine) ListNetworks(ctx context.Context) ([]network.Summary, error) {
	if f.listNetworks != nil {
		return f.listNetworks(ctx)
	}
	return nil, nil
}
func (f *fakeEngine) InspectNetwork(ctx context.Context, id string) (network.Inspect, error) {
	if f.inspectNet != nil {
		return f.inspectNet(ctx, id)
	}
	return network.Inspect{}, nil
}
func (f *fakeEngine) CreateNetwork(ctx context.Context, spec docker.NetworkCreateSpec) (string, error) {
	if f.createNet != nil {
		return f.createNet(ctx, spec)
	}
	return "net-created", nil
}
func (f *fakeEngine) RemoveNetwork(ctx context.Context, id string) error {
	if f.removeNet != nil {
		return f.removeNet(ctx, id)
	}
	return nil
}
func (f *fakeEngine) PruneNetworks(ctx context.Context) (docker.PruneResult, error) {
	if f.pruneNets != nil {
		return f.pruneNets(ctx)
	}
	return docker.PruneResult{}, nil
}
func (f *fakeEngine) NetworkConnect(ctx context.Context, networkID, containerID string) error {
	if f.netConnect != nil {
		return f.netConnect(ctx, networkID, containerID)
	}
	return nil
}
func (f *fakeEngine) NetworkDisconnect(ctx context.Context, networkID, containerID string, force bool) error {
	if f.netDisconn != nil {
		return f.netDisconn(ctx, networkID, containerID, force)
	}
	return nil
}
func (f *fakeEngine) Info(ctx context.Context) (system.Info, error) {
	if f.info != nil {
		return f.info(ctx)
	}
	return system.Info{}, nil
}
func (f *fakeEngine) DiskUsage(ctx context.Context) (docker.DiskUsageSummary, error) {
	if f.diskUsage != nil {
		return f.diskUsage(ctx)
	}
	return docker.DiskUsageSummary{}, nil
}
func (f *fakeEngine) PruneBuildCache(ctx context.Context) (docker.PruneResult, error) {
	if f.pruneBuild != nil {
		return f.pruneBuild(ctx)
	}
	return docker.PruneResult{}, nil
}
func (f *fakeEngine) RemoveImage(ctx context.Context, id string, opts docker.ImageRemoveOptions) error {
	if f.removeImage != nil {
		return f.removeImage(ctx, id, opts)
	}
	return nil
}
func (f *fakeEngine) PruneImages(ctx context.Context) (docker.PruneResult, error) {
	if f.pruneImages != nil {
		return f.pruneImages(ctx)
	}
	return docker.PruneResult{}, nil
}
func (f *fakeEngine) RemoveVolume(ctx context.Context, name string, force bool) error {
	if f.removeVolume != nil {
		return f.removeVolume(ctx, name, force)
	}
	return nil
}
func (f *fakeEngine) ExecInteractive(ctx context.Context, id string, cmd []string) (docker.ExecSession, error) {
	if f.interactive != nil {
		return f.interactive(ctx, id, cmd)
	}
	return nil, &docker.Error{Kind: docker.KindUnavailable, Message: "No interactive session configured."}
}

func (f *fakeEngine) Exec(ctx context.Context, containerID string, cmd []string, tty bool) (docker.ExecResult, error) {
	if f.exec != nil {
		return f.exec(ctx, containerID, cmd, tty)
	}
	return docker.ExecResult{}, nil
}
func (f *fakeEngine) Stats(ctx context.Context, containerID string) (docker.StatsSample, error) {
	if f.stats != nil {
		return f.stats(ctx, containerID)
	}
	return docker.StatsSample{}, nil
}
func (f *fakeEngine) Events(ctx context.Context, since string) (docker.EventStream, error) {
	if f.events != nil {
		return f.events(ctx, since)
	}
	ch := make(chan docker.Event)
	close(ch)
	errs := make(chan error)
	close(errs)
	return docker.EventStream{Events: ch, Err: errs}, nil
}
func (f *fakeEngine) ImagePull(ctx context.Context, ref string, progress func(docker.PullProgress)) (docker.PullResult, error) {
	if f.pull != nil {
		return f.pull(ctx, ref, progress)
	}
	return docker.PullResult{Ref: ref}, nil
}
func (f *fakeEngine) ContainerCreate(ctx context.Context, spec docker.ContainerSpec) (docker.ContainerCreateResult, error) {
	if f.create != nil {
		return f.create(ctx, spec)
	}
	return docker.ContainerCreateResult{}, nil
}

var sampleContainers = []container.Summary{
	{ID: "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Names: []string{"/web"}, Image: "nginx:latest", State: "running", Status: "Up 2 hours"},
	{ID: "c2bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Names: []string{"/db"}, Image: "postgres:16", State: "exited", Status: "Exited (0) 1 hour ago"},
}

func syncOpts(engine docker.Engine) Options {
	return Options{
		Engine:    engine,
		Version:   "0.1.0",
		RuntimeOS: "darwin",
		Async:     func(f func()) { f() },
		Post:      func(f func()) { f() },
	}
}

func TestRefreshContainersLoadsAndRenders(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///Users/ada/.orbstack/run/docker.sock",
		list: func(_ context.Context, all bool) ([]container.Summary, error) {
			if !all {
				return sampleContainers[:1], nil
			}
			return sampleContainers, nil
		},
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	if !tt.HasText("Dockhand") || !tt.HasText("v0.1.0") {
		t.Fatalf("header missing; texts: %v", tt.Texts())
	}
	if a.ContainersState() != LoadIdle {
		t.Fatalf("initial state = %v, want LoadIdle", a.ContainersState())
	}
	if got := a.Host(); got != engine.host {
		t.Fatalf("Host() = %q", got)
	}
	if !tt.HasText("Docker daemon: " + engine.host) {
		t.Fatalf("daemon host missing; texts: %v", tt.Texts())
	}

	a.RefreshContainers()
	tt.Frame()
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("state = %v, err = %q", a.ContainersState(), a.ContainersError())
	}
	if len(a.Containers()) != 2 {
		t.Fatalf("containers = %d", len(a.Containers()))
	}
	for _, want := range []string{"2 containers", "web", "db", "nginx:latest", "running", "exited"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Loading containers…") {
		t.Error("loading text still shown after load")
	}
}

// manualScheduler captures background jobs and UI-thread posts so the test
// drives them by hand, proving results travel through post (Window.Update).
type manualScheduler struct {
	jobs  []func()
	posts []func()
}

func (m *manualScheduler) async(fn func()) {
	m.jobs = append(m.jobs, fn)
}
func (m *manualScheduler) post(fn func()) {
	m.posts = append(m.posts, fn)
}
func (m *manualScheduler) runJob(i int) {
	m.jobs[i]()
}
func (m *manualScheduler) runPosts() {
	for len(m.posts) > 0 {
		p := m.posts[0]
		m.posts = m.posts[1:]
		p()
	}
}

func TestRefreshContainersPublishesThroughPost(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return sampleContainers, nil },
	}
	a := New(Options{
		Engine:    engine,
		Version:   "0.1.0",
		RuntimeOS: "darwin",
		Async:     sched.async,
		Post:      sched.post,
	})
	tt := ui.NewTester(a.view, 1040, 720)

	a.RefreshContainers()
	if a.ContainersState() != LoadLoading {
		t.Fatalf("state after RefreshContainers = %v, want LoadLoading", a.ContainersState())
	}
	if len(sched.jobs) != 1 || len(sched.posts) != 0 {
		t.Fatalf("jobs = %d, posts = %d; want 1 job and result not yet posted", len(sched.jobs), len(sched.posts))
	}
	tt.Frame()
	if !tt.HasText("Loading containers…") {
		t.Fatalf("loading state not rendered; texts: %v", tt.Texts())
	}
	if tt.HasText("web") {
		t.Fatal("containers rendered before the background job ran")
	}

	sched.runJob(0)
	if a.ContainersState() != LoadLoading {
		t.Fatalf("state mutated off the UI thread: %v", a.ContainersState())
	}
	if len(sched.posts) != 1 {
		t.Fatalf("posts = %d, want 1", len(sched.posts))
	}
	sched.runPosts()
	tt.Frame()
	if a.ContainersState() != LoadLoaded || len(a.Containers()) != 2 {
		t.Fatalf("state = %v, containers = %d", a.ContainersState(), len(a.Containers()))
	}
	if !tt.HasText("web") || !tt.HasText("db") {
		t.Fatalf("containers not rendered; texts: %v", tt.Texts())
	}
}

func TestRefreshContainersErrorAndRetry(t *testing.T) {
	msg := "Cannot reach the Docker daemon at unix:///var/run/docker.sock. Make sure Docker or OrbStack is running, then try again."
	fail := true
	const host = "unix:///var/run/docker.sock"
	engine := &fakeEngine{
		host: host,
		list: func(context.Context, bool) ([]container.Summary, error) {
			if fail {
				return nil, &docker.Error{Op: "ListContainers", Kind: docker.KindUnavailable, Host: host, Message: msg, Err: errors.New("connect: no such file")}
			}
			return sampleContainers, nil
		},
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)

	a.RefreshContainers()
	tt.Frame()
	if a.ContainersState() != LoadError || a.ContainersError() != msg {
		t.Fatalf("state = %v, err = %q", a.ContainersState(), a.ContainersError())
	}
	if len(a.Containers()) != 0 {
		t.Fatalf("containers kept after error: %d", len(a.Containers()))
	}
	if !tt.HasText(msg) {
		t.Fatalf("error message not rendered; texts: %v", tt.Texts())
	}
	if !tt.HasText("Retry") {
		t.Fatalf("Retry button missing; texts: %v", tt.Texts())
	}

	fail = false
	if err := tt.Click("Retry"); err != nil {
		t.Fatalf("Click(Retry): %v", err)
	}
	tt.Frame()
	if a.ContainersState() != LoadLoaded || a.ContainersError() != "" {
		t.Fatalf("after retry: state = %v, err = %q", a.ContainersState(), a.ContainersError())
	}
	if !tt.HasText("web") || tt.HasText(msg) {
		t.Fatalf("after retry texts: %v", tt.Texts())
	}
}

func TestRefreshButtonClickReloads(t *testing.T) {
	calls := 0
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			calls++
			return sampleContainers, nil
		},
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	if calls != 0 {
		t.Fatalf("view fetched containers on its own: %d calls", calls)
	}
	if err := tt.Click("Refresh"); err != nil {
		t.Fatalf("Click(Refresh): %v", err)
	}
	tt.Frame()
	if calls != 1 || a.ContainersState() != LoadLoaded {
		t.Fatalf("calls = %d, state = %v", calls, a.ContainersState())
	}
}

func TestStaleResultIsDiscarded(t *testing.T) {
	sched := &manualScheduler{}
	firstDone := make(chan struct{})
	engine := &fakeEngine{host: "unix:///x"}
	engine.list = func(_ context.Context, _ bool) ([]container.Summary, error) {
		// The first job blocks until the test releases it; the second returns at once.
		select {
		case <-firstDone:
			return []container.Summary{{ID: "old", Names: []string{"/old"}, State: "exited"}}, nil
		default:
			return []container.Summary{{ID: "new", Names: []string{"/new"}, State: "running"}}, nil
		}
	}
	a := New(Options{Engine: engine, Async: sched.async, Post: sched.post})

	a.RefreshContainers() // seq 1, job 0
	a.RefreshContainers() // seq 2, job 1
	if len(sched.jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(sched.jobs))
	}
	sched.runJob(1) // newer result
	sched.runPosts()
	if len(a.Containers()) != 1 || a.Containers()[0].Names[0] != "/new" {
		t.Fatalf("after newer result: %+v", a.Containers())
	}
	close(firstDone)
	sched.runJob(0) // stale result arrives late
	sched.runPosts()
	if len(a.Containers()) != 1 || a.Containers()[0].Names[0] != "/new" {
		t.Fatalf("stale result overwrote newer one: %+v", a.Containers())
	}
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("state = %v", a.ContainersState())
	}
}

func TestClosedWindowDiscardsInFlightResult(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///x",
		list: func(context.Context, bool) ([]container.Summary, error) { return sampleContainers, nil },
	}
	a := New(Options{Engine: engine, Async: sched.async, Post: sched.post})
	a.RefreshContainers()
	a.markClosed()
	sched.runJob(0)
	sched.runPosts()
	if a.ContainersState() != LoadLoading || len(a.Containers()) != 0 {
		t.Fatalf("result applied after close: state = %v, containers = %d", a.ContainersState(), len(a.Containers()))
	}
}

func TestNilEngineFailsWithoutPanicking(t *testing.T) {
	a := New(syncOpts(nil))
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	if a.Host() != "" {
		t.Fatalf("Host() = %q", a.Host())
	}
	a.RefreshContainers()
	tt.Frame()
	if a.ContainersState() != LoadError || a.ContainersError() == "" {
		t.Fatalf("state = %v, err = %q", a.ContainersState(), a.ContainersError())
	}
	if !tt.HasText(a.ContainersError()) || !tt.HasText("Retry") {
		t.Fatalf("error state not rendered; texts: %v", tt.Texts())
	}
}

func TestEmptyContainerList(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///x",
		list: func(context.Context, bool) ([]container.Summary, error) { return nil, nil },
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.RefreshContainers()
	tt.Frame()
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("state = %v", a.ContainersState())
	}
	if !tt.HasText("No containers") {
		t.Fatalf("empty state not rendered; texts: %v", tt.Texts())
	}
}

func TestContainerNameAndShortID(t *testing.T) {
	if got := containerName(container.Summary{Names: []string{"/web"}}); got != "web" {
		t.Fatalf("containerName = %q", got)
	}
	if got := containerName(container.Summary{}); got != "" {
		t.Fatalf("containerName(empty) = %q", got)
	}
	if got := shortID("0123456789abcdef"); got != "0123456789ab" {
		t.Fatalf("shortID = %q", got)
	}
	if got := shortID("short"); got != "short" {
		t.Fatalf("shortID(short) = %q", got)
	}
}
