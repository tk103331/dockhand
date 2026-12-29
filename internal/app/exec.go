package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// execTimeout bounds one-shot Exec commands so a stuck process cannot hold
// the engine connection forever.
const execTimeout = 60 * time.Second

// execState is the one-shot exec form and its last result on the detail page.
type execState struct {
	Cmd       string // the command line bound to the input
	Output    string // combined stdout/stderr of the last successful run
	ExitCode  int
	HasResult bool
	Running   bool
	Err       string
	Seq       int
	Truncated bool
	cancel    context.CancelFunc
}

// runExec runs the command in the exec field inside the open container. The
// command line is split into argv with a quoting-aware parser (single and
// double quotes, backslash escapes); there is no implicit shell. The work runs
// off the UI thread and its result is applied through post.
func (a *App) runExec() {
	d := &a.detail
	if d.ID == "" || d.exec.Running {
		return
	}
	a.detail.exec.Err = ""
	cmd := strings.TrimSpace(d.exec.Cmd)
	argv, err := splitCommand(cmd)
	if err != nil {
		d.exec.Err = err.Error()
		a.invalidate()
		return
	}
	if len(argv) == 0 {
		d.exec.Err = "Enter a command to run."
		a.invalidate()
		return
	}
	if a.engine == nil {
		d.exec.Err = "Docker is not configured: no engine is available."
		a.invalidate()
		return
	}
	d.exec.Seq++
	seq := d.exec.Seq
	gen := a.detailGen
	id := d.ID
	d.exec.Running = true
	d.exec.Output = ""
	d.exec.HasResult = false
	d.exec.Truncated = false
	d.exec.Err = ""
	a.invalidate()

	engine := a.engine
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	d.exec.cancel = cancel // store before scheduling so teardown can cancel it
	a.runAsync(func() {
		defer cancel()
		res, err := engine.Exec(ctx, id, argv, false)
		a.post(func() {
			dd := &a.detail
			if a.closed || gen != a.detailGen || seq != dd.exec.Seq || a.page != pageDetail || dd.ID != id {
				return
			}
			dd.exec.cancel = nil
			dd.exec.Running = false
			if err != nil {
				dd.exec.Err = docker.UserMessage(err)
				a.noteDaemonError(err)
				return
			}
			dd.exec.Output = res.Output
			dd.exec.ExitCode = res.ExitCode
			dd.exec.Truncated = res.Truncated
			dd.exec.HasResult = true
		})
	})
}

// execSection draws the one-shot exec card: command input, Run button, exit
// code and the monospace output of the last run.
func (a *App) execSection(c *ui.Context) {
	t := c.Theme()
	d := &a.detail
	card := ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Padding(10, 14).Gap(8).Radius(10).
		Background(t.Surface).Border(1, t.Border)
	card.Children(func() {
		ui.Text(c, "Exec").FontSize(13).FontWeight(650).SingleLine()
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			input := ui.TextInput(c.Key("exec-cmd"), &d.exec.Cmd).
				Placeholder("e.g. ls -la /app").Label("Command").Grow(1).Basis(0)
			input.Disabled(d.exec.Running)
			input.OnSubmit(a.runExec)
			run := ui.PrimaryButton(c.Key("exec-run"), "Run")
			run.Disabled(d.exec.Running)
			run.OnClick(a.runExec)
		})
		if d.exec.Err != "" {
			ui.Text(c, d.exec.Err).FontSize(12).TextColor(t.Danger).FillWidth().LineHeight(1.35)
		}
		if d.exec.Running {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(12, 12)
				ui.Text(c, "Running…").FontSize(12).TextColor(t.TextMuted).SingleLine()
			})
		}
		if d.exec.HasResult {
			color := t.Success
			if d.exec.ExitCode != 0 {
				color = t.Danger
			}
			ui.Text(c, fmt.Sprintf("Exit code %d", d.exec.ExitCode)).FontSize(12).FontWeight(550).
				TextColor(color).SingleLine()
			if d.exec.Truncated {
				ui.Text(c, "Output was truncated; only the first part is shown.").FontSize(11.5).
					TextColor(t.TextMuted).SingleLine()
			}
			out := strings.TrimRight(d.exec.Output, "\n")
			if out == "" {
				out = "(no output)"
			}
			ui.Scroll(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Padding(6, 8).Radius(6).
				Background(t.Background).Border(1, t.Border).Children(func() {
				ui.Text(c, out).FontSize(11.5).Font("monospace").FillWidth()
			})
		}
	})
}
