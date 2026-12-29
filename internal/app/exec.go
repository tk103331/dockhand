package app

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// execTimeout bounds one-shot Exec commands so a stuck process cannot hold
// the engine connection forever.
const execTimeout = 60 * time.Second

// execState is the one-shot exec form and its last result on the detail page.
// The view-visible fields are signals; Seq and cancel are internal.
type execState struct {
	Cmd       *ui.Signal[string] // the command line bound to the input
	Output    *ui.Signal[string] // combined stdout/stderr of the last successful run
	ExitCode  *ui.Signal[int]
	HasResult *ui.Signal[bool]
	Running   *ui.Signal[bool]
	Err       *ui.Signal[string]
	Seq       int
	Truncated *ui.Signal[bool]
	cancel    context.CancelFunc
}

func newExecState() execState {
	return execState{
		Cmd:       ui.NewSignal(""),
		Output:    ui.NewSignal(""),
		ExitCode:  ui.NewSignal(0),
		HasResult: ui.NewSignal(false),
		Running:   ui.NewSignal(false),
		Err:       ui.NewSignal(""),
		Truncated: ui.NewSignal(false),
	}
}

// runExec runs the command in the exec field inside the open container. The
// command line is split into argv with a quoting-aware parser (single and
// double quotes, backslash escapes); there is no implicit shell. The work runs
// off the UI thread and its result is applied through post.
func (a *App) runExec() {
	d := &a.detail
	if d.ID.Get() == "" || d.exec.Running.Get() {
		return
	}
	a.detail.exec.Err.Set("")
	cmd := strings.TrimSpace(d.exec.Cmd.Get())
	argv, err := splitCommand(cmd)
	if err != nil {
		d.exec.Err.Set(err.Error())
		a.invalidate()
		return
	}
	if len(argv) == 0 {
		d.exec.Err.Set("Enter a command to run.")
		a.invalidate()
		return
	}
	if a.engine == nil {
		d.exec.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	d.exec.Seq++
	seq := d.exec.Seq
	gen := a.detailGen
	id := d.ID.Get()
	d.exec.Running.Set(true)
	d.exec.Output.Set("")
	d.exec.HasResult.Set(false)
	d.exec.Truncated.Set(false)
	d.exec.Err.Set("")
	a.invalidate()

	engine := a.engine
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	d.exec.cancel = cancel // store before scheduling so teardown can cancel it
	a.runAsync(func() {
		defer cancel()
		res, err := engine.Exec(ctx, id, argv, false)
		a.post(func() {
			dd := &a.detail
			if a.closed || gen != a.detailGen || seq != dd.exec.Seq || a.page.Get() != pageDetail || dd.ID.Get() != id {
				return
			}
			dd.exec.cancel = nil
			dd.exec.Running.Set(false)
			if err != nil {
				dd.exec.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			dd.exec.Output.Set(res.Output)
			dd.exec.ExitCode.Set(res.ExitCode)
			dd.exec.Truncated.Set(res.Truncated)
			dd.exec.HasResult.Set(true)
		})
	})
}

// execSection draws the one-shot exec card: command input, Run button, exit
// code and the monospace output of the last run.
func (a *App) execSection() {
	d := &a.detail
	card := ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, 14), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	card.Children(func() {
		ui.Text("Exec").Style(s.FontSize(13), s.FontWeight(650), s.SingleLine(true))
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			input := ui.TextInput(d.exec.Cmd).
				Placeholder("e.g. ls -la /app").
				OnSubmit(a.runExec).
				Key("exec-cmd").
				Label("Command").
				Style(s.Grow(1), s.Basis(0))
			input.Disabled(d.exec.Running)
			run := ui.PrimaryButton("Run").Key("exec-run")
			run.Disabled(d.exec.Running)
			run.OnClick(a.runExec)
		})
		ui.Dynamic(func() {
			if d.exec.Err.Get() != "" {
				ui.Text(d.exec.Err.Get()).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
			}
			if d.exec.Running.Get() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
					ui.Text("Running…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			}
			if d.exec.HasResult.Get() {
				color := s.Palette.Success
				if d.exec.ExitCode.Get() != 0 {
					color = s.Palette.Danger
				}
				ui.Textf("Exit code %d", d.exec.ExitCode.Get()).Style(s.FontSize(12), s.FontWeight(550), s.TextColor(color), s.SingleLine(true))
				if d.exec.Truncated.Get() {
					ui.Text("Output was truncated; only the first part is shown.").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
				out := strings.TrimRight(d.exec.Output.Get(), "\n")
				if out == "" {
					out = "(no output)"
				}
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(6, 8), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Text(out).Style(s.FontSize(11.5), s.Font("monospace"), s.Width(s.Fill))
				})
			}
		})
	})
}
