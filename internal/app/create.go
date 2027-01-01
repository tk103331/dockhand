package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"

	"dockhand/internal/docker"
)

// createTimeout bounds creating and optionally starting a new container.
const createTimeout = 60 * time.Second

// restartPolicyOptions are the Docker restart policies offered in Run container.
var restartPolicyOptions = []string{"no", "unless-stopped", "always", "on-failure"}

var (
	portProtocolOptions = []string{"tcp", "udp", "sctp"}
	volumeModeOptions   = []string{"rw", "ro"}
)

const (
	imagePickerNone  = ""
	imagePickerLocal = "local"
	imagePickerHub   = "hub"
)

func (f *createForm) nextID() int {
	f.NextRowID++
	return f.NextRowID
}

func (f *createForm) addEnvRow(k, v string) {
	rows := append([]envRow(nil), f.EnvRows.Peek()...)
	rows = append(rows, envRow{
		ID:    f.nextID(),
		Key:   ui.NewSignal(k),
		Value: ui.NewSignal(v),
	})
	f.EnvRows.Set(rows)
}

func (f *createForm) removeEnvRow(id int) {
	cur := f.EnvRows.Peek()
	out := make([]envRow, 0, len(cur))
	for _, r := range cur {
		if r.ID != id {
			out = append(out, r)
		}
	}
	f.EnvRows.Set(out)
}

func (f *createForm) addPortRow(host, ctr, proto string) {
	if proto == "" {
		proto = "tcp"
	}
	rows := append([]portRow(nil), f.PortRows.Peek()...)
	rows = append(rows, portRow{
		ID:        f.nextID(),
		Host:      ui.NewSignal(host),
		Container: ui.NewSignal(ctr),
		Protocol:  ui.NewSignal(proto),
	})
	f.PortRows.Set(rows)
}

func (f *createForm) removePortRow(id int) {
	cur := f.PortRows.Peek()
	out := make([]portRow, 0, len(cur))
	for _, r := range cur {
		if r.ID != id {
			out = append(out, r)
		}
	}
	f.PortRows.Set(out)
}

func (f *createForm) addVolumeRow(src, dst, mode string) {
	if mode != "ro" {
		mode = "rw"
	}
	rows := append([]volumeRow(nil), f.VolumeRows.Peek()...)
	rows = append(rows, volumeRow{
		ID:     f.nextID(),
		Source: ui.NewSignal(src),
		Target: ui.NewSignal(dst),
		Mode:   ui.NewSignal(mode),
	})
	f.VolumeRows.Set(rows)
}

func (f *createForm) removeVolumeRow(id int) {
	cur := f.VolumeRows.Peek()
	out := make([]volumeRow, 0, len(cur))
	for _, r := range cur {
		if r.ID != id {
			out = append(out, r)
		}
	}
	f.VolumeRows.Set(out)
}

func (f *createForm) serializeEnvRows() string {
	var lines []string
	for _, r := range f.EnvRows.Peek() {
		k := strings.TrimSpace(r.Key.Peek())
		v := r.Value.Peek()
		if k == "" && strings.TrimSpace(v) == "" {
			continue
		}
		lines = append(lines, k+"="+v)
	}
	return strings.Join(lines, "\n")
}

func (f *createForm) loadEnvRowsFromRaw(raw string) {
	var rows []envRow
	for _, ln := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(ln)
		if line == "" {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		rows = append(rows, envRow{
			ID:    f.nextID(),
			Key:   ui.NewSignal(strings.TrimSpace(k)),
			Value: ui.NewSignal(v),
		})
	}
	f.EnvRows.Set(rows)
}

