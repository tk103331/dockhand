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
	if !a.create.Open || !tt.HasText("Create container") || !tt.HasText("Auto-start") {
		t.Fatalf("create dialog not shown: open=%v texts=%v", a.create.Open, tt.Texts())
	}
	if !a.create.AutoStart {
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
	click(t, tt, "Environment variables")
	tt.Type("A=1\nB=2")
	tt.Frame()
	click(t, tt, "Port mappings")
	tt.Type("8080:80\n9090:90/udp")
	tt.Frame()
	if a.create.Image != "alpine:latest" || a.create.Name != "myalpine" ||
		a.create.Command != "sleep 60" || a.create.Env != "A=1\nB=2" || a.create.Ports != "8080:80\n9090:90/udp" {
		t.Fatalf("form fields = %+v", a.create)
	}
	click(t, tt, "Auto-start") // uncheck
	if a.create.AutoStart {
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
	if a.create.Open || a.create.Err != "" || a.create.Running {
		t.Fatalf("dialog after create: %+v", a.create)
	}
	if a.Page() != pageDetail || a.detail.ID != newID {
		t.Fatalf("page=%q detail.ID=%q, want detail of %q", a.Page(), a.detail.ID, newID)
	}
	if a.notice.text != "Created container myalpine." || !tt.HasText("Created container myalpine.") {
		t.Fatalf("notice = %+v texts=%v", a.notice, tt.Texts())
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
	if a.create.Err != "An image is required." || !tt.HasText("An image is required.") || !a.create.Open {
		t.Fatalf("empty image: err=%q open=%v texts=%v", a.create.Err, a.create.Open, tt.Texts())
	}

	a.create.Image = "nope:latest"
	a.create.Ports = "8080"
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 0 || !strings.Contains(a.create.Err, `port mapping line 1 "8080" is not valid: expected host:container`) || !tt.HasText(a.create.Err) {
		t.Fatalf("bad port: err=%q calls=%d texts=%v", a.create.Err, createCalls, tt.Texts())
	}

	a.create.Ports = ""
	a.create.Env = "BAD"
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 0 || !strings.Contains(a.create.Err, `environment line 1 "BAD" is not valid: expected KEY=value`) || !tt.HasText(a.create.Err) {
		t.Fatalf("bad env: err=%q calls=%d", a.create.Err, createCalls)
	}

	a.create.Env = ""
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 1 {
		t.Fatalf("ContainerCreate calls = %d, want 1", createCalls)
	}
	if a.create.Err != errMsg || !tt.HasText(errMsg) {
		t.Fatalf("engine error not shown inline: err=%q texts=%v", a.create.Err, tt.Texts())
	}
	if !a.create.Open || a.create.Running {
		t.Fatalf("dialog after engine error: %+v", a.create)
	}

	// Cancel closes the dialog without creating anything else.
	click(t, tt, "Cancel")
	if a.create.Open || a.create.Err != "" || tt.HasText("Create container") {
		t.Fatalf("after Cancel: open=%v err=%q texts=%v", a.create.Open, a.create.Err, tt.Texts())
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
	a.create.Image = "alpine:latest"
	a.create.Command = `echo hi\`
	tt.Frame()
	click(t, tt, "Create container")
	if createCalls != 0 {
		t.Fatal("ContainerCreate called for a command with a dangling escape")
	}
	if !strings.Contains(a.create.Err, "dangling backslash") || !tt.HasText(a.create.Err) {
		t.Fatalf("command syntax error not shown inline: err=%q texts=%v", a.create.Err, tt.Texts())
	}
}

func TestCreateFormNilEngineShowsInlineError(t *testing.T) {
	a, tt := newContainersApp(t, &fakeEngine{host: "unix:///x"})
	a.engine = nil
	click(t, tt, "Run container")
	a.create.Image = "alpine:latest"
	tt.Frame()
	click(t, tt, "Create container")
	if a.create.Err != "Docker is not configured: no engine is available." || !tt.HasText(a.create.Err) {
		t.Fatalf("err=%q texts=%v", a.create.Err, tt.Texts())
	}
	if !a.create.Open || a.create.Running {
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
	a.create.Image = "alpine:latest"
	tt.Frame()
	click(t, tt, "Create container")
	if !a.create.Running || !a.create.Open {
		t.Fatalf("create state: %+v", a.create)
	}
	// Escape must not dismiss the form while a create is in flight.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.create.Open {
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
	a.create.Image = "alpine"
	a.create.Name = "first"
	a.createContainer() // generation 1, job 0

	a.openCreateForm() // reopening resets the form but not the generation
	a.create.Image = "alpine"
	a.create.Name = "second"
	a.createContainer() // generation 2, job 1

	sched.runJob(1) // second completes first
	sched.runPosts()
	if a.detail.ID != "secondid" {
		t.Fatalf("second create detail ID = %q", a.detail.ID)
	}
	sched.runJob(0) // stale first completes late
	sched.runPosts()
	if a.detail.ID != "secondid" {
		t.Fatalf("stale first create overwrote second: detail.ID=%q", a.detail.ID)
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
	a.create.Image = "alpine"
	a.create.Name = "old"
	a.createContainer() // in flight; its generation must be invalidated by reopen
	if !a.create.Running {
		t.Fatal("create not marked running")
	}

	a.openCreateForm() // reopen resets the form and invalidates the in-flight request
	if a.create.Running || a.create.Image != "" || a.create.Name != "" {
		t.Fatalf("reopened form not fresh: %+v", a.create)
	}

	close(release)
	sched.runJob(0)
	sched.runPosts()

	// The stale completion must not clobber the fresh form or navigate away.
	if !a.create.Open || a.create.Running || a.create.Image != "" || a.create.Name != "" {
		t.Fatalf("stale create clobbered the reopened form: %+v", a.create)
	}
	if a.Page() != pageContainers || a.detail.ID != "" {
		t.Fatalf("stale create navigated away: page=%q detail.ID=%q", a.Page(), a.detail.ID)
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

	if a.create.Open || a.create.Running {
		t.Fatalf("dialog state after start failure: %+v", a.create)
	}
	if a.Page() != pageDetail || a.detail.ID != newID {
		t.Fatalf("page=%q detail.ID=%q, want detail of %q", a.Page(), a.detail.ID, newID)
	}
	if !a.notice.err || !strings.Contains(a.notice.text, "could not be started") {
		t.Fatalf("notice = %+v", a.notice)
	}
	if !tt.HasText("Start") {
		t.Fatalf("detail should offer Start for the stopped container; texts: %v", tt.Texts())
	}
}
