package app

import (
	"context"
	"errors"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

type terminalState struct {
	term   *ui.Signal[*terminal.Terminal]
	err    *ui.Signal[string]
	exit   *ui.Signal[*int]
	cancel context.CancelFunc
}

func newTerminalState() terminalState {
	return terminalState{
		term: ui.NewSignal[*terminal.Terminal](nil),
		err:  ui.NewSignal(""),
		exit: ui.NewSignal[*int](nil),
	}
}

func (a *App) stopTerminal() {
	sh := &a.detail.shell
	if sh.cancel != nil {
		sh.cancel()
		sh.cancel = nil
	}
	sh.term.Set(nil)
	sh.err.Set("")
	sh.exit.Set(nil)
}

// WaitForTerminals runs after the window loop, before the Docker client is
// closed. Don't let process exit interrupt remote shell cleanup.
func (a *App) WaitForTerminals() {
	if cancel := a.detail.shell.cancel; cancel != nil {
		cancel()
	}
	a.shellWorkers.Wait()
}

func (a *App) startTerminal() {
	a.stopTerminal()
	sh := &a.detail.shell
	engine, id, gen := a.engine, a.detail.ID.Get(), a.detailGen
	if engine == nil {
		sh.err.Set("Docker is not configured: no engine is available.")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sh.cancel = cancel
	// Only called from posted callbacks. The context also distinguishes
	// retries and rapid re-entry into Shell for the same container.
	current := func() bool {
		return ctx.Err() == nil && !a.closed && gen == a.detailGen && a.page.Get() == pageDetail && a.detail.ID.Get() == id && a.detail.Tab.Get() == tabShell
	}
	a.shellWorkers.Add(1)
	a.runAsync(func() {
		defer a.shellWorkers.Done()
		if ctx.Err() != nil {
			return
		}
		session, err := engine.ExecInteractive(ctx, id, []string{"/bin/sh"})
		if docker.IsNotFound(err) && ctx.Err() == nil {
			session, err = engine.ExecInteractive(ctx, id, []string{"sh"})
		}
		// A nil Conn tells MyGo to launch a shell on the host.
		if session == nil && err == nil {
			err = errors.New("Docker returned no terminal connection.")
		}
		var term *terminal.Terminal
		if err == nil {
			if ctx.Err() != nil {
				_ = session.Close()
				return
			}
			term, err = terminal.New(terminal.Options{Conn: session, NoExitMessage: true})
			if err != nil {
				_ = session.Close()
			}
		}
		a.post(func() {
			if !current() {
				return
			}
			if err != nil {
				sh.err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			sh.term.Set(term)
		})
		if err != nil {
			return
		}
		// Keep ownership here even if a closed window drops the post. Done
		// follows Conn.Close, and the emulator retains the final scrollback.
		defer term.Close()
		select {
		case <-ctx.Done():
			return
		case <-term.Done():
		}
		code, waitErr := session.Wait()
		a.post(func() {
			if !current() {
				return
			}
			if waitErr != nil {
				sh.err.Set(docker.UserMessage(waitErr))
				a.noteDaemonError(waitErr)
				return
			}
			sh.exit.Set(&code)
		})
		<-ctx.Done()
	})
}

func (a *App) terminalSection() {
	sh := &a.detail.shell
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		typography.Caption(func() string { return "sh in " + a.detail.Name.Get() }).Style(s.SingleLine(true), s.Ellipsis("…"))
		ui.Spacer()
		ui.Dynamic(func() {
			switch {
			case sh.err.Get() != "":
				button.Outline("Retry shell", a.startTerminal)
			case sh.exit.Get() != nil:
				ui.Textf("Exit code %d", *sh.exit.Get()).Style(s.FontSize(12))
				button.Outline("New shell", a.startTerminal)
			case sh.term.Get() == nil:
				ui.Spinner().Style(s.Size(14))
				typography.Caption("Starting shell…")
			default:
				typography.Caption("Leaving this tab closes the shell.")
			}
		})
	})
	ui.Show(func() bool { return sh.err.Get() != "" }, func() {
		ui.Text(sh.err).Style(s.Width(s.Fill), s.TextColor(s.Palette.Danger), s.FontSize(12.5), s.LineHeight(1.35))
	})
	ui.DynamicOn(sh.term.Get, func(term *terminal.Terminal) {
		if term != nil {
			terminal.View(term).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Focus()
		}
	})
}
