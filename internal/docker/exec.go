package docker

import (
	"bytes"
	"context"
	"io"
	"strings"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

// ExecResult is the combined output and exit code of a one-shot Exec.
type ExecResult struct {
	Output   string
	ExitCode int
}

// Exec implements Engine.
//
// It creates an exec in the container, attaches to it, reads the combined
// stdout/stderr stream (demultiplexed with stdcopy unless tty is true), then
// inspects the exit code. There is no default timeout: the caller's context
// bounds the command, and canceling it closes the hijacked connection. A
// non-zero exit code is reported in ExecResult, not as an error.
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

	var out bytes.Buffer
	var readErr error
	if tty {
		_, readErr = io.Copy(&out, attach.Reader)
	} else {
		_, readErr = stdcopy.StdCopy(&out, &out, attach.Reader)
	}
	if readErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ExecResult{}, c.wrap("Exec", ctxErr)
		}
		return ExecResult{}, c.wrap("Exec", readErr)
	}

	ins, err := c.cli.ExecInspect(ctx, create.ID, client.ExecInspectOptions{})
	if err != nil {
		return ExecResult{}, c.wrap("Exec", err)
	}
	return ExecResult{Output: out.String(), ExitCode: ins.ExitCode}, nil
}