func (f *createForm) serializePortRows() string {
	var lines []string
	for _, r := range f.PortRows.Peek() {
		h := strings.TrimSpace(r.Host.Peek())
		c := strings.TrimSpace(r.Container.Peek())
		p := strings.ToLower(strings.TrimSpace(r.Protocol.Peek()))
		if h == "" && c == "" {
			continue
		}
		line := h + ":" + c
		if p != "" && p != "tcp" {
			line += "/" + p
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (f *createForm) loadPortRowsFromRaw(raw string) {
	var rows []portRow
	for _, ln := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(ln)
		if line == "" {
			continue
		}
		proto := "tcp"
		if slash := strings.LastIndex(line, "/"); slash >= 0 {
			p := strings.ToLower(strings.TrimSpace(line[slash+1:]))
			if p == "tcp" || p == "udp" || p == "sctp" {
				proto = p
			}
			line = strings.TrimSpace(line[:slash])
		}
		h, c, _ := strings.Cut(line, ":")
		rows = append(rows, portRow{
			ID:        f.nextID(),
			Host:      ui.NewSignal(strings.TrimSpace(h)),
			Container: ui.NewSignal(strings.TrimSpace(c)),
			Protocol:  ui.NewSignal(proto),
		})
	}
	f.PortRows.Set(rows)
}

func (f *createForm) serializeVolumeRows() string {
	var lines []string
	for _, r := range f.VolumeRows.Peek() {
		src := strings.TrimSpace(r.Source.Peek())
		dst := strings.TrimSpace(r.Target.Peek())
		mode := strings.TrimSpace(r.Mode.Peek())
		if src == "" && dst == "" {
			continue
		}
		line := src + ":" + dst
		if mode == "ro" {
			line += ":ro"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (f *createForm) loadVolumeRowsFromRaw(raw string) {
	var rows []volumeRow
	for _, ln := range strings.Split(raw, "\n") {
		line := strings.TrimSpace(ln)
		if line == "" {
			continue
		}
		mode := "rw"
		if strings.HasSuffix(line, ":ro") {
			mode = "ro"
			line = strings.TrimSuffix(line, ":ro")
		} else if strings.HasSuffix(line, ":rw") {
			line = strings.TrimSuffix(line, ":rw")
		}
		src, dst, _ := strings.Cut(line, ":")
		rows = append(rows, volumeRow{
			ID:     f.nextID(),
			Source: ui.NewSignal(strings.TrimSpace(src)),
			Target: ui.NewSignal(strings.TrimSpace(dst)),
			Mode:   ui.NewSignal(mode),
		})
	}
	f.VolumeRows.Set(rows)
}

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
	f.ImagePicker.Set(imagePickerNone)
	f.HubQuery.Set("")
	f.HubResults.Set(nil)
	f.HubState.Set(LoadIdle)
	f.HubErr.Set("")
	f.HubSeq++
	f.Name.Set("")
	f.Command.Set("")
	f.WorkingDir.Set("")
	f.Env.Set("")
	f.EnvRows.Set(nil)
	f.EnvRaw.Set(false)
	f.Ports.Set("")
	f.PortRows.Set(nil)
	f.PortsRaw.Set(false)
	f.Volumes.Set("")
	f.VolumeRows.Set(nil)
	f.VolumesRaw.Set(false)
	f.RestartPolicy.Set("no")
	f.AutoStart.Set(true)
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

// openCloneContainer opens the Run container dialog pre-filled from an
// existing container's inspect details so the user can tweak env, ports,
// volumes or command and launch a duplicate.
func (a *App) openCloneContainer(ins container.InspectResponse) {
	a.createGen++
	f := &a.create

	img := ins.Image
	if ins.Config != nil && ins.Config.Image != "" {
		img = ins.Config.Image
	}
	f.Image.Set(img)
	f.ImagePicker.Set(imagePickerNone)
	f.HubQuery.Set("")
	f.HubResults.Set(nil)
	f.HubState.Set(LoadIdle)
	f.HubErr.Set("")
	f.HubSeq++

	baseName := strings.TrimPrefix(ins.Name, "/")
	if baseName != "" {
		f.Name.Set(baseName + "-copy")
	} else {
		f.Name.Set("")
	}

	if ins.Config != nil {
		var cmdParts []string
		for _, arg := range ins.Config.Cmd {
			cmdParts = append(cmdParts, shellQuote(arg))
		}
		f.Command.Set(strings.Join(cmdParts, " "))
		f.WorkingDir.Set(ins.Config.WorkingDir)
		envStr := strings.Join(ins.Config.Env, "\n")
		f.Env.Set(envStr)
		f.loadEnvRowsFromRaw(envStr)
	} else {
		f.Command.Set("")
		f.WorkingDir.Set("")
		f.Env.Set("")
		f.EnvRows.Set(nil)
	}
	f.EnvRaw.Set(false)

	var portLines []string
	for _, pf := range containerPortForwards(ins.NetworkSettings) {
		line := pf.HostPort + ":" + pf.ContainerPort
		if pf.Protocol != "" && !strings.EqualFold(pf.Protocol, "tcp") {
			line += "/" + strings.ToLower(pf.Protocol)
		}
		portLines = append(portLines, line)
	}
	portsStr := strings.Join(portLines, "\n")
	f.Ports.Set(portsStr)
	f.loadPortRowsFromRaw(portsStr)
	f.PortsRaw.Set(false)

	var volLines []string
	for _, m := range ins.Mounts {
		src := m.Source
		if m.Name != "" {
			src = m.Name
		}
		if src == "" || m.Destination == "" {
			continue
		}
		spec := src + ":" + m.Destination
		if !m.RW {
			spec += ":ro"
		}
		volLines = append(volLines, spec)
	}
	volsStr := strings.Join(volLines, "\n")
	f.Volumes.Set(volsStr)
	f.loadVolumeRowsFromRaw(volsStr)
	f.VolumesRaw.Set(false)

	rp := "no"
	if ins.HostConfig != nil && ins.HostConfig.RestartPolicy.Name != "" {
		switch string(ins.HostConfig.RestartPolicy.Name) {
		case "unless-stopped", "always", "on-failure":
			rp = string(ins.HostConfig.RestartPolicy.Name)
		}
	}
	f.RestartPolicy.Set(rp)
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
	a.create.ImagePicker.Set(imagePickerNone)
	a.create.Err.Set("")
	a.invalidate()
}

func (a *App) toggleCreateImagePicker(mode string) {
	f := &a.create
	if f.ImagePicker.Get() == mode {
		f.ImagePicker.Set(imagePickerNone)
		return
	}
	f.ImagePicker.Set(mode)
	if mode == imagePickerLocal && a.imagesState.Peek() == LoadIdle {
		a.RefreshImages()
	}
	if mode == imagePickerHub {
		if strings.TrimSpace(f.HubQuery.Peek()) == "" {
			if q := strings.TrimSpace(f.Image.Peek()); q != "" {
				// Strip :tag so Hub search finds the repository.
				repo, _ := splitRepoTag(q)
				f.HubQuery.Set(repo)
			}
		}
		if strings.TrimSpace(f.HubQuery.Peek()) != "" {
			a.searchCreateHub()
		}
	}
}

func (a *App) searchCreateHub() {
	f := &a.create
	term := strings.TrimSpace(f.HubQuery.Get())
	if term == "" {
		f.HubErr.Set("Enter a search term (e.g. nginx, postgres, redis).")
		return
	}
	if a.engine == nil {
		f.HubState.Set(LoadError)
		f.HubErr.Set("Docker is not configured: no engine is available.")
		return
	}
	f.HubSeq++
	seq := f.HubSeq
	f.HubState.Set(LoadLoading)
	f.HubErr.Set("")
	f.HubResults.Set(nil)

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		items, err := engine.ImageSearch(ctx, term, 15)
		task.post(func() {
			if seq != a.create.HubSeq {
				return
			}
			if err != nil {
				a.create.HubState.Set(LoadError)
				a.create.HubErr.Set(docker.UserMessage(err))
				return
			}
			a.create.HubResults.Set(items)
			a.create.HubState.Set(LoadLoaded)
			a.create.HubErr.Set("")
		})
	})
}

func (a *App) browseVolumeSourceDir(row volumeRow) {
	a.runDaemonTask(func(task daemonTask) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title:     a.tr("Choose host folder to mount"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		chosen := paths[0]
		task.post(func() {
			row.Source.Set(chosen)
		})
	})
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
		k, _, _ := strings.Cut(line, "=")
		if strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("environment line %d %q is not valid: variable key is required", i+1, line)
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

	// Sync structured rows into the raw strings unless Raw mode is active or
	// callers wrote directly to the raw string signals (e.g. unit tests).
	envText := f.Env.Get()
	if !f.EnvRaw.Get() && len(f.EnvRows.Peek()) > 0 {
		envText = f.serializeEnvRows()
		f.Env.Set(envText)
	}
	portsText := f.Ports.Get()
	if !f.PortsRaw.Get() && len(f.PortRows.Peek()) > 0 {
		portsText = f.serializePortRows()
		f.Ports.Set(portsText)
	}
	volsText := f.Volumes.Get()
	if !f.VolumesRaw.Get() && len(f.VolumeRows.Peek()) > 0 {
		volsText = f.serializeVolumeRows()
		f.Volumes.Set(volsText)
	}

	env, err := parseEnvLines(envText)
	if err != nil {
		f.Err.Set(err.Error())
		a.invalidate()
		return
	}
	ports, err := parsePortLines(portsText)
	if err != nil {
		f.Err.Set(err.Error())
		a.invalidate()
		return
	}
	volumes, err := parseVolumeLines(volsText)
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
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, createTimeout)
		defer cancel()
		res, err := engine.ContainerCreate(ctx, spec)
		task.post(func() {
			if gen != a.createGen {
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
			ff.ImagePicker.Set(imagePickerNone)
			ff.Name.Set("")
			ff.Command.Set("")
			ff.WorkingDir.Set("")
			ff.Env.Set("")
			ff.EnvRows.Set(nil)
			ff.Ports.Set("")
			ff.PortRows.Set(nil)
			ff.Volumes.Set("")
			ff.VolumeRows.Set(nil)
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
			a.notice.Set(notice{text: a.trf("Created container %s.", title)})
		})
	})
}

// createDialog draws the Run container modal while create.Open is true.
func (a *App) createDialog() {
	lang := a.lang.Peek()
	f := &a.create
	size := ui.Current().Size()
	ui.Watch(f.Open.Get, func(on, _ bool) {
		// Refuse Escape or backdrop dismissal while container creation is running.
		if !on && f.Running.Peek() {
			f.Open.Set(true)
		}
	})
	ui.Dialog(f.Open, func(panel ui.Element) {
		panel.Label(tr(lang, "Run container")).Style(style.Width(640), style.MaxWidth(720), style.Padding(16, 18), style.Gap(10))

		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
			pageHeading(tr(lang, "Run container"), "box")
			ui.Spacer()
			button.IconButton(tr(lang, "Close"), "x", a.closeCreateForm).Key("create-close").Disabled(f.Running).
				Style(style.Size(24), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted))
		})

		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(func() float32 { return size.Get().Height - 170 })).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Padding(2)).Children(func() {
				singleLine := style.Of(style.Width(style.Fill), style.Background(style.Palette.Background), style.Padding(7, 10))

				// 1. Image: direct input + Local image picker + Docker Hub search.
				a.createImageSection(singleLine)

				// 2. Name & Command side by side.
				ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
						ui.Text(tr(lang, "Name (optional)")).Style(style.FontWeight(500), style.SingleLine(true))
						ui.TextInput(f.Name).Placeholder(tr(lang, "Leave empty for generated name")).Key("create-name").
							Label("Name (optional)").Style(singleLine).Disabled(f.Running)
					})
					ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
						ui.Text(tr(lang, "Command")).Style(style.FontWeight(500), style.SingleLine(true))
						ui.TextInput(f.Command).Placeholder(tr(lang, "Arguments for entrypoint")).Key("create-command").
							Label("Command").Style(singleLine).Disabled(f.Running)
					})
				})

				// 3. Structured Environment variables (with Raw paste toggle).
				a.createEnvSection()

				// 4. Structured Port mappings (with Raw paste toggle).
				a.createPortsSection()

				// 5. Structured Volume mounts (with Browse folder + Raw toggle).
				a.createVolumesSection()

				// 6. Working directory & Restart policy.
				ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4)).Children(func() {
						ui.Text(tr(lang, "Working directory (optional)")).Style(style.FontWeight(500), style.SingleLine(true))
						ui.TextInput(f.WorkingDir).Placeholder("e.g. /app").Key("create-workdir").
							Label("Working directory").Style(singleLine).Disabled(f.Running)
					})
					ui.Column().Style(style.Width(170), style.NoShrink(true), style.Gap(4)).Children(func() {
						ui.Text(tr(lang, "Restart policy")).Style(style.FontWeight(500), style.SingleLine(true))
						choice.Dropdown("Restart policy", restartPolicyOptions, f.RestartPolicy).Key("create-restart").
							Style(style.Width(style.Fill), style.Height(32), style.Padding(2, 8)).Disabled(f.Running)
					})
				})
			})
		})

		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(48)).Children(func() {
				ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Width(style.Fill), style.LineHeight(1.35))
			})
		})
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
			choice.Toggle(tr(lang, "Auto-start"), f.AutoStart).Key("create-autostart").Disabled(f.Running)
			ui.Spacer()
			ui.Show(f.Running, func() { typography.Caption(tr(lang, "Creating…")) })
			button.Ghost(tr(lang, "Cancel"), a.closeCreateForm).Key("create-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Create container"), f.Running, a.createContainer).Key("create-submit").Disabled(f.Running)
		})
	})
}

