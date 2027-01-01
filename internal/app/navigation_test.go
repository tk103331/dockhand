package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

func TestSidebarNavigatesBetweenViews(t *testing.T) {
	var got struct{ containers, images, volumes, networks int }
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			got.containers++
			return viewTestContainers(), nil
		},
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			got.images++
			return sampleImages(), nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) {
			got.volumes++
			return sampleVolumes(), nil
		},
		listNetworks: func(context.Context) ([]network.Summary, error) {
			got.networks++
			return sampleNetworks(), nil
		},
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	if a.Page() != pageContainers {
		t.Fatalf("initial page = %q", a.Page())
	}
	if got.containers+got.images+got.volumes+got.networks != 0 {
		t.Fatalf("view fetched on its own: %+v", got)
	}

	// Sidebar items are present on every page.
	for _, item := range []string{"Containers", "Images", "Volumes", "Networks"} {
		if !tt.HasText(item) {
			t.Fatalf("sidebar item %q missing: %v", item, tt.Texts())
		}
	}

	click(t, tt, "Images")
	if a.Page() != pageImages || got.images != 1 || !tt.HasText("Repository") || !tt.HasText("nginx") {
		t.Fatalf("Images page: page=%q calls=%+v texts=%v", a.Page(), got, tt.Texts())
	}
	click(t, tt, "Volumes")
	if a.Page() != pageVolumes || got.volumes != 1 || !tt.HasText("pgdata") {
		t.Fatalf("Volumes page: page=%q calls=%+v texts=%v", a.Page(), got, tt.Texts())
	}
	click(t, tt, "Networks")
	if a.Page() != pageNetworks || got.networks != 1 || !tt.HasText("bridge") {
		t.Fatalf("Networks page: page=%q calls=%+v texts=%v", a.Page(), got, tt.Texts())
	}
	click(t, tt, "Containers")
	if a.Page() != pageContainers || got.containers != 1 || !tt.HasText("web") || !tt.HasText("db") {
		t.Fatalf("Containers page: page=%q calls=%+v texts=%v", a.Page(), got, tt.Texts())
	}
	// Navigating back refreshes the page's data.
	click(t, tt, "Images")
	if got.images != 2 {
		t.Fatalf("images calls = %d, want 2", got.images)
	}
}

func TestSidebarFromDetailStopsLogs(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	var canceled atomic.Bool
	engine := detailEngine(func(ctx context.Context, _ string, _ docker.LogOptions) (io.ReadCloser, error) {
		go func() {
			<-ctx.Done()
			canceled.Store(true)
		}()
		return pr, nil
	})
	engine.listImages = func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil }
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()

	a.RefreshContainers()
	sched.runJob(0)
	sched.waitFor(t, "containers", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()
	if err := tt.Click("web"); err != nil {
		t.Fatalf("click web: %v", err)
	}
	tt.Frame()
	sched.runJob(1)
	sched.waitFor(t, "inspect", func() bool { return a.detail.InspectState.Get() == LoadLoaded })
	tt.Frame()
	click(t, tt, "Logs")
	sched.runJob(2) // log stream stays open on pr
	tt.Frame()
	if a.Page() != pageDetail || !a.detail.LogsStreaming.Get() {
		t.Fatalf("detail not streaming: page=%q streaming=%v", a.Page(), a.detail.LogsStreaming.Get())
	}

	if err := tt.Click("Images"); err != nil {
		t.Fatalf("click Images: %v", err)
	}
	tt.Frame()
	if a.Page() != pageImages {
		t.Fatalf("page = %q after sidebar click from detail", a.Page())
	}
	sched.runJob(3) // images fetch enqueued by the sidebar click
	sched.waitFor(t, "images", func() bool { return a.ImageState() == LoadLoaded })
	if a.detail.LogsStreaming.Get() {
		t.Fatal("log stream still marked streaming after leaving detail")
	}
	// The log stream context was canceled when leaving the detail view.
	sched.waitFor(t, "log cancel", canceled.Load)
}

func TestSidebarSelectsParentMenuForDetails(t *testing.T) {
	a := New(syncOpts(nil))
	t.Cleanup(a.markClosed)
	tt := ui.NewTester(a.sidebar, 350, 620)
	for _, tc := range []struct {
		detail Page
		parent Page
		label  string
	}{
		{pageDetail, pageContainers, "Containers"},
		{pageComposeDetail, pageCompose, "Compose"},
		{pageImageDetail, pageImages, "Images"},
		{pageVolumeDetail, pageVolumes, "Volumes"},
		{pageNetworkDetail, pageNetworks, "Networks"},
	} {
		a.setPage(tc.detail)
		tt.Frame()
		if item, ok := tt.AccessByRole(ui.RoleTreeItem, tc.label); !ok || !item.Selected {
			t.Fatalf("%s: sidebar item %q is not selected", tc.detail, tc.label)
		}
		click(t, tt, tc.label)
		if got := a.Page(); got != tc.parent {
			t.Fatalf("clicking %q from %s opened %s", tc.label, tc.detail, got)
		}
	}
}

