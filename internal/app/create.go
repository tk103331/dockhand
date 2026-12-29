package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// createTimeout bounds creating and optionally starting a new container.
const createTimeout = 60 * time.Second

// openCreateForm opens the Run container dialog with a fresh form. Advancing
// createGen invalidates any create still in flight, so a request that started
// under a previous form cannot complete into the freshly opened one. The
// signals are reset in place, not replaced: the retained view built the
// dialog once and bound its inputs to these very signal instances, so a
// wholesale replacement would leave it watching signals nothing writes.
func (a *App) openCreateForm() {
	a.createGen++
	f := &a.create
	f.Image.Set("")
	f.Name.Set("")
	f.Command.Set("")
	f.Env.Set("")
	f.Ports.Set("")
	f.AutoStart.Set(true)
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

// closeCreateForm dismisses the dialog unless a create is in flight.
func (a *App) closeCreateForm() {
	if a.create.Running.Get() {
		return
	}
	a.create.Open.Set(false)
	a.create.Err.Set("")
	a.invalidate()
}

// parseEnvLines parses newline-separated KEY=value entries, skipping blank
// lines.
func parseEnvLines(s string) ([]string, error) {
	var out []string
	for i, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !strings.Contains(line, "=") {
			return nil, fmt.Errorf("environment line %d %q is not valid: expected KEY=value", i+1, line)
		}
		out = append(out, line)
	}
	return out, nil
}

// parsePortLines parses newline-separated host:container mappings, skipping
// blank lines.
func parsePortLines(s string) ([]docker.PortSpec, error) {
	var out []docker.PortSpec
	for i, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		spec, err := parsePortLine(line)
		if err != nil {
			return nil, fmt.Errorf("port mapping line %d %q is not valid: %s", i+1, line, err.Error())
		}
		out = append(out, spec)
	}
	return out, nil
}

// parsePortLine parses one "host:container" or "host:container/proto"
// mapping. An empty host port lets Docker choose an ephemeral port.
func parsePortLine(line string) (docker.PortSpec, error) {
	proto := ""
	if slash := strings.LastIndex(line, "/"); slash >= 0 {
		proto = strings.ToLower(strings.TrimSpace(line[slash+1:]))
		switch proto {
		case "tcp", "udp", "sctp":
		default:
			return docker.PortSpec{}, fmt.Errorf("unknown protocol %q (use tcp, udp or sctp)", proto)
		}
		line = strings.TrimSpace(line[:slash])
	}
	hostStr, ctrStr, ok := strings.Cut(line, ":")
	if !ok || strings.TrimSpace(ctrStr) == "" {
		return docker.PortSpec{}, fmt.Errorf("expected host:container")
	}
	hostPort := 0
	if hs := strings.TrimSpace(hostStr); hs != "" {
		n, err := strconv.Atoi(hs)
		if err != nil || n < 1 || n > 65535 {
			return docker.PortSpec{}, fmt.Errorf("host port %q is not valid", hs)
		}
		hostPort = n
	}
	n, err := strconv.Atoi(strings.TrimSpace(ctrStr))
	if err != nil || n < 1 || n > 65535 {
		return docker.PortSpec{}, fmt.Errorf("container port %q is not valid", ctrStr)
	}
	return docker.PortSpec{HostPort: hostPort, ContainerPort: n, Protocol: proto}, nil
}