func (a *App) createImageSection(singleLine style.Attr) {
	lang := a.lang.Peek()
	f := &a.create
	createField(tr(lang, "Image"), func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.TextInput(f.Image).Placeholder(tr(lang, "e.g. alpine:latest or pick Local / Hub")).Key("create-image").
				Label("Image").AutoFocus().
				Style(style.Grow(1), style.Basis(0), style.Background(style.Palette.Background), style.Padding(7, 10)).
				Disabled(f.Running)
			button.IconLabel(tr(lang, "Local"), "layers", func() { a.toggleCreateImagePicker(imagePickerLocal) }).
				Key("create-img-local").Disabled(f.Running).
				Style(style.Height(32), style.Padding(2, 10), style.FontSize(12))
			button.IconLabel(tr(lang, "Hub"), "search", func() { a.toggleCreateImagePicker(imagePickerHub) }).
				Key("create-img-hub").Disabled(f.Running).
				Style(style.Height(32), style.Padding(2, 10), style.FontSize(12))
		})

		ui.Dynamic(func() {
			mode := f.ImagePicker.Get()
			if mode == imagePickerNone {
				return
			}
			if mode == imagePickerLocal {
				a.createLocalImagePicker()
				return
			}
			if mode == imagePickerHub {
				a.createHubImagePicker()
			}
		})
	})
}

