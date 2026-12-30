package app

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

type testSession struct {
	*io.PipeReader
	output             *io.PipeWriter
	mu                 sync.Mutex
	input              strings.Builder
	cols, rows, closes int
	code               int
	waitErr            error
}

func newTestSession() *testSession {
	r, w := io.Pipe()
	return &testSession{PipeReader: r, output: w}
}
func (s *testSession) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.input.Write(p)
}
func (s *testSession) Resize(cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cols, s.rows = cols, rows
	return nil
}
func (s *testSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closes++
	return s.PipeReader.Close()
}
func (s *testSession) Wait() (int, error) { return s.code, s.waitErr }

func openShell(t *testing.T, s *testSession) (*App, *ui.Tester, *pumper) {
	t.Helper()
	if err := terminal.Load(); err != nil {
		t.Skipf("libghostty-vt unavailable: %v", err)
	}
	engine := quietLogsEngine()
	engine.interactive = func(_ context.Context, id string, cmd []string) (docker.ExecSession, error) {
		if id != execContainerID || !slices.Equal(cmd, []string{"/bin/sh"}) {
			t.Errorf("unexpected shell: %s %v", id, cmd)
		}
		return s, nil
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Shell")
	if !tt.HasText("Starting shell…") {
		t.Fatalf("no loading state: %v", tt.Texts())
	}
	p.until(t, "terminal", func() bool { return a.detail.shell.term.Get() != nil || a.detail.shell.err.Get() != "" })
	t.Cleanup(a.WaitForTerminals)
	if err := a.detail.shell.err.Get(); err != "" {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt, p
}

func TestShellInputOutputAndResize(t *testing.T) {
	s := newTestSession()
	a, tt, p := openShell(t, s)
	term := a.detail.shell.term.Get()
	var cols, rows int
	for i, size := range [][2]float32{{1040, 720}, {760, 520}, {1040, 720}} {
		tt.Resize(size[0], size[1])
		tt.Frame()
		tt.Frame()
		r, ok := tt.Find("Terminal")
		if !ok || r.W < 300 || r.H < 100 || r.X+r.W > size[0] || r.Y+r.H > size[1] || !tt.Focused("Terminal") {
			t.Fatalf("terminal at %v: %+v focused=%v", size, r, tt.Focused("Terminal"))
		}
		p.until(t, "resize forwarded", func() bool {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.cols == cols || s.rows == rows || s.cols == 0 || s.rows == 0 {
				return false
			}
			if i == 1 && (s.cols >= cols || s.rows >= rows) {
				return false
			}
			cols, rows = s.cols, s.rows
			return true
		})
		tt.Type([]string{"ec", "ho ", "hi"}[i])
	}
	tt.Key(0, ui.KeyEnter)
	p.until(t, "typed command", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return strings.Contains(s.input.String(), "echo hi\r")
	})
	if _, err := io.WriteString(s.output, "\x1b[32mhi\x1b[0m\r\n"); err != nil {
		t.Fatal(err)
	}
	p.until(t, "rendered output", func() bool { return strings.TrimSpace(term.Text()) == "hi" })
	click(t, tt, "Refresh")
	p.until(t, "refresh", func() bool { return a.detail.InspectState.Get() == LoadLoaded })
	tt.Frame()
	if term != a.detail.shell.term.Get() || !strings.Contains(term.Text(), "hi") {
		t.Fatal("refresh replaced the shell")
	}
}

func TestShellClosedOnLeave(t *testing.T) {
	for _, target := range []string{"Overview", "Images", "Back", "close"} {
		t.Run(target, func(t *testing.T) {
			s := newTestSession()
			a, tt, p := openShell(t, s)
			if target == "close" {
				a.markClosed()
			} else {
				click(t, tt, target)
			}
			p.until(t, "shell closed", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.closes == 1 })
			a.WaitForTerminals()
			p.step()
			tt.Frame()
			if a.detail.shell.term.Get() != nil || a.detail.shell.exit.Get() != nil || tt.HasText("Terminal") {
				t.Fatal("stale shell after leaving")
			}
		})
	}
}

