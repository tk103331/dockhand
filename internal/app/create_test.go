package app

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

func TestParsePortLineAndEnvLines(t *testing.T) {
	cases := []struct {
		in   string
		want docker.PortSpec
	}{
		{"8080:80", docker.PortSpec{HostPort: 8080, ContainerPort: 80}},
		{"9090:90/udp", docker.PortSpec{HostPort: 9090, ContainerPort: 90, Protocol: "udp"}},
		{":443", docker.PortSpec{HostPort: 0, ContainerPort: 443}},
		{" 1270:127/tcp ", docker.PortSpec{HostPort: 1270, ContainerPort: 127, Protocol: "tcp"}},
	}
	for _, tc := range cases {
		got, err := parsePortLine(tc.in)
		if err != nil {
			t.Errorf("parsePortLine(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parsePortLine(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"8080", "0:80", "8080:0", "abc:80", "8080:80/http"} {
		if _, err := parsePortLine(bad); err == nil {
			t.Errorf("parsePortLine(%q) succeeded, want error", bad)
		}
	}
	ports, err := parsePortLines("8080:80\n\n9090:90/udp\n")
	if err != nil || len(ports) != 2 || ports[1].Protocol != "udp" {
		t.Fatalf("parsePortLines = %+v, %v", ports, err)
	}
	env, err := parseEnvLines("A=1\n B=2 \n\n")
	if err != nil || !reflect.DeepEqual(env, []string{"A=1", "B=2"}) {
		t.Fatalf("parseEnvLines = %v, %v", env, err)
	}
	if _, err := parseEnvLines("NOEQUALS"); err == nil {
		t.Fatal("parseEnvLines accepted a line without =")
	}
}

func TestContainersRunDialogCreatesAndOpensDetail(t *testing.T) {
	const newID = "c3cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	var gotSpec docker.ContainerSpec
	createCalls := 0
	listCalls := 0
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			listCalls++
			return viewTestContainers(), nil
		},
		inspect: func(_ context.Context, id string) (container.InspectResponse, error) {
			ins := sampleInspect(true)
			ins.ID = id
			ins.Name = "/myalpine"
			return ins, nil
		},
		logs: func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("")), nil
		},
		create: func(_ context.Context, spec docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			createCalls++
			gotSpec = spec
			return docker.ContainerCreateResult{ID: newID}, nil
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()
	if !tt.HasText("Run container") {
		t.Fatalf("Run container button missing; texts: %v", tt.Texts())
	}
	click(t, tt, "Run container")
	if !a.create.Open.Get() || !tt.HasText("Create container") || !tt.HasText("Auto-start") {
		t.Fatalf("create dialog not shown: open=%v texts=%v", a.create.Open.Get(), tt.Texts())
	}
	if !a.create.AutoStart.Get() {
		t.Fatal("Auto-start should be checked by default")
	}

	click(t, tt, "Image")
	tt.Type("alpine:latest")
	tt.Frame()
	click(t, tt, "Name (optional)")
	tt.Type("myalpine")
	tt.Frame()
	click(t, tt, "Command")
	tt.Type("sleep 60")
	tt.Frame()
	// Add structured environment variables (A=1, B=2).
	click(t, tt, "Add variable")
	click(t, tt, "Add variable")
	envRows := a.create.EnvRows.Get()
	if len(envRows) != 2 {
		t.Fatalf("env rows = %d, want 2", len(envRows))
	}
	envRows[0].Key.Set("A")
	envRows[0].Value.Set("1")
	envRows[1].Key.Set("B")
	envRows[1].Value.Set("2")
	// Add structured port mappings (8080:80/tcp, 9090:90/udp).
	click(t, tt, "Add port")
	click(t, tt, "Add port")
	portRows := a.create.PortRows.Get()
	if len(portRows) != 2 {
		t.Fatalf("port rows = %d, want 2", len(portRows))
	}
	portRows[0].Host.Set("8080")
	portRows[0].Container.Set("80")
	portRows[1].Host.Set("9090")
	portRows[1].Container.Set("90")
	portRows[1].Protocol.Set("udp")
	tt.Frame()
	if a.create.Image.Get() != "alpine:latest" || a.create.Name.Get() != "myalpine" ||
		a.create.Command.Get() != "sleep 60" {
		t.Fatalf("form fields = %+v", a.create)
	}
	click(t, tt, "Auto-start") // uncheck
	if a.create.AutoStart.Get() {
		t.Fatal("Auto-start checkbox did not toggle off")
	}
	click(t, tt, "Create container")

	if createCalls != 1 {
		t.Fatalf("ContainerCreate calls = %d, want 1", createCalls)
	}
	wantSpec := docker.ContainerSpec{
		Image:     "alpine:latest",
		Name:      "myalpine",
		Command:   []string{"sleep", "60"},
		Env:       []string{"A=1", "B=2"},
		Ports:     []docker.PortSpec{{HostPort: 8080, ContainerPort: 80}, {HostPort: 9090, ContainerPort: 90, Protocol: "udp"}},
		AutoStart: false,
	}
	if !reflect.DeepEqual(gotSpec, wantSpec) {
		t.Fatalf("spec = %+v, want %+v", gotSpec, wantSpec)
	}
	if a.create.Open.Get() || a.create.Err.Get() != "" || a.create.Running.Get() {
		t.Fatalf("dialog after create: %+v", a.create)
	}
	if a.Page() != pageDetail || a.detail.ID.Get() != newID {
		t.Fatalf("page=%q detail.ID=%q, want detail of %q", a.Page(), a.detail.ID.Get(), newID)
	}
	if a.notice.Get().text != "Created container myalpine." || !tt.HasText("Created container myalpine.") {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
	if listCalls < 2 {
		t.Fatalf("container list not refreshed: calls = %d", listCalls)
	}
	if !tt.HasText("Inspect") || !tt.HasText("myalpine") {
		t.Fatalf("new container detail not shown; texts: %v", tt.Texts())
	}
}

func TestCreateFormValidationAndEngineError(t *testing.T) {
	const errMsg = "Docker refused the request: no such image: nope:latest"
	createCalls := 0
	engine := &fakeEngine{
		host: "unix:///x",
		create: func(context.Context, docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			createCalls++
			return docker.ContainerCreateResult{}, &docker.Error{Op: "ContainerCreate", Kind: docker.KindNotFound, Host: "unix:///x", Message: errMsg}
		},
	}
	a, tt := newContainersApp(t, engine)
	click(t, tt, "Run container")
	click(t, tt, "Create container")
	if createCalls != 0 {
		t.Fatal("ContainerCreate called without an image")
	}
	if a.create.Err.Get() != "An image is required." || !tt.HasText("An image is required.") || !a.create.Open.Get() {
		t.Fatalf("empty image: err=%q open=%v texts=%v", a.create.Err.Get(), a.create.Open.Get(), tt.Texts())
	}

	a.create.Image.Set("nope:latest")
	a.create.Ports.Set("8080")
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 0 || !strings.Contains(a.create.Err.Get(), `port mapping line 1 "8080" is not valid: expected host:container`) || !tt.HasText(a.create.Err.Get()) {
		t.Fatalf("bad port: err=%q calls=%d texts=%v", a.create.Err.Get(), createCalls, tt.Texts())
	}

	a.create.Ports.Set("")
	a.create.Env.Set("BAD")
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 0 || !strings.Contains(a.create.Err.Get(), `environment line 1 "BAD" is not valid: expected KEY=value`) || !tt.HasText(a.create.Err.Get()) {
		t.Fatalf("bad env: err=%q calls=%d", a.create.Err.Get(), createCalls)
	}

	a.create.Env.Set("")
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 1 {
		t.Fatalf("ContainerCreate calls = %d, want 1", createCalls)
	}
	if a.create.Err.Get() != errMsg || !tt.HasText(errMsg) {
		t.Fatalf("engine error not shown inline: err=%q texts=%v", a.create.Err.Get(), tt.Texts())
	}
	if !a.create.Open.Get() || a.create.Running.Get() {
		t.Fatalf("dialog after engine error: %+v", a.create)
	}

	// Cancel closes the dialog without creating anything else.
	click(t, tt, "Cancel")
	if a.create.Open.Get() || a.create.Err.Get() != "" || tt.HasText("Create container") {
		t.Fatalf("after Cancel: open=%v err=%q texts=%v", a.create.Open.Get(), a.create.Err.Get(), tt.Texts())
	}
	if createCalls != 1 {
		t.Fatalf("ContainerCreate calls after Cancel = %d", createCalls)
	}
}

func TestCreateFormCommandSyntaxErrorShownBeforeDocker(t *testing.T) {
	createCalls := 0
	engine := &fakeEngine{
		host: "unix:///x",
		create: func(context.Context, docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			createCalls++
			return docker.ContainerCreateResult{}, nil
		},
	}
	a, tt := newContainersApp(t, engine)
	click(t, tt, "Run container")
	a.create.Image.Set("alpine:latest")
	a.create.Command.Set(`echo hi\`)
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 0 {
		t.Fatal("ContainerCreate called for a command with a dangling escape")
	}
	if !strings.Contains(a.create.Err.Get(), "dangling backslash") || !tt.HasText(a.create.Err.Get()) {
		t.Fatalf("command syntax error not shown inline: err=%q texts=%v", a.create.Err.Get(), tt.Texts())
	}
}

func TestCreateFormNilEngineShowsInlineError(t *testing.T) {
	a, tt := newContainersApp(t, &fakeEngine{host: "unix:///x"})
	a.engine = nil
	click(t, tt, "Run container")
	a.create.Image.Set("alpine:latest")
	tt.Frame()
	click(t, tt, "Create container")
	if a.create.Err.Get() != "Docker is not configured: no engine is available." || !tt.HasText(a.create.Err.Get()) {
		t.Fatalf("err=%q texts=%v", a.create.Err.Get(), tt.Texts())
	}
	if !a.create.Open.Get() || a.create.Running.Get() {
		t.Fatalf("dialog state: %+v", a.create)
	}
}

func TestCreateFormStaysOpenWhileRunning(t *testing.T) {
	sched := &manualScheduler{}
	release := make(chan struct{})
	engine := &fakeEngine{
		host: "unix:///x",
		create: func(_ context.Context, _ docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			<-release
			return docker.ContainerCreateResult{ID: "newid"}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	defer a.markClosed()
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	click(t, tt, "Run container")
	a.create.Image.Set("alpine:latest")
	tt.Frame()
	click(t, tt, "Create container")
	if !a.create.Running.Get() || !a.create.Open.Get() {
		t.Fatalf("create state: %+v", a.create)
	}
	// Escape must not dismiss the form while a create is in flight.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.create.Open.Get() {
		t.Fatal("create form closed while a create was running")
	}
	close(release)
}

func TestCreateStaleResultAcrossReopenDropped(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///x",
		create: func(_ context.Context, spec docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			if spec.Name == "first" {
				return docker.ContainerCreateResult{ID: "firstid"}, nil
			}
			return docker.ContainerCreateResult{ID: "secondid"}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	defer a.markClosed()

	a.openCreateForm()
	a.create.Image.Set("alpine")
	a.create.Name.Set("first")
	a.createContainer() // generation 1, job 0

	a.openCreateForm() // reopening resets the form but not the generation
	a.create.Image.Set("alpine")
	a.create.Name.Set("second")
	a.createContainer() // generation 2, job 1

	sched.runJob(1) // second completes first
	sched.runPosts()
	if a.detail.ID.Get() != "secondid" {
		t.Fatalf("second create detail ID = %q", a.detail.ID.Get())
	}
	sched.runJob(0) // stale first completes late
	sched.runPosts()
	if a.detail.ID.Get() != "secondid" {
		t.Fatalf("stale first create overwrote second: detail.ID=%q", a.detail.ID.Get())
	}
}

func TestCreateReopenBeforeResubmitDropsInFlightResult(t *testing.T) {
	sched := &manualScheduler{}
	release := make(chan struct{})
	engine := &fakeEngine{
		host: "unix:///x",
		create: func(_ context.Context, _ docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			<-release
			return docker.ContainerCreateResult{ID: "oldid"}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	defer a.markClosed()

	a.openCreateForm()
	a.create.Image.Set("alpine")
	a.create.Name.Set("old")
	a.createContainer() // in flight; its generation must be invalidated by reopen
	if !a.create.Running.Get() {
		t.Fatal("create not marked running")
	}

	a.openCreateForm() // reopen resets the form and invalidates the in-flight request
	if a.create.Running.Get() || a.create.Image.Get() != "" || a.create.Name.Get() != "" {
		t.Fatalf("reopened form not fresh: %+v", a.create)
	}

	close(release)
	sched.runJob(0)
	sched.runPosts()

	// The stale completion must not clobber the fresh form or navigate away.
	if !a.create.Open.Get() || a.create.Running.Get() || a.create.Image.Get() != "" || a.create.Name.Get() != "" {
		t.Fatalf("stale create clobbered the reopened form: %+v", a.create)
	}
	if a.Page() != pageContainers || a.detail.ID.Get() != "" {
		t.Fatalf("stale create navigated away: page=%q detail.ID=%q", a.Page(), a.detail.ID.Get())
	}
}

func TestCreateAutoStartFailureKeepsContainerAndOffersStart(t *testing.T) {
	const newID = "c4cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		inspect: func(_ context.Context, id string) (container.InspectResponse, error) {
			ins := sampleInspect(false) // not running
			ins.ID = id
			return ins, nil
		},
		logs: func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("")), nil
		},
		create: func(context.Context, docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			return docker.ContainerCreateResult{
				ID:       newID,
				StartErr: &docker.Error{Op: "Start", Kind: docker.KindConflict, Host: "unix:///var/run/docker.sock", Message: "Docker refused the request: image is not available"},
			}, nil
		},
	}
	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()
	click(t, tt, "Run container")
	click(t, tt, "Image")
	tt.Type("alpine:latest")
	tt.Frame()
	click(t, tt, "Create container")

	if a.create.Open.Get() || a.create.Running.Get() {
		t.Fatalf("dialog state after start failure: %+v", a.create)
	}
	if a.Page() != pageDetail || a.detail.ID.Get() != newID {
		t.Fatalf("page=%q detail.ID=%q, want detail of %q", a.Page(), a.detail.ID.Get(), newID)
	}
	if !a.notice.Get().err || !strings.Contains(a.notice.Get().text, "could not be started") {
		t.Fatalf("notice = %+v", a.notice.Get())
	}
	if !tt.HasText("Start") {
		t.Fatalf("detail should offer Start for the stopped container; texts: %v", tt.Texts())
	}
}
