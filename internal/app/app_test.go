package app

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

// fakeEngine is a scripted docker.Engine that needs no daemon.
type fakeEngine struct {
	host string
	list func(ctx context.Context, all bool) ([]container.Summary, error)
}

func (f *fakeEngine) Host() string { return f.host }
func (f *fakeEngine) Close() error { return nil }
func (f *fakeEngine) Ping(context.Context) (docker.PingInfo, error) {
	return docker.PingInfo{APIVersion: "1.56"}, nil
}
func (f *fakeEngine) ListContainers(ctx context.Context, all bool) ([]container.Summary, error) {
	if f.list != nil {
		return f.list(ctx, all)
	}
	return nil, nil
}
func (f *fakeEngine) Inspect(context.Context, string) (container.InspectResponse, error) {
	return container.InspectResponse{}, nil
}
func (f *fakeEngine) Start(context.Context, string) error         { return nil }
func (f *fakeEngine) Stop(context.Context, string, *int) error    { return nil }
func (f *fakeEngine) Restart(context.Context, string, *int) error { return nil }
func (f *fakeEngine) Remove(context.Context, string, docker.RemoveOptions) error {
	return nil
}
func (f *fakeEngine) Logs(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
	return nil, nil
}
func (f *fakeEngine) ListImages(context.Context, bool) ([]image.Summary, error) {
	return nil, nil
}
func (f *fakeEngine) ListVolumes(context.Context) ([]volume.Volume, error) { return nil, nil }
func (f *fakeEngine) ListNetworks(context.Context) ([]network.Summary, error) {
	return nil, nil
}
func (f *fakeEngine) Info(context.Context) (system.Info, error) { return system.Info{}, nil }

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