func (a *App) createLocalImagePicker() {
	lang := a.lang.Peek()
	f := &a.create
	imgState := a.imagesState.Get()
	allRows := imageRowsOf(a.images.Get())
	q := strings.ToLower(strings.TrimSpace(f.Image.Get()))

	var rows []imageRow
	for _, r := range allRows {
		if r.repo == "<none>" {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(r.ref), q) {
			rows = append(rows, r)
		}
	}

	layout.Panel(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			typography.Caption(tr(lang, "Local images")).Style(style.FontWeight(600))
			ui.Spacer()
			button.Ghost(tr(lang, "Close"), func() { f.ImagePicker.Set(imagePickerNone) }).Key("create-local-close").Style(style.Height(20), style.Padding(0, 6), style.FontSize(11))
		})
		if imgState == LoadLoading {
			typography.Caption(tr(lang, "Loading local images…"))
			return
		}
		if len(rows) == 0 {
			typography.Caption(tr(lang, "No matching local images."))
			return
		}
		ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(160)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
				for _, r := range rows {
					row := r
					ui.ButtonBase().OnClick(func() {
						f.Image.Set(row.ref)
						f.ImagePicker.Set(imagePickerNone)
					}).Key("create-pick-local:"+row.ref).Label(row.ref).
						Style(
							style.Width(style.Fill), style.Padding(5, 8), style.Radius(5), style.Gap(8),
							style.Justify(style.Start), style.Align(style.Center),
							style.Background(style.Palette.Background),
						).Children(func() {
						ui.Icon(icon.Must("layers")).Style(style.Size(13, 13), style.TextColor(style.Palette.Accent), style.NoShrink(true))
						ui.Text(row.ref).Style(style.FontSize(12), style.FontWeight(550), style.TextAlign(style.Start), style.Grow(1), style.Basis(0), style.SingleLine(true), style.Ellipsis("…"))
						ui.Text(formatBytes(row.img.Size)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					})
				}
			})
		})
	}).Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 10), style.Gap(6))
}

