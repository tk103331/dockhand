package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
)

// view builds one frame of the placeholder window. It only reads state; side
// effects run from handled actions (OnClick) after built input is processed.
func (a *App) view(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Padding(24).Gap(14).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, "Dockhand").FontSize(24).Bold()
			if a.version != "" {
				ui.Text(c, "v"+a.version).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Spacer(c)
			if a.containersState == LoadLoading {
				ui.Spinner(c).Size(14, 14)
			}
			ui.Button(c, "Refresh").OnClick(a.RefreshContainers)
		})

		if host := a.Host(); host != "" {
			ui.Text(c, "Docker daemon: "+host).FontSize(12).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
		}

		switch a.containersState {
		case LoadIdle:
			ui.Text(c, "Containers have not been loaded yet.").TextColor(t.TextMuted)
		case LoadLoading:
			ui.Text(c, "Loading containers…").TextColor(t.TextMuted)
		case LoadError:
			ui.Column(c).FillWidth().Gap(10).Children(func() {
				ui.Text(c, a.containersErr).TextColor(t.Danger).MaxWidth(640).LineHeight(1.35)
				ui.PrimaryButton(c, "Retry").OnClick(a.RefreshContainers)
			})
		case LoadLoaded:
			a.containerList(c)
		}
	})
}

// containerList is the placeholder list of containers on the daemon.
func (a *App) containerList(c *ui.Context) {
	t := c.Theme()
	if len(a.containers) == 0 {
		ui.Text(c, "No containers").TextColor(t.TextMuted)
		return
	}
	ui.Textf(c, "%d containers", len(a.containers)).FontSize(13).TextColor(t.TextMuted)
	ui.Scroll(c).FillWidth().Height(440).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			for _, ct := range a.containers {
				containerRow(c, ct)
			}
		})
	})
}

// containerRow shows one container: its name, image, state and status.
func containerRow(c *ui.Context, ct container.Summary) {
	t := c.Theme()
	name := containerName(ct)
	if name == "" {
		name = shortID(ct.ID)
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(8, 10).Radius(8).
		Background(t.Surface).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			ui.Text(c, name).FontSize(13).FontWeight(600).SingleLine().Ellipsis("…")
			detail := ct.Image
			if ct.Status != "" {
				if detail != "" {
					detail += " · "
				}
				detail += ct.Status
			}
			if detail != "" {
				ui.Text(c, detail).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
			}
		})
		state := string(ct.State)
		if state == "" {
			state = "unknown"
		}
		color := t.TextMuted
		if state == "running" {
			color = t.Success
		}
		ui.Text(c, state).FontSize(11.5).TextColor(color)
	})
}

// containerName returns the container's first name without Docker's leading slash.
func containerName(ct container.Summary) string {
	if len(ct.Names) == 0 {
		return ""
	}
	return strings.TrimPrefix(ct.Names[0], "/")
}

// shortID returns the first 12 characters of an ID.
func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
