package docker

import (
	"bytes"
	"context"
	"io"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

// maxExecOutput caps how much combined stdout/stderr a one-shot Exec keeps.
// Output beyond the cap is still drained from the hijacked connection so the
// command can finish, but it is discarded rather than buffered in memory.
const maxExecOutput = 64 * 1024

// execPollInterval is how long Exec waits between completion checks once the
// output stream has been fully read and the exec is still running.
const execPollInterval = 50 * time.Millisecond

// ExecResult is the combined output and exit code of a one-shot Exec.
type ExecResult struct {
	Output   string
	ExitCode int
	// Truncated reports that Output exceeded maxExecOutput and was cut off.
	Truncated bool
}

// cappedBuffer is an io.Writer that keeps at most limit bytes and discards the
// rest, so a high-volume command cannot grow memory without bound. It always
// accepts the full write so the caller keeps draining the stream to the end.
type cappedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *cappedBuffer) Write(p []byte) (int, error) {
	if w.truncated {
		return len(p), nil
	}
	if room := w.limit - w.buf.Len(); room <= 0 {
		w.truncated = true
	} else if len(p) > room {
		_, _ = w.buf.Write(p[:room])
		w.truncated = true
	} else {
		_, _ = w.buf.Write(p)
	}
	return len(p), nil
}

func (w *cappedBuffer) String() string { return w.buf.String() }

// Exec implements Engine.
//
// It creates an exec in the container, attaches to it, reads the combined
// stdout/stderr stream (demultiplexed with stdcopy unless tty is true), then
// waits for the exec to finish and inspects the exit code. There is no default
// timeout: the caller's context bounds the command, and canceling it closes the
// hijacked connection. A non-zero exit code is reported in ExecResult, not as
// an error.
func (c *Client) Exec(ctx context.Context, containerID string, cmd []string, tty bool) (ExecResult, error) {
	ctx, cancel, e := c.prepareID(ctx, "Exec", containerID, 0)
	if e != nil {
		return ExecResult{}, e
	}
	defer cancel()
	if len(cmd) == 0 {
		return ExecResult{}, &Error{
			Op:      "Exec",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A command is required.",
		}
	}

	create, err := c.cli.ExecCreate(ctx, containerID, client.ExecCreateOptions{
		TTY:          tty,
		AttachStdout: true,
		AttachStderr: true,
		Cmd:          cmd,
	})
	if err != nil {
		return ExecResult{}, c.wrap("Exec", err)
	}
	if strings.TrimSpace(create.ID) == "" {
		return ExecResult{}, &Error{
			Op:      "Exec",
			Kind:    KindUnknown,
			Host:    c.host,
			Message: "The Docker daemon did not return an exec ID.",
		}
	}

	attach, err := c.cli.ExecAttach(ctx, create.ID, client.ExecAttachOptions{TTY: tty})
	if err != nil {
		return ExecResult{}, c.wrap("Exec", err)
	}
	// Always close the hijacked connection, including when ctx is canceled:
	// after the upgrade the connection is no longer tied to ctx, so a pending
	// read would otherwise block until the command finishes on its own.
	defer attach.Close()
	stop := context.AfterFunc(ctx, func() { attach.Close() })
	defer stop()

	out := &cappedBuffer{limit: maxExecOutput}
	var readErr error
	if tty {
		_, readErr = io.Copy(out, attach.Reader)
	} else {
		// Known limitation: moby's stdcopy allocates a whole frame before the
		// capped writer can discard it, so a single oversized frame briefly
		// costs its full size in memory. Frames are small in practice.
		_, readErr = stdcopy.StdCopy(out, out, attach.Reader)
	}
	if readErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ExecResult{}, c.wrap("Exec", ctxErr)
		}
		return ExecResult{}, c.wrap("Exec", readErr)
	}

	code, err := c.waitExec(ctx, "Exec", create.ID)
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Output: out.String(), ExitCode: code, Truncated: out.truncated}, nil
}

// The stream can end before the process exits. Docker reports a provisional
// zero while Running, so only trust a final result for the requested exec.
func (c *Client) waitExec(ctx context.Context, op, id string) (int, error) {
	for {
		ins, err := c.inspectExec(ctx, op, id)
		if err != nil {
			return -1, err
		}
		if !ins.Running {
			return ins.ExitCode, nil
		}
		select {
		case <-ctx.Done():
			return -1, c.wrap(op, ctx.Err())
		case <-time.After(execPollInterval):
		}
	}
}

func (c *Client) inspectExec(ctx context.Context, op, execID string) (client.ExecInspectResult, error) {
	ins, err := c.cli.ExecInspect(ctx, execID, client.ExecInspectOptions{})
	if err != nil {
		return client.ExecInspectResult{}, c.wrap(op, err)
	}
	switch id := strings.TrimSpace(ins.ID); {
	case id == "":
		// An inspected exec with no identity cannot be the exec we created;
		// a daemon returning {} must not be treated as a successful exit.
		return client.ExecInspectResult{}, &Error{
			Op:      op,
			Kind:    KindUnknown,
			Host:    c.host,
			Message: "The Docker daemon did not return an exec identity.",
		}
	case id != execID:
		return client.ExecInspectResult{}, &Error{
			Op:      op,
			Kind:    KindUnknown,
			Host:    c.host,
			Message: "The Docker daemon returned a mismatched exec identity.",
		}
	}
	return ins, nil
}
