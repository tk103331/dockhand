package app

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

func viewTestContainers() []container.Summary {
	return []container.Summary{
		{
			ID:     "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			Names:  []string{"/web"},
			Image:  "nginx:latest",
			State:  container.StateRunning,
			Status: "Up 2 hours",
			Ports: []container.PortSummary{
				{IP: netip.MustParseAddr("127.0.0.1"), PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
			},
		},
		{
			ID:     "c2bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			Names:  []string{"/db"},
			Image:  "postgres:16",
			State:  container.StateExited,
			Status: "Exited (0) 1 hour ago",
			Ports:  []container.PortSummary{{PrivatePort: 5432, Type: "tcp"}},
		},
	}
}

func newContainersApp(t *testing.T, engine *fakeEngine) (*App, *ui.Tester) {
	t.Helper()
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	t.Cleanup(a.markClosed)
	return a, tt
}

func TestContainersLoadingStateRenders(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	a.RefreshContainers()
	tt.Frame()
	if a.ContainersState() != LoadLoading {
		t.Fatalf("state = %v, want LoadLoading", a.ContainersState())
	}
	if !tt.HasText("Loading containers…") {
		t.Fatalf("loading text missing: %v", tt.Texts())
	}
	if !tt.HasText("Containers") || !tt.HasText("Refresh") {
		t.Fatalf("toolbar missing while loading: %v", tt.Texts())
	}
	sched.runJob(0)
	sched.runPosts()
	tt.Frame()
	if a.ContainersState() != LoadLoaded || !tt.HasText("web") || tt.HasText("Loading containers…") {
		t.Fatalf("after load: state=%v texts=%v", a.ContainersState(), tt.Texts())
	}
}

func TestContainersTablePopulated(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
	}
	a, tt := newContainersApp(t, engine)
	if a.Page() != pageContainers {
		t.Fatalf("initial page = %q", a.Page())
	}
	a.RefreshContainers()
	tt.Frame()

	for _, want := range []string{
		"Containers", "Refresh", "Filter containers",
		"2 containers",
		"Name", "Image", "State", "Status", "Ports", "Actions",
		"web", "nginx:latest", "running", "Up 2 hours", "127.0.0.1:8080->80/tcp",
		"db", "postgres:16", "exited", "Exited (0) 1 hour ago", "5432/tcp",
		"Stop", "Restart", "Remove", "Start",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	// Running container: Stop and Restart; exited: Start. Each has Remove.
	// A running container must not offer Start in its row, but the exited
	// row still has Start, so check the table through the view state.
	if got := formatPorts(viewTestContainers()[0].Ports); got != "127.0.0.1:8080->80/tcp" {
		t.Fatalf("formatPorts = %q", got)
	}
}

func TestContainersFilterBox(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()

	click(t, tt, "Filter containers")
	tt.Type("postgres")
	tt.Frame()
	if !tt.HasText("1 of 2 containers") || !tt.HasText("db") || tt.HasText("web") {
		t.Fatalf("filtered texts: %v", tt.Texts())
	}
	// Filter to state as well.
	a.containerFilter.Set("running")
	tt.Frame()
	if !tt.HasText("web") || tt.HasText("postgres:16") {
		t.Fatalf("state filter texts: %v", tt.Texts())
	}
	// No match shows the empty filter state and Clear filter restores all.
	a.containerFilter.Set("no-such-container")
	tt.Frame()
	if !tt.HasText("No containers match the filter.") || !tt.HasText("Clear filter") {
		t.Fatalf("no-match texts: %v", tt.Texts())
	}
	click(t, tt, "Clear filter")
	if a.containerFilter.Get() != "" || !tt.HasText("web") || !tt.HasText("db") {
		t.Fatalf("after clear: filter=%q texts=%v", a.containerFilter.Get(), tt.Texts())
	}
}

func TestContainersEmptyState(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return nil, nil },
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()
	if !tt.HasText("No containers") || !tt.HasText("0 containers") {
		t.Fatalf("empty state texts: %v", tt.Texts())
	}
	if tt.HasText("Loading containers…") || tt.HasText("Retry") {
		t.Fatalf("unexpected loading/error text in empty state: %v", tt.Texts())
	}
}

