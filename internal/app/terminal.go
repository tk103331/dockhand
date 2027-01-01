package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

const defaultShellCmd = "/bin/sh"

var shellCommandOptions = []string{"/bin/sh", "/bin/bash", "/bin/zsh", "/bin/ash"}

// shellRetryWindow is how soon a shell must end for an exit without input to
// count as a failed start rather than a user command.
const shellRetryWindow = time.Second

// shellInput records whether keystrokes reached the session, so a shell that
// exits 127 because /bin/sh is missing inside the container is never confused
// with one where the user ran a missing command. It also forwards Resize to
// the session, which the terminal plugin discovers on Conn.
type shellInput struct {
	docker.ExecSession
	mu    sync.Mutex
	typed bool
}

func (s *shellInput) Write(p []byte) (int, error) {
	s.mu.Lock()
	s.typed = true
	s.mu.Unlock()
	return s.ExecSession.Write(p)
}

func (s *shellInput) typedInput() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.typed
}

// shellStartFailed reports whether a fresh /bin/sh exec failed to start. A
// missing binary is not a not-found error: ExecCreate and the attach succeed,
// the runtime writes its error into the TTY ("OCI runtime exec failed: ...
// stat /bin/sh: no such file or directory") and the exec exits 126/127.
func shellStartFailed(code int, err error, input *shellInput, out string, elapsed time.Duration) bool {
	if err != nil || input.typedInput() {
		return false
	}
	if strings.Contains(out, "OCI runtime exec failed") || strings.Contains(out, "stat /bin/sh") {
		return true
	}
	return (code == 126 || code == 127) && elapsed < shellRetryWindow
}

type terminalState struct {
	shellCmd *ui.Signal[string]
	term     *ui.Signal[*terminal.Terminal]
	err      *ui.Signal[string]
	exit     *ui.Signal[*int]
	cancel   context.CancelFunc
}

func newTerminalState() terminalState {
	return terminalState{
		shellCmd: ui.NewSignal(defaultShellCmd),
		term:     ui.NewSignal[*terminal.Terminal](nil),
		err:      ui.NewSignal(""),
		exit:     ui.NewSignal[*int](nil),
	}
}

func stopTerminalState(sh *terminalState) {
	if sh.cancel != nil {
		sh.cancel()
		sh.cancel = nil
	}
	sh.term.Set(nil)
	sh.err.Set("")
	sh.exit.Set(nil)
}

func (a *App) stopTerminal() {
	stopTerminalState(&a.detail.shell)
}

// WaitForTerminals runs after the window loop, before the Docker client is
// closed. Don't let process exit interrupt remote shell cleanup.
func (a *App) WaitForTerminals() {
	if cancel := a.detail.shell.cancel; cancel != nil {
		cancel()
	}
	if cancel := a.composeDetail.shell.cancel; cancel != nil {
		cancel()
	}
	a.shellWorkers.Wait()
}

func (a *App) startTerminal() {
	id, gen := a.detail.ID.Get(), a.detailGen
	a.startTerminalFor(&a.detail.shell, id, func() bool {
		return !a.closed && gen == a.detailGen && a.page.Get() == pageDetail && a.detail.ID.Get() == id && a.detail.Tab.Get() == tabShell
	})
}

