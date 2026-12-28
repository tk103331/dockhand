package app

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"dockhand/internal/docker"
)

const execContainerID = "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func quietLogsEngine() *fakeEngine {
	return detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("")), nil
	})
}

func TestDetailExecRunsAndShowsOutput(t *testing.T) {
	var gotID string
	var gotCmd []string
	var gotTTY bool
	called := false
	engine := quietLogsEngine()
	engine.exec = func(_ context.Context, id string, cmd []string, tty bool) (docker.ExecResult, error) {
		called = true
		gotID, gotCmd, gotTTY = id, append([]string(nil), cmd...), tty
		return docker.ExecResult{Output: "hi\n", ExitCode: 0}, nil
	}
	a, tt := newContainersApp(t, engine)
	openDetail(t, a, tt)
	for _, want := range []string{"Exec", "Command", "Run"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	click(t, tt, "Command")
	tt.Type("echo hi")
	tt.Frame()
	click(t, tt, "Run")
	if !called {
		t.Fatal("Engine.Exec was not called")
	}
	if gotID != execContainerID || !slices.Equal(gotCmd, []string{"echo", "hi"}) || gotTTY {
		t.Fatalf("Exec(id=%q, cmd=%v, tty=%v)", gotID, gotCmd, gotTTY)
	}
	if !a.detail.exec.HasResult || a.detail.exec.ExitCode != 0 || a.detail.exec.Output != "hi\n" || a.detail.exec.Running {
		t.Fatalf("exec state = %+v", a.detail.exec)
	}
	for _, want := range []string{"Exit code 0", "hi"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestDetailExecNonZeroExit(t *testing.T) {
	engine := quietLogsEngine()
	engine.exec = func(context.Context, string, []string, bool) (docker.ExecResult, error) {
		return docker.ExecResult{Output: "oops\n", ExitCode: 2}, nil
	}
	a, tt := newContainersApp(t, engine)
	openDetail(t, a, tt)
	click(t, tt, "Command")
	tt.Type("false")
	tt.Frame()
	click(t, tt, "Run")
	if a.detail.exec.ExitCode != 2 || !a.detail.exec.HasResult {
		t.Fatalf("exec state = %+v", a.detail.exec)
	}
	for _, want := range []string{"Exit code 2", "oops"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestDetailExecEngineErrorShownInline(t *testing.T) {
	const msg = "Docker refused the request: container is not running"
	engine := quietLogsEngine()
	engine.exec = func(context.Context, string, []string, bool) (docker.ExecResult, error) {
		return docker.ExecResult{}, &docker.Error{Op: "Exec", Kind: docker.KindConflict, Host: "unix:///x", Message: msg}
	}
	a, tt := newContainersApp(t, engine)
	openDetail(t, a, tt)
	click(t, tt, "Command")
	tt.Type("ls")
	tt.Frame()
	click(t, tt, "Run")
	if a.detail.exec.Err != msg || a.detail.exec.HasResult || a.detail.exec.Running {
		t.Fatalf("exec state = %+v", a.detail.exec)
	}
	if !tt.HasText(msg) {
		t.Fatalf("engine error not shown inline; texts: %v", tt.Texts())
	}
}

func TestDetailExecEmptyCommand(t *testing.T) {
	called := false
	engine := quietLogsEngine()
	engine.exec = func(context.Context, string, []string, bool) (docker.ExecResult, error) {
		called = true
		return docker.ExecResult{}, nil
	}
	a, tt := newContainersApp(t, engine)
	openDetail(t, a, tt)
	click(t, tt, "Command")
	tt.Type("   ")
	tt.Frame()
	click(t, tt, "Run")
	if called {
		t.Fatal("Engine.Exec called for an empty command")
	}
	if a.detail.exec.Err != "Enter a command to run." || !tt.HasText("Enter a command to run.") {
		t.Fatalf("state=%+v texts=%v", a.detail.exec, tt.Texts())
	}
}

func TestDetailExecResultDiscardedAfterLeaving(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///x",
		exec: func(context.Context, string, []string, bool) (docker.ExecResult, error) {
			return docker.ExecResult{Output: "late\n", ExitCode: 0}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.page = pageDetail
	a.detail = detailState{ID: execContainerID}
	a.detail.exec.Cmd = "echo late"
	a.runExec()
	if len(sched.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(sched.jobs))
	}
	a.stopDetailActivity()
	sched.runJob(0)
	sched.runPosts()
	if a.detail.exec.HasResult || a.detail.exec.Running {
		t.Fatalf("stale exec result applied: %+v", a.detail.exec)
	}
}