func TestContainersUnreachableStateShowsSocketAndRetry(t *testing.T) {
	const host = "unix:///tmp/dockhand-test.sock"
	msg := "Cannot reach the Docker daemon at " + host + ". Make sure Docker or OrbStack is running, then try again."
	fail := true
	engine := &fakeEngine{
		host: host,
		list: func(context.Context, bool) ([]container.Summary, error) {
			if fail {
				return nil, &docker.Error{Op: "ListContainers", Kind: docker.KindUnavailable, Host: host, Message: msg, Err: errors.New("connect: no such file")}
			}
			return viewTestContainers(), nil
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()

	for _, want := range []string{
		"Docker daemon unreachable",
		msg,
		"Daemon endpoint: " + host,
		"Socket: /tmp/dockhand-test.sock",
		"Retry",
		"Daemon unreachable", // status bar
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}

	fail = false
	click(t, tt, "Retry")
	if a.ContainersState() != LoadLoaded {
		t.Fatalf("state after Retry = %v (%s)", a.ContainersState(), a.ContainersError())
	}
	for _, want := range []string{"web", "db", "Connected", "API 1.56"} {
		if !tt.HasText(want) {
			t.Errorf("after retry missing %q; texts: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Docker daemon unreachable") || tt.HasText("Socket: /tmp/dockhand-test.sock") {
		t.Fatalf("error state still shown after retry: %v", tt.Texts())
	}
}

func TestContainersNonUnavailableErrorTitle(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return nil, &docker.Error{Op: "ListContainers", Kind: docker.KindTimeout, Host: "unix:///var/run/docker.sock", Message: "The Docker daemon at unix:///var/run/docker.sock did not respond in time."}
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()
	if !tt.HasText("Could not load containers") || !tt.HasText("did not respond in time") || !tt.HasText("Retry") {
		t.Fatalf("timeout state texts: %v", tt.Texts())
	}
	if tt.HasText("Docker daemon unreachable") {
		t.Fatalf("timeout should not say unreachable: %v", tt.Texts())
	}
}

func TestContainerStartAction(t *testing.T) {
	var started []string
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{ID: "db1", Names: []string{"/db"}, Image: "postgres:16", State: container.StateExited, Status: "Exited (0)"}}, nil
		},
		start: func(_ context.Context, id string) error {
			started = append(started, id)
			return nil
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()
	click(t, tt, "Start")
	if len(started) != 1 || started[0] != "db1" {
		t.Fatalf("Start calls = %v", started)
	}
	if a.notice.Get().err || a.notice.Get().text != "Started db." || !tt.HasText("Started db.") {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
	// The list refreshed after the action.
	if a.ContainersState() != LoadLoaded || len(a.Containers()) != 1 {
		t.Fatalf("state after start = %v", a.ContainersState())
	}
}

func TestContainerStopAndRestartActions(t *testing.T) {
	var stopped, restarted string
	var stopTimeout *int
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{ID: "web1", Names: []string{"/web"}, Image: "nginx:latest", State: container.StateRunning, Status: "Up 5 minutes"}}, nil
		},
		stop: func(_ context.Context, id string, timeout *int) error {
			stopped = id
			stopTimeout = timeout
			return nil
		},
		restart: func(_ context.Context, id string, _ *int) error {
			restarted = id
			return nil
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()
	if tt.HasText("Start") {
		t.Fatalf("running container should not offer Start: %v", tt.Texts())
	}
	click(t, tt, "Stop")
	if stopped != "web1" || stopTimeout == nil || *stopTimeout != stopTimeoutSeconds {
		t.Fatalf("Stop called with id=%q timeout=%v", stopped, stopTimeout)
	}
	if a.notice.Get().text != "Stopped web." || !tt.HasText("Stopped web.") {
		t.Fatalf("stop notice = %q texts=%v", a.notice.Get().text, tt.Texts())
	}
	click(t, tt, "Restart")
	if restarted != "web1" || a.notice.Get().text != "Restarted web." {
		t.Fatalf("restart: id=%q notice=%q", restarted, a.notice.Get().text)
	}
}

func TestContainerRemoveAsksForConfirmation(t *testing.T) {
	var removed string
	var removeOpts docker.RemoveOptions
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{ID: "db1", Names: []string{"/db"}, Image: "postgres:16", State: container.StateExited, Status: "Exited (0)"}}, nil
		},
		remove: func(_ context.Context, id string, opts docker.RemoveOptions) error {
			removed = id
			removeOpts = opts
			return nil
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()

	click(t, tt, "Remove")
	if a.confirm.Get() == nil {
		t.Fatal("Remove did not open a confirmation")
	}
	if !tt.HasText(`Remove container "db"?`) || !tt.HasText("Cancel") {
		t.Fatalf("confirmation not shown: %v", tt.Texts())
	}
	if removed != "" {
		t.Fatalf("Remove called before confirmation: %q", removed)
	}

	// Cancel leaves the container alone and closes the dialog.
	click(t, tt, "Cancel")
	if a.confirm.Get() != nil || removed != "" {
		t.Fatalf("after Cancel: confirm=%v removed=%q", a.confirm.Get() != nil, removed)
	}

	// Confirm removes with Force and refreshes.
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	if removed != "db1" || !removeOpts.Force {
		t.Fatalf("Remove(id=%q, opts=%+v)", removed, removeOpts)
	}
	if a.confirm.Get() != nil || a.notice.Get().text != "Removed db." || !tt.HasText("Removed db.") {
		t.Fatalf("after confirm: confirm=%v notice=%q texts=%v", a.confirm.Get() != nil, a.notice.Get().text, tt.Texts())
	}
}

func TestContainerActionErrorShownInNotice(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{ID: "web1", Names: []string{"/web"}, Image: "nginx:latest", State: container.StateRunning, Status: "Up"}}, nil
		},
		stop: func(context.Context, string, *int) error {
			return &docker.Error{Op: "Stop", Kind: docker.KindConflict, Host: "unix:///var/run/docker.sock", Message: "Docker refused the request: container is paused"}
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()
	click(t, tt, "Stop")
	want := "Could not stop web: Docker refused the request: container is paused"
	if !a.notice.Get().err || a.notice.Get().text != want || !tt.HasText(want) {
		t.Fatalf("notice = %+v, texts=%v", a.notice.Get(), tt.Texts())
	}
	if _, busy := a.pending.Get()["web1"]; busy {
		t.Fatal("pending flag kept after failure")
	}
	if len(a.pending.Get()) != 0 {
		t.Fatalf("pending = %v", a.pending.Get())
	}
	click(t, tt, "Dismiss")
	if a.notice.Get().text != "" || tt.HasText(want) {
		t.Fatalf("notice not dismissed: %q", a.notice.Get().text)
	}
}

func TestContainerTableHelpers(t *testing.T) {
	cts := viewTestContainers()
	if got := displayContainerName(cts[0]); got != "web" {
		t.Fatalf("displayContainerName = %q", got)
	}
	if got := displayContainerName(container.Summary{ID: "0123456789abcdef"}); got != "0123456789ab" {
		t.Fatalf("displayContainerName(no names) = %q", got)
	}
	if got := formatPorts(nil); got != "—" {
		t.Fatalf("formatPorts(nil) = %q", got)
	}
	many := []container.PortSummary{
		{PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
		{PrivatePort: 443, PublicPort: 8443, Type: "tcp"},
		{PrivatePort: 53, Type: "udp"},
	}
	if got := formatPorts(many); got != "8080->80/tcp, 8443->443/tcp +1" {
		t.Fatalf("formatPorts(many) = %q", got)
	}
	// The daemon lists the same published port once per address family.
	dual := []container.PortSummary{
		{PrivatePort: 9200, PublicPort: 9200, Type: "tcp"},
		{PrivatePort: 9200, PublicPort: 9200, Type: "tcp"},
		{PrivatePort: 9300, PublicPort: 9300, Type: "tcp"},
	}
	if got := formatPorts(dual); got != "9200->9200/tcp, 9300->9300/tcp" {
		t.Fatalf("formatPorts(dual) = %q", got)
	}
	if !containerMatches(cts[1], "postgres") || containerMatches(cts[1], "nginx") {
		t.Fatal("containerMatches mismatch")
	}
	if !strings.Contains(plural(1, "container", "containers"), "1 container") || plural(3, "container", "containers") != "3 containers" {
		t.Fatal("plural mismatch")
	}
}

func TestContainerPortPopoverOpensEachPublishedPort(t *testing.T) {
	var opened []string
	opts := syncOpts(nil)
	opts.OpenExternal = func(target string) error {
		opened = append(opened, target)
		return nil
	}
	a := New(opts)
	t.Cleanup(a.markClosed)
	ct := container.Summary{Ports: []container.PortSummary{
		{PublicPort: 8080, PrivatePort: 80, Type: "tcp"},
		{PublicPort: 8443, PrivatePort: 443, Type: "tcp"},
		{PrivatePort: 53, Type: "udp"},
	}}
	tt := ui.NewTester(func() { a.containerPortCell("ports", langEN, ct) }, 500, 300)
	tt.Frame()
	click(t, tt, "Show ports")
	if !tt.HasText("53/udp") || len(opened) != 0 {
		t.Fatalf("port list did not open independently: %v", tt.Texts())
	}
	click(t, tt, "Open http://localhost:8080")
	click(t, tt, "Open https://localhost:8443")
	if len(opened) != 2 || opened[0] != "http://localhost:8080" || opened[1] != "https://localhost:8443" {
		t.Fatalf("opened %v", opened)
	}
}

func TestLocalizedContainerStatus(t *testing.T) {
	for input, want := range map[string]string{
		"Up 15 minutes (healthy)":               "已运行 15 分钟 （健康）",
		"Exited (0) 1 hour ago":                 "已退出 (0) 1 小时前",
		"Restarting (1) Less than a second ago": "重启中 (1) 不到 1 秒前",
	} {
		if got := localizedContainerStatus(langZH, container.Summary{Status: input}); got != want {
			t.Errorf("%q translated as %q, want %q", input, got, want)
		}
	}
}