func TestSidebarContainersFromDetailReturnsToList(t *testing.T) {
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("log line\n")), nil
	})
	engine.listImages = func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil }
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	if a.Page() != pageDetail {
		t.Fatalf("page = %q", a.Page())
	}

	click(t, tt, "Containers")
	p.until(t, "containers reloaded", func() bool { return a.ContainersState() == LoadLoaded })
	if a.Page() != pageContainers {
		t.Fatalf("page = %q after clicking Containers from detail; texts: %v", a.Page(), tt.Texts())
	}
}

func TestStatusBarConnectedShowsDockerVersion(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///Users/ada/.orbstack/run/docker.sock",
		ping: func(context.Context) (docker.PingInfo, error) {
			return docker.PingInfo{APIVersion: "1.56", OSType: "linux"}, nil
		},
		info: func(context.Context) (system.Info, error) {
			return system.Info{ServerVersion: "29.8.2", OperatingSystem: "OrbStack"}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	if !tt.HasText("Connecting…") {
		t.Fatalf("initial status: %v", tt.Texts())
	}
	a.RefreshStatus()
	tt.Frame()
	for _, want := range []string{
		"Connected",
		"Docker 29.8.2 · API 1.56",
		"Docker daemon: " + engine.host,
		"Dockhand v0.1.0",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	if a.daemonState.Get() != DaemonConnected || a.daemonVersion.Get() != "29.8.2" || a.daemonAPI.Get() != "1.56" {
		t.Fatalf("daemon state = %+v", a)
	}
}

func TestStatusBarConnectingThenConnectedThroughPost(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		ping: func(context.Context) (docker.PingInfo, error) {
			return docker.PingInfo{APIVersion: "1.56"}, nil
		},
		info: func(context.Context) (system.Info, error) {
			return system.Info{ServerVersion: "29.8.2"}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	a.RefreshStatus()
	tt.Frame()
	if a.daemonState.Get() != DaemonConnecting || !tt.HasText("Connecting…") {
		t.Fatalf("state=%v texts=%v", a.daemonState.Get(), tt.Texts())
	}
	if len(sched.jobs) != 1 || len(sched.posts) != 0 {
		t.Fatalf("jobs=%d posts=%d", len(sched.jobs), len(sched.posts))
	}
	sched.runJob(0)
	if a.daemonState.Get() != DaemonConnecting {
		t.Fatalf("state mutated off the UI thread: %v", a.daemonState.Get())
	}
	if len(sched.posts) != 1 {
		t.Fatalf("posts=%d", len(sched.posts))
	}
	sched.runPosts()
	tt.Frame()
	if a.daemonState.Get() != DaemonConnected || !tt.HasText("Connected") || !tt.HasText("Docker 29.8.2 · API 1.56") {
		t.Fatalf("after post: state=%v texts=%v", a.daemonState.Get(), tt.Texts())
	}
}

func TestStatusBarUnreachable(t *testing.T) {
	const host = "unix:///tmp/dockhand-status.sock"
	engine := &fakeEngine{
		host: host,
		ping: func(context.Context) (docker.PingInfo, error) {
			return docker.PingInfo{}, &docker.Error{Op: "Ping", Kind: docker.KindUnavailable, Host: host, Message: "Cannot reach the Docker daemon at " + host + ".", Err: errors.New("no such file")}
		},
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.RefreshStatus()
	tt.Frame()
	if a.daemonState.Get() != DaemonUnreachable || !tt.HasText("Daemon unreachable") {
		t.Fatalf("state=%v texts=%v", a.daemonState.Get(), tt.Texts())
	}
	if tt.HasText("Docker 29.8.2") || tt.HasText("Connected") {
		t.Fatalf("unexpected connected texts: %v", tt.Texts())
	}
	if !strings.Contains(a.daemonErr.Get(), host) {
		t.Fatalf("daemonErr = %q", a.daemonErr.Get())
	}
}

func TestNilEngineStatusIsUnreachable(t *testing.T) {
	a := New(syncOpts(nil))
	tt := ui.NewTester(a.view, 1040, 720)
	a.RefreshStatus()
	tt.Frame()
	if a.daemonState.Get() != DaemonUnreachable || !tt.HasText("Daemon unreachable") {
		t.Fatalf("state=%v texts=%v", a.daemonState.Get(), tt.Texts())
	}
	if a.Host() != "" {
		t.Fatalf("Host() = %q", a.Host())
	}
}

func TestMarkClosedStopsLogsAndDiscardsPosts(t *testing.T) {
	sched := &threadedScheduler{}
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("late line\n")), nil
	})
	engine.listImages = func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil }
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	a.RefreshImages()
	if sched.jobCount() != 1 {
		t.Fatalf("jobs = %d", sched.jobCount())
	}
	a.markClosed()
	sched.runJob(0)
	sched.runPosts()
	if a.ImageState() != LoadLoading || len(a.Images()) != 0 {
		t.Fatalf("post applied after close: state=%v images=%d", a.ImageState(), len(a.Images()))
	}
}