func (a *App) startTerminalFor(sh *terminalState, id string, isCurrent func() bool) {
	stopTerminalState(sh)
	engine := a.engine
	if engine == nil {
		sh.err.Set("Docker is not configured: no engine is available.")
		return
	}
	if id == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sh.cancel = cancel
	// Only called from posted callbacks. The context also distinguishes
	// retries and rapid re-entry into Shell for the same container.
	current := func() bool {
		return ctx.Err() == nil && isCurrent()
	}
	// report shows a start failure in the Shell tab unless it is obsolete.
	report := func(err error) {
		a.post(func() {
			if !current() {
				return
			}
			sh.err.Set(docker.UserMessage(err))
			a.noteDaemonError(err)
		})
	}
	a.shellWorkers.Add(1)
	a.runAsync(func() {
		defer a.shellWorkers.Done()
		// attempt creates one interactive TTY and waits for it to end. It
		// reports whether the shell could not be started, so the caller can
		// retry once with the PATH lookup.
		attempt := func(shell string) bool {
			if ctx.Err() != nil {
				return false
			}
			started := time.Now()
			session, err := engine.ExecInteractive(ctx, id, []string{shell})
			if err != nil {
				if shell == "/bin/sh" && docker.IsNotFound(err) && ctx.Err() == nil {
					return true
				}
				report(err)
				return false
			}
			// A nil session with no error would make MyGo launch a local shell.
			if session == nil {
				report(errors.New("Docker returned no terminal connection."))
				return false
			}
			if ctx.Err() != nil {
				_ = session.Close()
				return false
			}
			input := &shellInput{ExecSession: session}
			term, err := terminal.New(terminal.Options{Conn: input, NoExitMessage: true})
			if err != nil {
				_ = session.Close()
				report(err)
				return false
			}
			// Keep ownership here even if a closed window drops the post. Done
			// follows Conn.Close, and the emulator retains the final scrollback.
			defer term.Close()
			a.post(func() {
				if current() {
					sh.term.Set(term)
				}
			})
			select {
			case <-ctx.Done():
				return false
			case <-term.Done():
			}
			code, waitErr := session.Wait()
			if shell == "/bin/sh" && shellStartFailed(code, waitErr, input, term.Text(), time.Since(started)) {
				// Discard the dead TTY; the caller opens the PATH lookup.
				a.post(func() {
					if current() {
						sh.term.Set(nil)
					}
				})
				return true
			}
			a.post(func() {
				if !current() {
					return
				}
				if waitErr != nil {
					if docker.KindOf(waitErr) == docker.KindTimeout {
						// The daemon never reported an exit, so there is no code.
						sh.err.Set("Session ended.")
						return
					}
					sh.err.Set(docker.UserMessage(waitErr))
					a.noteDaemonError(waitErr)
					return
				}
				sh.exit.Set(&code)
			})
			<-ctx.Done()
			return false
		}
		selectedShell := strings.TrimSpace(sh.shellCmd.Peek())
		if selectedShell == "" {
			selectedShell = defaultShellCmd
		}
		if attempt(selectedShell) && selectedShell == defaultShellCmd {
			attempt("sh")
		}
	})
}

func (a *App) terminalSection() {
	lang := a.lang.Peek()
	sh := &a.detail.shell
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		typography.Caption(func() string { return sh.shellCmd.Get() + " · " + a.detail.Name.Get() }).Style(s.SingleLine(true), s.Ellipsis("…"))
		choice.Dropdown("Shell binary", shellCommandOptions, sh.shellCmd).Key("shell-cmd").
			Style(s.Width(104), s.MinWidth(92), s.Height(26), s.Padding(2, 6)).
			OnChange(func() {
				a.startTerminal()
			})
		ui.Spacer()
		ui.Dynamic(func() {
			switch {
			case sh.err.Get() != "":
				button.Outline(tr(lang, "Retry shell"), a.startTerminal)
			case sh.exit.Get() != nil:
				ui.Textf("%s %d", tr(lang, "Exit code"), *sh.exit.Get()).Style(s.FontSize(12))
				button.Outline(tr(lang, "New shell"), a.startTerminal)
			case sh.term.Get() != nil:
				typography.Caption(tr(lang, "Leaving this tab closes the shell."))
			case sh.cancel != nil:
				ui.Spinner().Style(s.Size(14))
				typography.Caption(tr(lang, "Starting shell…"))
			default:
				// The tabs returned without starting work (for example after
				// an inspect error); a real tab change or this button starts
				// a new shell.
				typography.Caption(tr(lang, "No shell is running."))
				button.Outline(tr(lang, "Start shell"), a.startTerminal)
			}
		})
	})
	ui.Show(func() bool { return sh.err.Get() != "" }, func() {
		ui.Text(sh.err).Selectable().Style(s.Width(s.Fill), s.TextColor(s.Palette.Danger), s.FontSize(12.5), s.LineHeight(1.35))
	})
	ui.DynamicOn(sh.term.Get, func(term *terminal.Terminal) {
		if term != nil {
			terminal.View(term).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Focus()
		}
	})
}
