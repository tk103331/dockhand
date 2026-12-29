package docker

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestExecNonTTYDemuxesOutputAndReturnsExitCode(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	cmd := []string{"sh", "-c", "echo hi; echo oops >&2; exit 7"}
	res, err := c.Exec(context.Background(), "c1", cmd, false)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if res.ExitCode != 7 {
		t.Fatalf("ExitCode = %d, want 7", res.ExitCode)
	}
	if res.Output != "hi\noops\n" {
		t.Fatalf("Output = %q, want %q", res.Output, "hi\noops\n")
	}
	for _, want := range []string{
		"POST /v1.56/containers/c1/exec",
		"POST /v1.56/exec/exec1/start",
		"GET /v1.56/exec/exec1/json",
	} {
		if !d.hasRequest(want, "") {
			t.Errorf("missing request %q; requests: %v", want, d.full)
		}
	}
	var createReq container.ExecCreateRequest
	if err := json.Unmarshal(d.body(), &createReq); err != nil {
		t.Fatalf("decode exec create body: %v (%s)", err, d.body())
	}
	if createReq.Tty {
		t.Error("ExecCreate Tty = true for non-TTY exec")
	}
	if !createReq.AttachStdout || !createReq.AttachStderr || createReq.AttachStdin {
		t.Errorf("attach flags = stdout:%v stderr:%v stdin:%v", createReq.AttachStdout, createReq.AttachStderr, createReq.AttachStdin)
	}
	if len(createReq.Cmd) != len(cmd) || createReq.Cmd[0] != "sh" {
		t.Errorf("Cmd = %v, want %v", createReq.Cmd, cmd)
	}
}

func TestExecTTYReturnsRawOutput(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	res, err := c.Exec(context.Background(), "ctty", []string{"sh"}, true)
	if err != nil {
		t.Fatalf("Exec(tty): %v", err)
	}
	if res.Output != "tty output\n" || res.ExitCode != 0 {
		t.Fatalf("Exec(tty) = %+v", res)
	}
	if !d.hasRequest("POST /v1.56/exec/exectty/start", "") {
		t.Fatalf("missing attach request; requests: %v", d.seen())
	}
	var createReq container.ExecCreateRequest
	if err := json.Unmarshal(d.body(), &createReq); err != nil {
		t.Fatalf("decode exec create body: %v", err)
	}
	if !createReq.Tty {
		t.Error("ExecCreate Tty = false for TTY exec")
	}
}

func TestExecCancelClosesHijackedConnection(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errc := make(chan error, 1)
	go func() {
		_, err := c.Exec(ctx, "cslow", []string{"sleep", "30"}, false)
		errc <- err
	}()

	select {
	case <-d.execSlowStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("exec never attached to the daemon")
	}
	cancel()

	select {
	case err := <-errc:
		if KindOf(err) != KindCanceled {
			t.Fatalf("Exec after cancel = %v (kind %v), want canceled", err, KindOf(err))
		}
		if de, ok := AsError(err); !ok || de.Op != "Exec" {
			t.Fatalf("Exec after cancel error = %#v, want *Error with Op Exec", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Exec did not return after context cancel")
	}

	select {
	case <-d.execSlowClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("hijacked exec connection was not closed after cancel")
	}
}

func TestExecCapsOutputAndSetsTruncated(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	res, err := c.Exec(context.Background(), "cbig", []string{"yes"}, false)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if !res.Truncated {
		t.Fatal("Truncated = false for output exceeding maxExecOutput")
	}
	if len(res.Output) != maxExecOutput {
		t.Fatalf("Output length = %d, want capped at %d", len(res.Output), maxExecOutput)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
}

func TestExecWaitsForCompletionBeforeTrustingExitCode(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	res, err := c.Exec(context.Background(), "crunning", []string{"sh"}, false)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	// The first ExecInspect reports Running=true with a default exit code 0;
	// Exec must poll until the real exit code 5 is available.
	if res.ExitCode != 5 {
		t.Fatalf("ExitCode = %d, want 5 (not the Running=true default 0)", res.ExitCode)
	}
	if res.Truncated {
		t.Fatal("Truncated = true for a small exec output")
	}
	inspects := 0
	for _, req := range d.seen() {
		if req == "GET /v1.56/exec/execrunning/json" {
			inspects++
		}
	}
	if inspects < 2 {
		t.Fatalf("ExecInspect called %d times, want at least 2", inspects)
	}
}

func TestExecRejectsMissingExecIdentity(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	_, err := c.Exec(context.Background(), "cempty", []string{"sh"}, false)
	if err == nil {
		t.Fatal("Exec(cempty) succeeded, want an error for an inspect with no exec identity")
	}
	if de, ok := AsError(err); !ok || de.Op != "Exec" || de.Kind != KindUnknown {
		t.Fatalf("Exec(cempty) = %#v, want a typed unknown exec error", err)
	}
}

func TestExecRejectsMismatchedExecIdentity(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	_, err := c.Exec(context.Background(), "cmismatch", []string{"sh"}, false)
	if err == nil {
		t.Fatal("Exec(cmismatch) succeeded, want an error for a mismatched exec identity")
	}
	if de, ok := AsError(err); !ok || de.Op != "Exec" || de.Kind != KindUnknown {
		t.Fatalf("Exec(cmismatch) = %#v, want a typed unknown exec error", err)
	}
}

func TestExecInvalidArguments(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	ctx := context.Background()

	if _, err := c.Exec(ctx, "", []string{"echo"}, false); KindOf(err) != KindInvalid {
		t.Fatalf("Exec(empty id) kind = %v", KindOf(err))
	}
	if _, err := c.Exec(ctx, "c1", nil, false); KindOf(err) != KindInvalid {
		t.Fatalf("Exec(empty cmd) kind = %v", KindOf(err))
	}
	_, err := c.Exec(ctx, "missing", []string{"echo"}, false)
	de, ok := AsError(err)
	if !ok || de.Op != "Exec" || de.Kind != KindNotFound || !strings.Contains(de.Message, "No such container: missing") {
		t.Fatalf("Exec(missing) = %#v", err)
	}
	if d.hasRequest("POST /v1.56/containers/c1/exec", "") {
		t.Error("empty command was sent to the daemon")
	}
}
