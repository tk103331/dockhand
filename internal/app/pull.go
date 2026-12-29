package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// maxPullStatus is how many pull status lines the images page keeps.
const maxPullStatus = 8

// pullImage pulls the image reference in the pull field off the UI thread.
// Progress messages hop to the UI thread through post; on success the image
// list is refreshed, on failure the error shows inline.
func (a *App) pullImage() {
	if a.pullRunning {
		return
	}
	ref := strings.TrimSpace(a.pullRef)
	a.pullErr = ""
	if ref == "" {
		a.pullErr = "Enter an image reference to pull."
		a.invalidate()
		return
	}
	if a.engine == nil {
		a.pullErr = "Docker is not configured: no engine is available."
		a.invalidate()
		return
	}
	a.pullSeq++
	seq := a.pullSeq
	a.pullRunning = true
	a.pullActiveRef = ref
	a.pullProgress = -1 // unknown until a layer reports a total
	a.pullStatus = nil
	a.pullErr = ""
	a.invalidate()

	ctx, cancel := context.WithCancel(context.Background())
	a.pullCancel = cancel
	engine := a.engine
	a.runAsync(func() {
		defer cancel()
		// ImagePull calls progress sequentially on this goroutine, so the
		// layer totals need no lock.
		type layer struct{ cur, tot int64 }
		layers := map[string]layer{}
		progress := func(p docker.PullProgress) {
			line := formatPullProgress(p)
			frac := -1.0
			if p.Total > 0 {
				key := p.ID
				if key == "" {
					key = p.Status
				}
				layers[key] = layer{cur: p.Current, tot: p.Total}
				var cur, tot int64
				for _, l := range layers {
					cur += l.cur
					tot += l.tot
				}
				if tot > 0 {
					frac = float64(cur) / float64(tot)
				}
			}
			a.post(func() {
				if a.closed || seq != a.pullSeq {
					return
				}
				if frac >= 0 {
					if frac > 1 {
						frac = 1
					}
					a.pullProgress = frac
				}
				if line != "" {
					a.appendPullStatus(line)
				}
			})
		}
		res, err := engine.ImagePull(ctx, ref, progress)
		a.post(func() {
			if a.closed || seq != a.pullSeq {
				return
			}
			a.pullCancel = nil
			a.pullRunning = false
			if err != nil {
				a.noteDaemonError(err)
				a.pullErr = docker.UserMessage(err)
				return
			}
			a.pullProgress = 1
			a.pullErr = ""
			target := res.Ref
			if target == "" {
				target = ref
			}
			if res.Digest != "" {
				a.notice = notice{text: fmt.Sprintf("Pulled %s (%s).", target, res.Digest)}
			} else {
				a.notice = notice{text: "Pulled " + target + "."}
			}
			a.RefreshImages()
		})
	})
}

// stopPull cancels an in-flight image pull, invalidates its result and clears
// the running state so the Pull control is usable again. It runs on the UI
// thread and is called when leaving the Images page or closing the window.
func (a *App) stopPull() {
	a.pullSeq++
	if a.pullCancel != nil {
		a.pullCancel()
		a.pullCancel = nil
	}
	a.pullRunning = false
	// Clear the transient status tail so a pull interrupted by leaving the
	// Images page does not leave unfinished download messages behind when the
	// user returns.
	a.pullStatus = nil
	a.pullErr = ""
	a.pullProgress = -1
}

// appendPullStatus adds one line to the pull status tail, dropping the oldest
// beyond maxPullStatus. It runs on the UI thread.
func (a *App) appendPullStatus(line string) {
	a.pullStatus = append(a.pullStatus, line)
	if over := len(a.pullStatus) - maxPullStatus; over > 0 {
		keep := make([]string, len(a.pullStatus)-over)
		copy(keep, a.pullStatus[over:])
		a.pullStatus = keep
	}
}

// formatPullProgress renders one pull progress message as a status line.
func formatPullProgress(p docker.PullProgress) string {
	if p.Error != "" {
		return "Error: " + p.Error
	}
	parts := make([]string, 0, 3)
	if s := strings.TrimSpace(p.Status); s != "" {
		parts = append(parts, s)
	}
	if p.ID != "" {
		parts = append(parts, p.ID)
	}
	line := strings.Join(parts, " ")
	if p.Total > 0 {
		line += fmt.Sprintf(" %.0f%% (%s / %s)", 100*float64(p.Current)/float64(p.Total),
			formatBytes(p.Current), formatBytes(p.Total))
	} else if p.Current > 0 {
		line += " " + formatBytes(p.Current)
	}
	return strings.TrimSpace(line)
}

// pullBar draws the pull field and, while a pull is running or has just
// finished, its progress bar and last status lines.
func (a *App) pullBar(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(8).Children(func() {
		input := ui.TextInput(c.Key("pull-ref"), &a.pullRef).
			Placeholder("Image to pull, e.g. alpine:latest").Label("Image reference").
			Grow(1).Basis(0).MaxWidth(360)
		input.Disabled(a.pullRunning)
		input.OnSubmit(a.pullImage)
		pull := ui.PrimaryButton(c.Key("pull-btn"), "Pull")
		pull.Disabled(a.pullRunning)
		pull.OnClick(a.pullImage)
		if a.pullRunning {
			ui.Spinner(c).Size(14, 14)
		}
	})
	if !a.pullRunning && a.pullErr == "" && len(a.pullStatus) == 0 {
		return
	}
	card := ui.Column(c).FillWidth().Shrink(0).Padding(8, 12).Gap(4).Radius(8).
		Background(t.Surface).Border(1, t.Border)
	card.Children(func() {
		if a.pullRunning {
			ui.Text(c, "Pulling "+a.pullActiveRef).FontSize(12).FontWeight(550).SingleLine().Ellipsis("…").Tooltip(a.pullActiveRef)
			ui.Progress(c, a.pullProgress).Label("Pull progress")
		}
		for _, line := range a.pullStatus {
			ui.Text(c, line).FontSize(11).Font("monospace").TextColor(t.TextMuted).
				SingleLine().Ellipsis("…").Tooltip(line)
		}
		if a.pullErr != "" {
			ui.Text(c, a.pullErr).FontSize(12).TextColor(t.Danger).FillWidth().LineHeight(1.35)
		}
	})
}