func (a *App) createHubImagePicker() {
	lang := a.lang.Peek()
	f := &a.create
	hubState := f.HubState.Get()
	hubErr := f.HubErr.Get()
	results := f.HubResults.Get()

	layout.Panel(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
			ui.TextInput(f.HubQuery).Placeholder(tr(lang, "Search Docker Hub (e.g. nginx, postgres)")).
				OnSubmit(a.searchCreateHub).
				Key("create-hub-query").Label("Search Docker Hub").
				Style(style.Grow(1), style.Basis(0), style.Background(style.Palette.Background), style.Padding(5, 10))
			button.Outline(tr(lang, "Search"), a.searchCreateHub).Key("create-hub-go").Style(style.Height(28), style.Padding(2, 10), style.FontSize(12))
			button.Ghost(tr(lang, "Close"), func() { f.ImagePicker.Set(imagePickerNone) }).Key("create-hub-close").Style(style.Height(24), style.Padding(0, 6), style.FontSize(11))
		})
		switch hubState {
		case LoadLoading:
			typography.Caption(tr(lang, "Searching Docker Hub…"))
		case LoadError:
			ui.Text(tr(lang, hubErr)).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger))
		case LoadLoaded:
			if len(results) == 0 {
				typography.Caption(tr(lang, "No Docker Hub images found."))
				return
			}
			ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(180)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
					for _, item := range results {
						res := item
						ui.ButtonBase().OnClick(func() {
							f.Image.Set(res.Name + ":latest")
							f.ImagePicker.Set(imagePickerNone)
						}).Key("create-pick-hub:"+res.Name).Label("Select "+res.Name).
							Style(
								style.Width(style.Fill), style.Padding(5, 8), style.Radius(5), style.Gap(8),
								style.Justify(style.Start), style.Align(style.Center),
								style.Background(style.Palette.Background),
							).Tooltip(res.Description).Children(func() {
							ui.Text(res.Name).Style(style.FontSize(12), style.FontWeight(600), style.SingleLine(true), style.NoShrink(true))
							if res.IsOfficial {
								display.Badge(tr(lang, "Official"), display.BadgeOptions{Variant: display.BadgeSuccess}).Style(style.AlignSelf(style.Center), style.Padding(0, 5), style.NoShrink(true))
							}
							ui.Text(fmt.Sprintf("★ %d", res.StarCount)).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
							if desc := strings.TrimSpace(res.Description); desc != "" {
								ui.Text(desc).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.Basis(0), style.SingleLine(true), style.Ellipsis("…"))
							}
						})
					}
				})
			})
		default:
			if hubErr != "" {
				ui.Text(tr(lang, hubErr)).Style(style.FontSize(11.5), style.TextColor(style.Palette.Danger))
			} else {
				typography.Caption(tr(lang, "Search Docker Hub to select an image."))
			}
		}
	}).Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 10), style.Gap(6))
}

