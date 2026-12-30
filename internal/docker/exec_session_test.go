package docker

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestExecInteractiveTTYAndResize(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	s, err := c.ExecInteractive(t.Context(), "ctty", []string{"/bin/sh"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var req container.ExecCreateRequest
	if err = json.Unmarshal(d.body(), &req); err != nil {
		t.Fatal(err)
	}
	if !req.Tty || !req.AttachStdin || !req.AttachStdout || !req.AttachStderr || req.ConsoleSize == nil || *req.ConsoleSize != [2]uint{24, 80} || !slices.Equal(req.Cmd, []string{"/bin/sh"}) || len(req.Env) == 0 || !strings.HasPrefix(req.Env[0], "DOCKHAND_SESSION=") {
		t.Fatalf("create request: %+v", req)
	}
	if err = s.Resize(125, 37); err != nil {
		t.Fatal(err)
	}
	if !d.hasRequest("POST /v1.56/exec/exectty/resize", "h=37&w=125") {
		t.Fatalf("missing resize: %v", d.seen())
	}
	out, err := io.ReadAll(s)
	if err != nil || string(out) != "tty output\n" {
		t.Fatalf("raw output: %q, %v", out, err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if code, err := s.Wait(); err != nil || code != 0 {
		t.Fatalf("wait after close: %d, %v", code, err)
	}
}

func TestExecInteractiveWaitAndIdentity(t *testing.T) {
	for _, id := range []string{"crunning", "cempty", "cmismatch"} {
		t.Run(id, func(t *testing.T) {
			c, _ := newFakeClient(t, "1.56")
			s, err := c.ExecInteractive(t.Context(), id, []string{"sh"})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if _, err = io.Copy(io.Discard, s); err != nil {
				t.Fatal(err)
			}
			code, err := s.Wait()
			if id == "crunning" {
				if err != nil || code != 5 {
					t.Fatalf("wait: %d, %v", code, err)
				}
			} else if KindOf(err) != KindUnknown || code != -1 {
				t.Fatalf("invalid identity accepted: %d, %v", code, err)
			}
		})
	}
}

func TestExecInteractiveInvalidArguments(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	for _, a := range []struct {
		id  string
		cmd []string
	}{{"", []string{"sh"}}, {"c1", nil}, {"c1", []string{" "}}} {
		if _, err := c.ExecInteractive(t.Context(), a.id, a.cmd); KindOf(err) != KindInvalid {
			t.Fatalf("args %+v: %v", a, err)
		}
	}
}

func TestExecInteractiveCancelUnblocksReader(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, err := c.ExecInteractive(ctx, "cslow", []string{"sh"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(s, "echo hi\r"); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, s); close(done) }()
	cancel()
	for _, ch := range []chan struct{}{done, d.execSlowClosed} {
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("connection stayed open after cancellation")
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// Exercise the real hijacked TTY, including a foreground read that consumes
// Ctrl-D instead of exiting the shell. Only the session under test is closed.
func TestLiveExecInteractive(t *testing.T) {
	if os.Getenv("DOCKHAND_LIVE") != "1" {
		t.Skip("set DOCKHAND_LIVE=1 to use local Docker")
	}
	const target = "mydb-local-redis"
	c := New(Options{})
	defer c.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	ins, err := c.Inspect(ctx, target)
	if IsNotFound(err) {
		t.Skip("no local Redis test container")
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"exit", "close", "cancel during read"} {
		t.Run(action, func(t *testing.T) {
			sessionCtx, stop := context.WithCancel(ctx)
			defer stop()
			s, err := c.ExecInteractive(sessionCtx, ins.ID, []string{"/bin/sh"})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err = s.Resize(100, 30); err != nil {
				t.Fatal(err)
			}
			cmd := "echo hi\n"
			switch action {
			case "exit":
				cmd += "exit\n"
			case "cancel during read":
				cmd = "echo hi; read answer\n"
			}
			if _, err = io.WriteString(s, cmd); err != nil {
				t.Fatal(err)
			}
			var output strings.Builder
			buf := make([]byte, 1024)
			for !strings.Contains(output.String(), "\nhi\r\n") {
				n, err := s.Read(buf)
				output.Write(buf[:n])
				if err != nil {
					t.Fatalf("shell output: %q, %v", output.String(), err)
				}
			}
			if action == "exit" {
				if _, err = io.Copy(io.Discard, s); err != nil {
					t.Fatal(err)
				}
				if code, err := s.Wait(); err != nil || code != 0 {
					t.Fatalf("exit: %d, %v", code, err)
				}
			} else if action == "cancel during read" {
				stop()
			}
			if err = s.Close(); err != nil {
				t.Fatal(err)
			}
			sess := s.(*execSession)
			result, err := c.inspectExec(ctx, interactiveOp, sess.id)
			if err != nil || result.Running {
				t.Fatalf("stray exec: %+v, %v", result, err)
			}
			t.Logf("%s echo hi: exit=%d running=%v", target, result.ExitCode, result.Running)
		})
	}
}