func TestShellExitAndReconnect(t *testing.T) {
	for _, tc := range []struct {
		label string
		code  int
		err   error
	}{{"Exit code 0", 0, nil}, {"Exit code 7", 7, nil}, {"inspect failed", 0, errors.New("inspect failed")}} {
		t.Run(tc.label, func(t *testing.T) {
			s := newTestSession()
			s.code, s.waitErr = tc.code, tc.err
			a, tt, p := openShell(t, s)
			_, _ = io.WriteString(s.output, "final line\r\n")
			_ = s.output.Close()
			sh := &a.detail.shell
			p.until(t, "shell exit", func() bool { return sh.exit.Get() != nil || sh.err.Get() != "" })
			tt.Frame()
			if !tt.HasText(tc.label) || !strings.Contains(sh.term.Get().Text(), "final line") {
				t.Fatalf("exit lost: %v", tt.Texts())
			}
			next := newTestSession()
			a.engine.(*fakeEngine).interactive = func(context.Context, string, []string) (docker.ExecSession, error) { return next, nil }
			if tc.err != nil {
				click(t, tt, "Retry shell")
			} else {
				click(t, tt, "New shell")
			}
			p.until(t, "new shell", func() bool { return sh.term.Get() != nil })
			tt.Frame()
			if tt.HasText(tc.label) || !tt.Focused("Terminal") || strings.Contains(sh.term.Get().Text(), "final line") {
				t.Fatal("new shell retained previous session")
			}
		})
	}
}

func TestShellStartErrorAndRetry(t *testing.T) {
	engine := quietLogsEngine()
	var commands []string
	engine.interactive = func(_ context.Context, _ string, cmd []string) (docker.ExecSession, error) {
		commands = append(commands, cmd[0])
		if len(commands) == 1 {
			return nil, &docker.Error{Kind: docker.KindNotFound}
		}
		if len(commands) == 2 {
			return nil, &docker.Error{Kind: docker.KindConflict, Message: "shell refused"}
		}
		return nil, nil
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Shell")
	for _, want := range []string{"shell refused", "Docker returned no terminal connection."} {
		if !tt.HasText("Starting shell…") {
			t.Fatal("missing startup state")
		}
		p.until(t, "error", func() bool { return a.detail.shell.err.Get() != "" })
		tt.Frame()
		if !tt.HasText(want) || !tt.HasText("Retry shell") || tt.HasText("Terminal") {
			t.Fatalf("unexpected failure UI: %v", tt.Texts())
		}
		if len(commands) == 2 {
			click(t, tt, "Retry shell")
		}
	}
	if !slices.Equal(commands, []string{"/bin/sh", "sh", "/bin/sh"}) {
		t.Fatalf("commands: %v", commands)
	}
}

func TestShellLateStartupAfterReentry(t *testing.T) {
	engine := quietLogsEngine()
	s := newTestSession()
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	first := true
	engine.interactive = func(ctx context.Context, _ string, _ []string) (docker.ExecSession, error) {
		if first {
			first = false
			started <- ctx
			<-release
			return s, nil
		}
		return nil, errors.New("new session refused")
	}
	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)
	click(t, tt, "Shell")
	p.step()
	var ctx context.Context
	select {
	case ctx = <-started:
	case <-time.After(time.Second):
		t.Fatal("shell not started")
	}
	click(t, tt, "Overview")
	click(t, tt, "Shell")
	if ctx.Err() == nil {
		t.Fatal("startup not cancelled")
	}
	p.until(t, "second startup", func() bool { return a.detail.shell.err.Get() != "" })
	close(release)
	p.until(t, "discarded session closed", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.closes == 1 })
	tt.Frame()
	if !tt.HasText("new session refused") || a.detail.shell.term.Get() != nil {
		t.Fatalf("late startup replaced new session: %v", tt.Texts())
	}
}