func (a *App) createEnvSection() {
	lang := a.lang.Peek()
	f := &a.create
	ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
		ui.Dynamic(func() {
			raw := f.EnvRaw.Get()
			rows := f.EnvRows.Get()
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
				ui.Text(tr(lang, "Environment variables")).Style(style.FontWeight(500), style.SingleLine(true))
				ui.Spacer()
				if !raw {
					button.IconLabel(tr(lang, "Add variable"), "plus", func() { f.addEnvRow("", "") }).
						Key("create-env-add").Disabled(f.Running).
						Style(style.Height(24), style.Padding(1, 8), style.FontSize(11.5))
				}
				modeLabel := tr(lang, "Raw")
				if raw {
					modeLabel = tr(lang, "Form")
				}
				button.Ghost(modeLabel, func() {
					if raw {
						f.loadEnvRowsFromRaw(f.Env.Peek())
						f.EnvRaw.Set(false)
					} else {
						f.Env.Set(f.serializeEnvRows())
						f.EnvRaw.Set(true)
					}
				}).Key("create-env-mode").Disabled(f.Running).Style(style.Height(22), style.Padding(1, 6), style.FontSize(11))
			})
			if raw {
				ui.TextArea(f.Env).Placeholder("KEY=value, one per line").Key("create-env").
					Label("Environment variables").
					Style(style.Height(64), style.MinHeight(64), style.Background(style.Palette.Background), style.Width(style.Fill)).
					Disabled(f.Running)
				return
			}
			if len(rows) == 0 {
				typography.Caption(tr(lang, "No environment variables added.")).Style(style.Padding(2, 2))
				return
			}
			cellStyle := style.Of(style.Background(style.Palette.Background), style.Padding(5, 8))
			for _, r := range rows {
				row := r
				idStr := strconv.Itoa(row.ID)
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
					ui.TextInput(row.Key).Placeholder("KEY").Key("create-env-k:"+idStr).Label("Env key").
						Style(style.Grow(2), style.Basis(0), cellStyle).Disabled(f.Running)
					ui.Text("=").Style(style.Font("monospace"), style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.TextInput(row.Value).Placeholder("value").Key("create-env-v:"+idStr).Label("Env value").
						Style(style.Grow(3), style.Basis(0), cellStyle).Disabled(f.Running)
					button.IconButton("Remove env", "trash-2", func() { f.removeEnvRow(row.ID) }).
						Key("create-env-rm:"+idStr).Disabled(f.Running).
						Style(style.Size(26), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.Danger))
				})
			}
		})
	})
}

