package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// maxPullStatus is how many pull status lines the images page keeps.
const maxPullStatus = 8

// pullImage pulls the image reference in the pull field off the UI thread.
// Progress messages hop to the UI thread through post; on success the image
// list is refreshed, on failure the error shows inline.
func (a *App) pullImage() {
	if a.pullRunning.Get() {
		return
	}
	ref := strings.TrimSpace(a.pullRef.Get())
	a.pullErr.Set("")
	if ref == "" {
		a.pullErr.Set("Enter an image reference to pull.")
		a.invalidate()
		return
	}
	if a.engine == nil {
		a.pullErr.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	a.pullSeq++
	seq := a.pullSeq
	a.pullRunning.Set(true)
	a.pullActiveRef.Set(ref)
	a.pullProgress.Set(-1) // unknown until a layer reports a total
	a.pullStatus.Set(nil)
	a.pullErr.Set("")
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
					a.pullProgress.Set(frac)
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
			a.pullRunning.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.pullErr.Set(docker.UserMessage(err))
				return
			}
			a.pullProgress.Set(1)
			a.pullErr.Set("")
			target := res.Ref
			if target == "" {
				target = ref
			}
			if res.Digest != "" {
				a.notice.Set(notice{text: fmt.Sprintf("Pulled %s (%s).", target, res.Digest)})
			} else {
				a.notice.Set(notice{text: "Pulled " + target + "."})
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
	a.pullRunning.Set(false)
	// Clear the transient status tail so a pull interrupted by leaving the
	// Images page does not leave unfinished download messages behind when the
	// user returns.
	a.pullStatus.Set(nil)
	a.pullErr.Set("")
	a.pullProgress.Set(-1)
}

// appendPullStatus adds one line to the pull status tail, dropping the oldest
// beyond maxPullStatus. It runs on the UI thread.
func (a *App) appendPullStatus(line string) {
	status := append([]string(nil), a.pullStatus.Get()...)
	status = append(status, line)
	if over := len(status) - maxPullStatus; over > 0 {
		keep := make([]string, len(status)-over)
		copy(keep, status[over:])
		status = keep
	}
	a.pullStatus.Set(status)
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
func (a *App) pullBar() {
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		// TextField forwards edits but does not expose Enter submission.
		input := ui.TextInput(a.pullRef).
			Placeholder("Image to pull, e.g. alpine:latest").
			OnSubmit(a.pullImage).
			Key("pull-ref").
			Label("Image reference").
			Style(style.Grow(1), style.Basis(0), style.MaxWidth(400), style.Padding(7, 12))
		input.Disabled(a.pullRunning)
		button.LoadingButton("Pull", a.pullRunning, a.pullImage).Key("pull-btn").Disabled(a.pullRunning)
		button.IconLabel("Search Hub", "search", a.searchHub).Key("hub-search-btn").Disabled(a.pullRunning)
		ui.Show(a.pullRunning, func() {
			button.Outline("Cancel pull", a.stopPull).Key("pull-cancel")
		})
	})

	a.hubSearchPanel()

	ui.Show(func() bool { return a.pullRunning.Get() || a.pullErr.Get() != "" || len(a.pullStatus.Get()) > 0 }, func() {
		layout.Panel(func() {
			ui.Show(a.pullRunning, func() {
				ui.Text(func() string { return "Pulling " + a.pullActiveRef.Get() }).Style(style.FontSize(12), style.FontWeight(550), style.SingleLine(true), style.Ellipsis("…")).Tooltip(a.pullActiveRef)
				// Show only the busy indicator until Docker reports a total.
				ui.Show(func() bool { return a.pullProgress.Get() >= 0 }, func() {
					feedback.ProgressBar("Pull progress", a.pullProgress)
				})
			})
			ui.Dynamic(func() {
				for _, line := range a.pullStatus.Get() {
					ui.Text(line).Style(style.FontSize(11), style.Font("monospace"), style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.Ellipsis("…")).Tooltip(line)
				}
			})
			ui.Show(func() bool { return a.pullErr.Get() != "" }, func() {
				ui.Text(a.pullErr).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Width(style.Fill), style.LineHeight(1.35))
			})
		}).Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 12), style.Gap(4))
	})
}

// searchHub queries Docker Hub for the term currently entered in pullRef.
func (a *App) searchHub() {
	term := strings.TrimSpace(a.pullRef.Get())
	if term == "" {
		a.pullErr.Set("Enter a search term or image name first.")
		a.invalidate()
		return
	}
	if a.engine == nil {
		a.pullErr.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	a.pullErr.Set("")
	hs := &a.hubSearch
	hs.Seq++
	seq := hs.Seq
	hs.Query.Set(term)
	hs.Open.Set(true)
	hs.State.Set(LoadLoading)
	hs.Err.Set("")
	hs.Results.Set(nil)

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		items, err := engine.ImageSearch(ctx, term, 15)
		a.post(func() {
			if a.closed || seq != a.hubSearch.Seq {
				return
			}
			if err != nil {
				a.hubSearch.State.Set(LoadError)
				a.hubSearch.Err.Set(docker.UserMessage(err))
				return
			}
			a.hubSearch.Results.Set(items)
			a.hubSearch.State.Set(LoadLoaded)
			a.hubSearch.Err.Set("")
		})
	})
}

func (a *App) hubSearchPanel() {
	hs := &a.hubSearch
	ui.Show(hs.Open, func() {
		layout.Panel(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				sectionHeading("Docker Hub results", "globe")
				ui.Spacer()
				button.Ghost("Close", func() { hs.Open.Set(false) }).Key("hub-close").Style(style.Height(24), style.Padding(1, 8))
			})
			ui.Dynamic(func() {
				switch hs.State.Get() {
				case LoadLoading:
					ui.Text("Searching Docker Hub…").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					return
				case LoadError:
					ui.Text(hs.Err.Get()).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
					return
				}
				results := hs.Results.Get()
				if len(results) == 0 {
					typography.Caption("No images found on Docker Hub.")
					return
				}
				ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(180)).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						for _, item := range results {
							r := item
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Padding(4, 6), style.Radius(6), style.Background(style.Palette.Background)).Children(func() {
								ui.Text(r.Name).Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
								if r.IsOfficial {
									display.Badge("Official", display.BadgeOptions{Variant: display.BadgeSuccess})
								}
								typography.Caption(fmt.Sprintf("★ %d", r.StarCount)).Style(style.SingleLine(true))
								ui.Text(r.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.Basis(0), style.SingleLine(true), style.Ellipsis("…")).Tooltip(r.Description)
								button.Outline("Pull", func() {
									a.pullRef.Set(r.Name + ":latest")
									hs.Open.Set(false)
									a.pullImage()
								}).Key("hub-pull:"+r.Name).Style(style.Height(24), style.Padding(1, 8))
							})
						}
					})
				})
			})
		}).Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 12), style.Gap(6))
	})
}
