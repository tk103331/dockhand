package docker

import (
	"context"
	"crypto/rand"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// ExecSession is a raw Docker TTY. Drain output before Wait. Close is
// idempotent, stops the remote session and may perform Docker requests.
// Read, Write and Resize may be called concurrently from different
// goroutines (a terminal reads while the window writes keys and resizes);
// call Wait after the output is drained, not while reading.
type ExecSession interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	Wait() (int, error)
}

type execSession struct {
	client                *Client
	ctx                   context.Context
	container, id, marker string
	attach                client.ExecAttachResult
	stop                  func() bool
	waitTimeout           time.Duration
	once                  sync.Once
	done                  chan struct{}
	code                  int
	err                   error
}

const interactiveOp = "ExecInteractive"

const (
	// execCloseGrace bounds the first exit poll after a session is closed,
	// before Dockhand signals the session's processes.
	execCloseGrace = 350 * time.Millisecond
	// execCleanupTimeout bounds the inspect and stop requests that clean up
	// a session that ignored the terminal's EOF.
	execCleanupTimeout = 3 * time.Second
	// execKillWaitTimeout bounds the exit poll after the stop request. It is
	// separate from execCleanupTimeout so a slow cleanup cannot eat the wait
	// and leave the process alive.
	execKillWaitTimeout = 2 * time.Second
	// execWaitTimeout bounds Wait's exit poll once the output stream has
	// ended, so a daemon that keeps reporting Running cannot leave the UI
	// waiting forever for an exit code it will never report.
	execWaitTimeout = 5 * time.Second
)

func (c *Client) ExecInteractive(ctx context.Context, containerID string, cmd []string) (ExecSession, error) {
	ctx, cancel, e := c.prepareID(ctx, interactiveOp, containerID, 0)
	if e != nil {
		return nil, e
	}
	defer cancel()
	if len(cmd) == 0 || strings.TrimSpace(cmd[0]) == "" {
		return nil, &Error{Op: interactiveOp, Kind: KindInvalid, Host: c.host, Message: "A command is required."}
	}
	// Only bound the handshake. The TTY can stay open for hours.
	start, stop := context.WithTimeout(ctx, c.unaryTimeout())
	defer stop()
	size := client.ConsoleSize{Width: 80, Height: 24}
	marker := "DOCKHAND_SESSION=" + rand.Text()
	create, err := c.cli.ExecCreate(start, containerID, client.ExecCreateOptions{
		TTY: true, ConsoleSize: size, AttachStdin: true, AttachStdout: true, AttachStderr: true,
		Cmd: cmd, Env: []string{marker, "TERM=xterm-256color", "COLORTERM=truecolor"},
	})
	if err != nil {
		return nil, c.wrap(interactiveOp, err)
	}
	if strings.TrimSpace(create.ID) == "" {
		return nil, &Error{Op: interactiveOp, Kind: KindUnknown, Host: c.host, Message: "The Docker daemon did not return an exec ID."}
	}
	// Attach also starts the exec. If cancellation races the HTTP upgrade,
	// Docker may have started the process without returning a connection, so
	// clean up after any attach failure: the process outlives the socket.
	s := &execSession{client: c, ctx: ctx, container: containerID, id: create.ID, marker: marker, waitTimeout: execWaitTimeout, done: make(chan struct{})}
	s.attach, err = c.cli.ExecAttach(start, s.id, client.ExecAttachOptions{TTY: true, ConsoleSize: size})
	if err != nil {
		s.shutdown()
		return nil, c.wrap(interactiveOp, err)
	}
	s.stop = context.AfterFunc(ctx, s.shutdown)
	return s, nil
}

func (s *execSession) Read(p []byte) (int, error)  { return s.attach.Reader.Read(p) }
func (s *execSession) Write(p []byte) (int, error) { return s.attach.Conn.Write(p) }

func (s *execSession) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, s.client.unaryTimeout())
	defer cancel()
	_, err := s.client.cli.ExecResize(ctx, s.id, client.ExecResizeOptions{Width: uint(cols), Height: uint(rows)})
	return s.client.wrap(interactiveOp, err)
}

func (s *execSession) Wait() (int, error) {
	select {
	case <-s.done:
		// MyGo closes Conn before signaling terminal completion.
		return s.code, s.err
	default:
	}
	// The TTY can end before the process exits. Bound the exit poll: the
	// session's own context has no deadline, and a daemon that keeps
	// reporting Running would otherwise never give the UI an exit.
	timeout := s.waitTimeout
	if timeout <= 0 {
		timeout = execWaitTimeout
	}
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	return s.client.waitExec(ctx, interactiveOp, s.id)
}

func (s *execSession) Close() error {
	s.stop()
	s.shutdown()
	return s.err
}

func (s *execSession) shutdown() {
	s.once.Do(func() {
		defer close(s.done)
		// Closing a hijacked socket alone leaves an interactive shell alive.
		// Give a shell at its prompt EOF, without submitting pending input.
		if conn := s.attach.Conn; conn != nil {
			_ = conn.SetWriteDeadline(time.Now().Add(150 * time.Millisecond))
			_, _ = conn.Write([]byte{4})
			defer s.attach.Close()
		}
		grace, stop := context.WithTimeout(context.Background(), execCloseGrace)
		s.code, s.err = s.client.waitExec(grace, interactiveOp, s.id)
		stop()
		if KindOf(s.err) != KindTimeout {
			return
		}

		// ExecInspect's PID belongs to the daemon's namespace. Only signal
		// processes carrying this exec's unique marker inside the container.
		// The cleanup budget covers the inspect and stop requests only; the
		// wait for the process to die gets its own fresh deadline.
		ctx, cancel := context.WithTimeout(context.Background(), execCleanupTimeout)
		defer cancel()
		ins, err := s.client.inspectExec(ctx, interactiveOp, s.id)
		if err != nil {
			s.err = err
			return
		}
		if !ins.Running {
			s.code, s.err = ins.ExitCode, nil
			return
		}
		_, err = s.client.Exec(ctx, s.container, []string{"sh", "-c", stopMarkedSession, "sh", s.marker}, false)
		if err != nil {
			s.err = err
			return
		}
		deadline, stopWait := context.WithTimeout(context.Background(), execKillWaitTimeout)
		defer stopWait()
		s.code, s.err = s.client.waitExec(deadline, interactiveOp, s.id)
	})
}

const stopMarkedSession = `for proc in /proc/[0-9]*; do
	pid=${proc##*/}
	[ "$pid" -gt 1 ] || continue
	[ -r "$proc/environ" ] || continue
	if tr '\000' '\n' < "$proc/environ" | grep -Fxq "$1"; then
		kill -9 "$pid" 2>/dev/null
	fi
done`