// createContainer validates the Run container form, creates the container
// off the UI thread and, on success, refreshes the list and opens the new
// container's detail page. Validation and engine errors show inline in the
// dialog.
func (a *App) createContainer() {
	f := &a.create
	if f.Running.Get() {
		return
	}
	f.Err.Set("")
	image := strings.TrimSpace(f.Image.Get())
	if image == "" {
		f.Err.Set("An image is required.")
		a.invalidate()
		return
	}
	env, err := parseEnvLines(f.Env.Get())
	if err != nil {
		f.Err.Set(err.Error())
		a.invalidate()
		return
	}
	ports, err := parsePortLines(f.Ports.Get())
	if err != nil {
		f.Err.Set(err.Error())
		a.invalidate()
		return
	}
	command, err := splitCommand(f.Command.Get())
	if err != nil {
		f.Err.Set(err.Error())
		a.invalidate()
		return
	}
	if a.engine == nil {
		f.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	name := strings.TrimSpace(f.Name.Get())
	spec := docker.ContainerSpec{
		Image:     image,
		Name:      name,
		Command:   command,
		Env:       env,
		Ports:     ports,
		AutoStart: f.AutoStart.Get(),
	}
	a.createGen++
	gen := a.createGen
	f.Running.Set(true)
	f.Err.Set("")
	a.invalidate()

	engine := a.engine
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), createTimeout)
		defer cancel()
		res, err := engine.ContainerCreate(ctx, spec)
		a.post(func() {
			if a.closed || gen != a.createGen {
				return
			}
			ff := &a.create
			ff.Running.Set(false)
			if err != nil {
				ff.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			ff.Open.Set(false)
			ff.Image.Set("")
			ff.Name.Set("")
			ff.Command.Set("")
			ff.Env.Set("")
			ff.Ports.Set("")
			ff.Err.Set("")
			a.RefreshContainers()
			a.openContainer(res.ID, name)
			title := name
			if title == "" {
				title = shortID(res.ID)
			}
			if res.StartErr != nil {
				// The container exists but could not be started: keep it, refresh
				// the list and open its detail page, where Start is offered.
				a.notice.Set(notice{
					err:  true,
					text: "Created container " + title + ", but it could not be started: " + docker.UserMessage(res.StartErr),
				})
				return
			}
			a.notice.Set(notice{text: "Created container " + title + "."})
		})
	})
}

// createDialog draws the Run container modal while create.Open is true.
func (a *App) createDialog() {
	f := &a.create
	ui.Dialog(f.Open, func(panel ui.Element) {
		panel.Style(style.Width(440))
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.Text("Run container").Style(style.FontSize(16), style.FontWeight(650), style.SingleLine(true))

			createField("Image", func() {
				ui.TextInput(f.Image).
					Placeholder("e.g. alpine:latest").Key("create-image").
					Label("Image").AutoFocus().Style(style.Width(style.Fill)).Disabled(f.Running)
			})
			createField("Name (optional)", func() {
				ui.TextInput(f.Name).
					Placeholder("Leave empty for a generated name").Key("create-name").
					Label("Name (optional)").Style(style.Width(style.Fill)).Disabled(f.Running)
			})
			createField("Command", func() {
				ui.TextInput(f.Command).
					Placeholder("Arguments passed to the image entrypoint").Key("create-command").
					Label("Command").Style(style.Width(style.Fill)).Disabled(f.Running)
			})
			createField("Environment variables", func() {
				ui.TextArea(f.Env).
					Placeholder("KEY=value, one per line").Key("create-env").
					Label("Environment variables").Style(style.Height(56), style.Width(style.Fill)).Disabled(f.Running)
			})
			createField("Port mappings", func() {
				ui.TextArea(f.Ports).
					Placeholder("host:container, one per line (e.g. 8080:80)").Key("create-ports").
					Label("Port mappings").Style(style.Height(56), style.Width(style.Fill)).Disabled(f.Running)
			})
			ui.Checkbox(f.AutoStart, "Auto-start").Key("create-autostart").Disabled(f.Running)

			ui.Show(func() bool { return f.Err.Get() != "" }, func() {
				ui.Text(f.Err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Width(style.Fill), style.LineHeight(1.35))
			})
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Show(f.Running, func() {
					ui.Spinner().Style(style.Width(13), style.Height(13))
					ui.Text("Creating…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
				cancel := ui.Button("Cancel").Key("create-cancel")
				cancel.Disabled(f.Running)
				cancel.OnClick(a.closeCreateForm)
				create := ui.PrimaryButton("Create container").Key("create-submit")
				create.Disabled(f.Running)
				create.OnClick(a.createContainer)
			})
		})
	})
	// Escape or a click outside must not dismiss the form while a create is
	// in flight: the result needs somewhere to land and a reopened form would
	// permit an overlapping create. Refuse the dismissal by setting the open
	// signal back, which the dialog honors.
	ui.Watch(func() bool { return f.Running.Get() && !f.Open.Get() }, func(dismissed, _ bool) {
		if dismissed {
			f.Open.Set(true)
		}
	})
}

// createField is one labeled field of the Run container form: the caption is
// the visible label and the control carries the same accessible name.
func createField(label string, build func()) {
	ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		ui.Text(label+":").Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		build()
	})
}
