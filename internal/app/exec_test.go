package app

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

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
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	for _, want := range []string{"Exec", "Command", "Run"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	click(t, tt, "Command")
	tt.Type("echo hi")
	tt.Frame()
	click(t, tt, "Run")
	p.until(t, "exec finished", func() bool { return !a.detail.exec.Running.Get() })
	tt.Frame()
	if !called {
		t.Fatal("Engine.Exec was not called")
	}
	if gotID != execContainerID || !slices.Equal(gotCmd, []string{"echo", "hi"}) || gotTTY {
		t.Fatalf("Exec(id=%q, cmd=%v, tty=%v)", gotID, gotCmd, gotTTY)
	}
	if !a.detail.exec.HasResult.Get() || a.detail.exec.ExitCode.Get() != 0 || a.detail.exec.Output.Get() != "hi\n" || a.detail.exec.Running.Get() {
		t.Fatalf("exec state = %+v", a.detail.exec)
	}
	for _, want := range []string{"Exit code 0", "hi"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestCompactExecTruncatedOutputVisible(t *testing.T) {
	engine := quietLogsEngine()
	output := strings.Repeat("command output\n", 40)
	engine.exec = func(context.Context, string, []string, bool) (docker.ExecResult, error) {
		return docker.ExecResult{Output: output, Truncated: true}, nil
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	a.detail.stats.State.Set(LoadLoaded)
	a.detail.stats.Points.Set([]float64{10, 20})
	a.notice.Set(notice{text: "Created container web."})
	tt.Resize(760, 520)
	a.detail.exec.Cmd.Set("ls")
	a.runExec()
	p.until(t, "exec finished", func() bool { return a.detail.exec.HasResult.Get() })
	tt.Frame()
	tt.Advance(time.Second)
	stats, ok := tt.Find("Stats")
	if !ok {
		t.Fatal("missing stats heading")
	}
	tt.Scroll(stats.Center(), 0, 600)
	tt.Advance(time.Second)
	for _, label := range []string{"Created container web.", "Exit code 0", "Output was truncated; only the first part is shown.", "Command output"} {
		if node, ok := tt.AccessNamed(label); !ok || node.Offscreen || node.Bounds.H < node.UnclippedBounds.H-1 {
			t.Errorf("%q is not visible: %v", label, node.Bounds)
		}
	}
	if text, ok := tt.AccessNamed(strings.TrimSpace(output)); !ok || text.Bounds.H < 40 {
		t.Fatalf("expected several visible output lines, got bounds %v", text.Bounds)
	}
}

func TestDetailExecNonZeroExit(t *testing.T) {
	engine := quietLogsEngine()
	engine.exec = func(context.Context, string, []string, bool) (docker.ExecResult, error) {
		return docker.ExecResult{Output: "oops\n", ExitCode: 2}, nil
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Command")
	tt.Type("false")
	tt.Frame()
	click(t, tt, "Run")
	p.until(t, "exec finished", func() bool { return !a.detail.exec.Running.Get() })
	tt.Frame()
	if a.detail.exec.ExitCode.Get() != 2 || !a.detail.exec.HasResult.Get() {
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
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Command")
	tt.Type("ls")
	tt.Frame()
	click(t, tt, "Run")
	p.until(t, "exec finished", func() bool { return !a.detail.exec.Running.Get() })
	tt.Frame()
	if a.detail.exec.Err.Get() != msg || a.detail.exec.HasResult.Get() || a.detail.exec.Running.Get() {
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
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Command")
	tt.Type("   ")
	tt.Frame()
	click(t, tt, "Run")
	if called {
		t.Fatal("Engine.Exec called for an empty command")
	}
	if a.detail.exec.Err.Get() != "Enter a command to run." || !tt.HasText("Enter a command to run.") {
		t.Fatalf("state=%+v texts=%v", a.detail.exec, tt.Texts())
	}
}

func TestDetailExecCommandSyntaxErrorShownBeforeDocker(t *testing.T) {
	called := false
	engine := quietLogsEngine()
	engine.exec = func(context.Context, string, []string, bool) (docker.ExecResult, error) {
		called = true
		return docker.ExecResult{}, nil
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Command")
	tt.Type("echo hi\\")
	tt.Frame()
	click(t, tt, "Run")
	if called {
		t.Fatal("Engine.Exec called for a command with a dangling escape")
	}
	if !strings.Contains(a.detail.exec.Err.Get(), "dangling backslash") || !tt.HasText(a.detail.exec.Err.Get()) {
		t.Fatalf("syntax error not shown inline: err=%q texts=%v", a.detail.exec.Err.Get(), tt.Texts())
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
	a.page.Set(pageDetail)
	a.detail = newDetailState()
	a.detail.ID.Set(execContainerID)
	a.detail.exec.Cmd.Set("echo late")
	a.runExec()
	if len(sched.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(sched.jobs))
	}
	a.stopDetailActivity()
	sched.runJob(0)
	sched.runPosts()
	if a.detail.exec.HasResult.Get() || a.detail.exec.Running.Get() {
		t.Fatalf("stale exec result applied: %+v", a.detail.exec)
	}
}

func TestDetailExecCanceledOnNavigateAway(t *testing.T) {
	sched := &manualScheduler{}
	var execCtx context.Context
	engine := &fakeEngine{
		host: "unix:///x",
		exec: func(ctx context.Context, _ string, _ []string, _ bool) (docker.ExecResult, error) {
			execCtx = ctx
			<-ctx.Done()
			return docker.ExecResult{}, ctx.Err()
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.page.Set(pageDetail)
	a.detail = newDetailState()
	a.detail.ID.Set(execContainerID)
	a.detail.exec.Cmd.Set("sleep 30")
	a.runExec()
	if len(sched.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(sched.jobs))
	}
	a.stopDetailActivity() // navigate away tears down the detail view
	sched.runJob(0)
	sched.runPosts()
	if execCtx == nil || execCtx.Err() == nil {
		t.Fatal("exec context not canceled on navigate away")
	}
	if a.detail.exec.Running.Get() || a.detail.exec.HasResult.Get() {
		t.Fatalf("exec state after teardown = %+v", a.detail.exec)
	}
}

func TestDetailExecCanceledOnWindowClose(t *testing.T) {
	sched := &manualScheduler{}
	var execCtx context.Context
	engine := &fakeEngine{
		host: "unix:///x",
		exec: func(ctx context.Context, _ string, _ []string, _ bool) (docker.ExecResult, error) {
			execCtx = ctx
			<-ctx.Done()
			return docker.ExecResult{}, ctx.Err()
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.page.Set(pageDetail)
	a.detail = newDetailState()
	a.detail.ID.Set(execContainerID)
	a.detail.exec.Cmd.Set("sleep 30")
	a.runExec()
	a.markClosed()
	sched.runJob(0)
	sched.runPosts()
	if execCtx == nil || execCtx.Err() == nil {
		t.Fatal("exec context not canceled on window close")
	}
}

func TestExecStaleResultAcrossReopenDropped(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host: "unix:///x",
		exec: func(_ context.Context, _ string, cmd []string, _ bool) (docker.ExecResult, error) {
			if cmd[0] == "A" {
				return docker.ExecResult{Output: "A", ExitCode: 0}, nil
			}
			return docker.ExecResult{Output: "B", ExitCode: 0}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	defer a.markClosed()

	a.openContainer(execContainerID, "web") // jobs[0]=inspect
	a.detail.exec.Cmd.Set("A")
	a.runExec()                             // jobs[1]=exec A
	a.openContainer(execContainerID, "web") // reopen: jobs[2]=inspect
	a.detail.exec.Cmd.Set("B")
	a.runExec() // jobs[3]=exec B

	sched.runJob(3) // B completes first
	sched.runPosts()
	if a.detail.exec.Output.Get() != "B" || !a.detail.exec.HasResult.Get() {
		t.Fatalf("B result = %+v", a.detail.exec)
	}
	sched.runJob(1) // stale A completes late
	sched.runPosts()
	if a.detail.exec.Output.Get() != "B" {
		t.Fatalf("stale A result overwrote B after reopening: %+v", a.detail.exec)
	}
}
