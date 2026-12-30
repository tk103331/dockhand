package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/overlay"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// createTimeout bounds creating and optionally starting a new container.
const createTimeout = 60 * time.Second

// restartPolicyOptions are the Docker restart policies offered in Run container.
var restartPolicyOptions = []string{"no", "unless-stopped", "always", "on-failure"}

// openCreateForm opens the Run container dialog with a fresh form. Advancing
// createGen invalidates any create still in flight, so a request that started
// under a previous form cannot complete into the freshly opened one. The
// signals are reset in place, not replaced: the retained view built the
// dialog once and bound its inputs to these very signal instances, so a
// wholesale replacement would leave it watching signals nothing writes.
func (a *App) openCreateForm() {
	a.openCreateFormWithImage("")
}

// openCreateFormWithImage opens the Run container dialog pre-filled with img.
func (a *App) openCreateFormWithImage(img string) {
	a.createGen++
	f := &a.create
	f.Image.Set(img)
	f.Name.Set("")
	f.Command.Set("")
	f.WorkingDir.Set("")
	f.Env.Set("")
	f.Ports.Set("")
	f.Volumes.Set("")
	f.RestartPolicy.Set("no")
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

// parseVolumeLines parses newline-separated host_or_vol:container[:mode] specs.
func parseVolumeLines(s string) ([]string, error) {
	var out []string
	for i, raw := range strings.Split(s, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		src, dst, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(src) == "" || strings.TrimSpace(dst) == "" {
			return nil, fmt.Errorf("volume mapping line %d %q is not valid: expected source:target", i+1, line)
		}
		out = append(out, line)
	}
	return out, nil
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
	volumes, err := parseVolumeLines(f.Volumes.Get())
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
	restart := strings.TrimSpace(f.RestartPolicy.Get())
	if restart == "no" {
		restart = ""
	}
	spec := docker.ContainerSpec{
		Image:         image,
		Name:          name,
		Command:       command,
		WorkingDir:    strings.TrimSpace(f.WorkingDir.Get()),
		Env:           env,
		Ports:         ports,
		Volumes:       volumes,
		RestartPolicy: restart,
		AutoStart:     f.AutoStart.Get(),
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
			ff.WorkingDir.Set("")
			ff.Env.Set("")
			ff.Ports.Set("")
			ff.Volumes.Set("")
			ff.RestartPolicy.Set("no")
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
	size := ui.Current().Size()
	overlay.Modal("Run container", f.Open, overlay.ModalOptions{OnClose: func() {
		// Refuse Escape, backdrop and close-button dismissal during creation.
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeCreateForm()
	}}, func() {
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(func() float32 { return size.Get().Height - 180 })).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.Padding(3)).Children(func() {
				// Focus and automation keys belong on the editors inside the fields.
				singleLine := style.Of(style.Width(style.Fill), style.Background(style.Palette.Background), style.Padding(8, 12))
				createField("Image", func() {
					ui.TextInput(f.Image).Placeholder("e.g. alpine:latest").Key("create-image").
						Label("Image").AutoFocus().Style(singleLine).Disabled(f.Running)
				})
				createField("Name (optional)", func() {
					ui.TextInput(f.Name).Placeholder("Leave empty for a generated name").Key("create-name").
						Label("Name (optional)").Style(singleLine).Disabled(f.Running)
				})
				createField("Command", func() {
					ui.TextInput(f.Command).Placeholder("Arguments passed to the image entrypoint").Key("create-command").
						Label("Command").Style(singleLine).Disabled(f.Running)
				})
				// Keep Docker's multiline KEY=value and host:container/proto syntax.
				multiline := style.Of(style.Height(56), style.MinHeight(56), style.Background(style.Palette.Background), style.Width(style.Fill))
				createField("Environment variables", func() {
					ui.TextArea(f.Env).Placeholder("KEY=value, one per line").Key("create-env").
						Label("Environment variables").Style(multiline).Disabled(f.Running)
				})
				createField("Port mappings", func() {
					ui.TextArea(f.Ports).Placeholder("host:container, one per line (e.g. 8080:80)").Key("create-ports").
						Label("Port mappings").Style(multiline).Disabled(f.Running)
				})
				createField("Volume mounts (optional)", func() {
					ui.TextArea(f.Volumes).Placeholder("host_or_volume:container[:ro], one per line").Key("create-volumes").
						Label("Volume mounts").Style(multiline).Disabled(f.Running)
				})
				ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
						ui.Text("Working directory (optional)").Style(style.FontWeight(500), style.SingleLine(true))
						ui.TextInput(f.WorkingDir).Placeholder("e.g. /app").Key("create-workdir").
							Label("Working directory").Style(singleLine).Disabled(f.Running)
					})
					ui.Column().Style(style.Width(160), style.NoShrink(true), style.Gap(4)).Children(func() {
						ui.Text("Restart policy").Style(style.FontWeight(500), style.SingleLine(true))
						choice.Dropdown("Restart policy", restartPolicyOptions, f.RestartPolicy).Key("create-restart").
							Style(style.Width(style.Fill), style.Height(32), style.Padding(2, 8)).Disabled(f.Running)
					})
				})
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(48)).Children(func() {
				ui.Text(f.Err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Width(style.Fill), style.LineHeight(1.35))
			})
		})
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			choice.Toggle("Auto-start", f.AutoStart).Key("create-autostart").Disabled(f.Running)
			ui.Spacer()
			ui.Show(f.Running, func() { typography.Caption("Creating…") })
			button.Ghost("Cancel", a.closeCreateForm).Key("create-cancel").Disabled(f.Running)
			button.LoadingButton("Create container", f.Running, a.createContainer).Key("create-submit").Disabled(f.Running)
		})
	})
}

func createField(label string, build func()) {
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Text(label).Style(style.FontWeight(500), style.SingleLine(true))
		build()
	})
}