func (a *App) createPortsSection() {
	lang := a.lang.Peek()
	f := &a.create
	ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
		ui.Dynamic(func() {
			raw := f.PortsRaw.Get()
			rows := f.PortRows.Get()
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
				ui.Text(tr(lang, "Port mappings")).Style(style.FontWeight(500), style.SingleLine(true))
				ui.Spacer()
				if !raw {
					button.IconLabel(tr(lang, "Add port"), "plus", func() { f.addPortRow("", "", "tcp") }).
						Key("create-port-add").Disabled(f.Running).
						Style(style.Height(24), style.Padding(1, 8), style.FontSize(11.5))
				}
				modeLabel := tr(lang, "Raw")
				if raw {
					modeLabel = tr(lang, "Form")
				}
				button.Ghost(modeLabel, func() {
					if raw {
						f.loadPortRowsFromRaw(f.Ports.Peek())
						f.PortsRaw.Set(false)
					} else {
						f.Ports.Set(f.serializePortRows())
						f.PortsRaw.Set(true)
					}
				}).Key("create-ports-mode").Disabled(f.Running).Style(style.Height(22), style.Padding(1, 6), style.FontSize(11))
			})
			if raw {
				ui.TextArea(f.Ports).Placeholder("host:container, one per line (e.g. 8080:80)").Key("create-ports").
					Label("Port mappings").
					Style(style.Height(64), style.MinHeight(64), style.Background(style.Palette.Background), style.Width(style.Fill)).
					Disabled(f.Running)
				return
			}
			if len(rows) == 0 {
				typography.Caption(tr(lang, "No port mappings added.")).Style(style.Padding(2, 2))
				return
			}
			cellStyle := style.Of(style.Background(style.Palette.Background), style.Padding(5, 8))
			for _, r := range rows {
				row := r
				idStr := strconv.Itoa(row.ID)
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
					ui.TextInput(row.Host).Placeholder(tr(lang, "Host port (e.g. 8080)")).Key("create-port-h:"+idStr).Label("Host port").
						Style(style.Grow(1), style.Basis(0), cellStyle).Disabled(f.Running)
					ui.Text("→").Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.TextInput(row.Container).Placeholder(tr(lang, "Container port (e.g. 80)")).Key("create-port-c:"+idStr).Label("Container port").
						Style(style.Grow(1), style.Basis(0), cellStyle).Disabled(f.Running)
					choice.Dropdown("Protocol", portProtocolOptions, row.Protocol).Key("create-port-p:"+idStr).
						Style(style.Width(76), style.NoShrink(true), style.Height(30), style.Padding(2, 6)).Disabled(f.Running)
					button.IconButton("Remove port", "trash-2", func() { f.removePortRow(row.ID) }).
						Key("create-port-rm:"+idStr).Disabled(f.Running).
						Style(style.Size(26), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.Danger))
				})
			}
		})
	})
}

