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
	once                  sync.Once
	done                  chan struct{}
	code                  int
	err                   error
}

const interactiveOp = "ExecInteractive"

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
		Cmd: cmd, Env: []string{marker, "TERM=xterm-256color"},
	})
	if err != nil {
		return nil, c.wrap(interactiveOp, err)
	}
	if strings.TrimSpace(create.ID) == "" {
		return nil, &Error{Op: interactiveOp, Kind: KindUnknown, Host: c.host, Message: "The Docker daemon did not return an exec ID."}
	}
	// Attach also starts the exec. If cancellation races the HTTP upgrade,
	// Docker may have started the process without returning a connection.
	s := &execSession{client: c, ctx: ctx, container: containerID, id: create.ID, marker: marker, done: make(chan struct{})}
	s.attach, err = c.cli.ExecAttach(start, s.id, client.ExecAttachOptions{TTY: true, ConsoleSize: size})
	if err != nil {
		if start.Err() != nil {
			s.shutdown()
		}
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
		return s.client.waitExec(s.ctx, interactiveOp, s.id)
	}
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
		grace, stop := context.WithTimeout(context.Background(), 350*time.Millisecond)
		s.code, s.err = s.client.waitExec(grace, interactiveOp, s.id)
		stop()
		if KindOf(s.err) != KindTimeout {
			return
		}

		// ExecInspect's PID belongs to the daemon's namespace. Only signal
		// processes carrying this exec's unique marker inside the container.
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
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
		s.code, s.err = s.client.waitExec(ctx, interactiveOp, s.id)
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
