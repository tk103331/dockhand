package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// createTimeout bounds creating and optionally starting a new container.
const createTimeout = 60 * time.Second

// openCreateForm opens the Run container dialog with a fresh form. Advancing
// createGen invalidates any create still in flight, so a request that started
// under a previous form cannot complete into the freshly opened one.
func (a *App) openCreateForm() {
	a.createGen++
	a.create = createForm{Open: true, AutoStart: true}
	a.invalidate()
}

// closeCreateForm dismisses the dialog unless a create is in flight.
func (a *App) closeCreateForm() {
	if a.create.Running {
		return
	}
	a.create.Open = false
	a.create.Err = ""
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
	if f.Running {
		return
	}
	f.Err = ""
	image := strings.TrimSpace(f.Image)
	if image == "" {
		f.Err = "An image is required."
		a.invalidate()
		return
	}
	env, err := parseEnvLines(f.Env)
	if err != nil {
		f.Err = err.Error()
		a.invalidate()
		return
	}
	ports, err := parsePortLines(f.Ports)
	if err != nil {
		f.Err = err.Error()
		a.invalidate()
		return
	}
	command, err := splitCommand(f.Command)
	if err != nil {
		f.Err = err.Error()
		a.invalidate()
		return
	}
	if a.engine == nil {
		f.Err = "Docker is not configured: no engine is available."
		a.invalidate()
		return
	}
	name := strings.TrimSpace(f.Name)
	spec := docker.ContainerSpec{
		Image:     image,
		Name:      name,
		Command:   command,
		Env:       env,
		Ports:     ports,
		AutoStart: f.AutoStart,
	}
	a.createGen++
	gen := a.createGen
	f.Running = true
	f.Err = ""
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
			ff.Running = false
			if err != nil {
				ff.Err = docker.UserMessage(err)
				a.noteDaemonError(err)
				return
			}
			ff.Open = false
			ff.Image, ff.Name, ff.Command, ff.Env, ff.Ports, ff.Err = "", "", "", "", "", ""
			a.RefreshContainers()
			a.openContainer(res.ID, name)
			title := name
			if title == "" {
				title = shortID(res.ID)
			}
			if res.StartErr != nil {
				// The container exists but could not be started: keep it, refresh
				// the list and open its detail page, where Start is offered.
				a.notice = notice{
					err:  true,
					text: "Created container " + title + ", but it could not be started: " + docker.UserMessage(res.StartErr),
				}
				return
			}
			a.notice = notice{text: "Created container " + title + "."}
		})
	})
}

// createDialog draws the Run container modal while create.Open is true.
func (a *App) createDialog(c *ui.Context) {
	f := &a.create
	if !f.Open {
		return
	}
	t := c.Theme()
	modal := ui.Modal(c, &f.Open, func() {
		ui.Column(c).Width(440).Gap(8).Children(func() {
			ui.Text(c, "Run container").FontSize(16).FontWeight(650).SingleLine()

			createField(c, "Image", func() {
				ui.TextInput(c.Key("create-image"), &f.Image).
					Placeholder("e.g. alpine:latest").Label("Image").AutoFocus().FillWidth().Disabled(f.Running)
			})
			createField(c, "Name (optional)", func() {
				ui.TextInput(c.Key("create-name"), &f.Name).
					Placeholder("Leave empty for a generated name").Label("Name (optional)").FillWidth().Disabled(f.Running)
			})
			createField(c, "Command", func() {
				ui.TextInput(c.Key("create-command"), &f.Command).
					Placeholder("Arguments passed to the image entrypoint").Label("Command").FillWidth().Disabled(f.Running)
			})
			createField(c, "Environment variables", func() {
				ui.TextArea(c.Key("create-env"), &f.Env).
					Placeholder("KEY=value, one per line").Label("Environment variables").Height(56).FillWidth().Disabled(f.Running)
			})
			createField(c, "Port mappings", func() {
				ui.TextArea(c.Key("create-ports"), &f.Ports).
					Placeholder("host:container, one per line (e.g. 8080:80)").Label("Port mappings").Height(56).FillWidth().Disabled(f.Running)
			})
			ui.Checkbox(c.Key("create-autostart"), &f.AutoStart, "Auto-start").Disabled(f.Running)

			if f.Err != "" {
				ui.Text(c, f.Err).FontSize(12).TextColor(t.Danger).FillWidth().LineHeight(1.35)
			}
			ui.Row(c).FillWidth().Justify(ui.End).AlignItems(ui.Center).Gap(8).Children(func() {
				if f.Running {
					ui.Spinner(c).Size(13, 13)
					ui.Text(c, "Creating…").FontSize(12).TextColor(t.TextMuted).SingleLine()
				}
				cancel := ui.Button(c.Key("create-cancel"), "Cancel")
				cancel.Disabled(f.Running)
				cancel.OnClick(a.closeCreateForm)
				create := ui.PrimaryButton(c.Key("create-submit"), "Create container")
				create.Disabled(f.Running)
				create.OnClick(a.createContainer)
			})
		})
	})
	if modal.Dismissed() && f.Running {
		// Escape or a click outside must not dismiss the form while a create is
		// in flight: the result needs somewhere to land and a reopened form
		// would permit an overlapping create.
		f.Open = true
	}
}

// createField is one labeled field of the Run container form: the caption is
// the visible label and the control carries the same accessible name.
func createField(c *ui.Context, label string, build func()) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		ui.Text(c, label+":").FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		build()
	})
}