func (a *App) createVolumesSection() {
	lang := a.lang.Peek()
	f := &a.create
	ui.Column().Style(style.Width(style.Fill), style.Gap(5)).Children(func() {
		ui.Dynamic(func() {
			raw := f.VolumesRaw.Get()
			rows := f.VolumeRows.Get()
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
				ui.Text(tr(lang, "Volume mounts (optional)")).Style(style.FontWeight(500), style.SingleLine(true))
				ui.Spacer()
				if !raw {
					button.IconLabel(tr(lang, "Add mount"), "plus", func() { f.addVolumeRow("", "", "rw") }).
						Key("create-vol-add").Disabled(f.Running).
						Style(style.Height(24), style.Padding(1, 8), style.FontSize(11.5))
				}
				modeLabel := tr(lang, "Raw")
				if raw {
					modeLabel = tr(lang, "Form")
				}
				button.Ghost(modeLabel, func() {
					if raw {
						f.loadVolumeRowsFromRaw(f.Volumes.Peek())
						f.VolumesRaw.Set(false)
					} else {
						f.Volumes.Set(f.serializeVolumeRows())
						f.VolumesRaw.Set(true)
					}
				}).Key("create-vols-mode").Disabled(f.Running).Style(style.Height(22), style.Padding(1, 6), style.FontSize(11))
			})
			if raw {
				ui.TextArea(f.Volumes).Placeholder("host_or_volume:container[:ro], one per line").Key("create-volumes").
					Label("Volume mounts").
					Style(style.Height(64), style.MinHeight(64), style.Background(style.Palette.Background), style.Width(style.Fill)).
					Disabled(f.Running)
				return
			}
			if len(rows) == 0 {
				typography.Caption(tr(lang, "No volume mounts added.")).Style(style.Padding(2, 2))
				return
			}
			cellStyle := style.Of(style.Background(style.Palette.Background), style.Padding(5, 8))
			for _, r := range rows {
				row := r
				idStr := strconv.Itoa(row.ID)
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(6)).Children(func() {
					ui.TextInput(row.Source).Placeholder(tr(lang, "Host path or volume name")).Key("create-vol-s:"+idStr).Label("Mount source").
						Style(style.Grow(1), style.Basis(0), cellStyle).Disabled(f.Running)
					button.IconButton(tr(lang, "Browse folder"), "folder-open", func() { a.browseVolumeSourceDir(row) }).
						Key("create-vol-browse:"+idStr).Disabled(f.Running).
						Style(style.Size(26), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted)).
						Tooltip(tr(lang, "Choose host folder"))
					ui.Text("→").Style(style.TextColor(style.Palette.TextMuted), style.NoShrink(true))
					ui.TextInput(row.Target).Placeholder(tr(lang, "Container path (e.g. /data)")).Key("create-vol-t:"+idStr).Label("Mount target").
						Style(style.Grow(1), style.Basis(0), cellStyle).Disabled(f.Running)
					choice.Dropdown("Mount mode", volumeModeOptions, row.Mode).Key("create-vol-m:"+idStr).
						Style(style.Width(64), style.NoShrink(true), style.Height(30), style.Padding(2, 6)).Disabled(f.Running)
					button.IconButton("Remove mount", "trash-2", func() { f.removeVolumeRow(row.ID) }).
						Key("create-vol-rm:"+idStr).Disabled(f.Running).
						Style(style.Size(26), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.Danger))
				})
			}
		})
	})
}

func createField(label string, build func()) {
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Text(label).Style(style.FontWeight(500), style.SingleLine(true))
		build()
	})
}
