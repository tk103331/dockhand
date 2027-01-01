package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/icon"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// openPullDialog opens the Pull / Search Hub modal dialog.
func (a *App) openPullDialog() {
	a.pullDlgOpen.Set(true)
	a.invalidate()
}

// closePullDialog dismisses the Pull / Search Hub modal dialog. Any pull in
// flight keeps running in the background and shows a compact banner on Images.
func (a *App) closePullDialog() {
	a.pullDlgOpen.Set(false)
	a.invalidate()
}

// maxPullStatus is how many pull status lines the images page keeps.
const maxPullStatus = 8

// pullImage pulls the image reference in the pull field off the UI thread.
// Progress messages hop to the UI thread through post; on success the image
// list is refreshed, on failure the error shows inline.
func (a *App) pullImage() {
	a.pullDlgOpen.Set(true)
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
				a.notice.Set(notice{text: a.trf("Pulled %s (%s).", target, res.Digest)})
			} else {
				a.notice.Set(notice{text: a.trf("Pulled %s.", target)})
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
	a.pullDlgOpen.Set(false)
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
// pullStatusBanner shows a compact 1-line progress bar on the Images page only
// when a pull is running in the background while the Pull dialog is closed.
func (a *App) pullStatusBanner() {
	lang := a.lang.Peek()
	ui.Dynamic(func() {
		if !a.pullRunning.Get() || a.pullDlgOpen.Get() {
			return
		}
		ref := a.pullActiveRef.Get()
		pullingText := "Pulling " + ref + "…"
		if lang == langZH {
			pullingText = "正在拉取 " + ref + "…"
		}
		ui.Row().Style(
			style.Width(style.Fill), style.MinHeight(36), style.NoShrink(true),
			style.Padding(6, 10), style.Radius(8), style.Gap(8),
			style.Align(style.Center),
			style.Background(style.Palette.Accent.Alpha(0.10)),
			style.BorderWidth(1), style.BorderColor(style.Palette.Accent.Alpha(0.32)),
		).Children(func() {
			ui.Spinner().Style(style.Size(14), style.AlignSelf(style.Center), style.NoShrink(true))
			ui.Text(pullingText).Style(style.FontSize(12), style.FontWeight(550), style.AlignSelf(style.Center), style.SingleLine(true), style.Ellipsis("…"))
			ui.Spacer()
			button.Outline(tr(lang, "Details"), a.openPullDialog).Key("pull-banner-open").Style(style.Height(26), style.AlignSelf(style.Center), style.Padding(2, 10), style.FontSize(11.5))
			button.Ghost(tr(lang, "Cancel pull"), a.stopPull).Key("pull-banner-cancel").Style(style.Height(26), style.AlignSelf(style.Center), style.Padding(2, 8), style.FontSize(11.5))
		})
	})
}

// pullDialog draws the Pull & Search Hub modal dialog.
func (a *App) pullDialog() {
	lang := a.lang.Peek()
	ui.Dialog(a.pullDlgOpen, func(panel ui.Element) {
		panel.Label(tr(lang, "Pull / Search image")).Style(style.Width(640), style.MaxWidth(720), style.MinHeight(240), style.Padding(16, 18), style.Gap(10))
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.NoShrink(true)).Children(func() {
			pageHeading(tr(lang, "Pull / Search image"), "layers")
			ui.Spacer()
			typography.Caption("ESC").Style(style.Font("monospace"), style.FontSize(10.5))
			button.IconButton(tr(lang, "Close"), "x", a.closePullDialog).Key("pull-dlg-close").
				Style(style.Size(24), style.BorderWidth(0), style.Background(style.Transparent), style.TextColor(style.Palette.TextMuted))
		})

		ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
			refInput := ui.TextInput(a.pullRef).
				Placeholder(tr(lang, "Image to pull, e.g. alpine:latest")).
				OnSubmit(a.pullImage).
				Key("pull-ref").
				Label("Image reference").
				AutoFocus().
				Style(style.Grow(1), style.Basis(0), style.Background(style.Palette.Background), style.Padding(7, 12))
			refInput.Disabled(a.pullRunning)
			button.LoadingButton(tr(lang, "Pull"), a.pullRunning, a.pullImage).Key("pull-btn").Disabled(a.pullRunning)
			toolbarButton(tr(lang, "Search Hub"), "search", a.searchHub).Key("hub-search-btn").Disabled(a.pullRunning)
			ui.Show(a.pullRunning, func() {
				button.Outline(tr(lang, "Cancel pull"), a.stopPull).Key("pull-cancel")
			})
		})

		hasPullStatus := func() bool {
			return a.pullRunning.Get() || a.pullErr.Get() != "" || len(a.pullStatus.Get()) > 0
		}
		ui.Show(func() bool { return !a.hubSearch.Open.Get() && !hasPullStatus() }, func() {
			ui.Column().Style(style.Width(style.Fill), style.MinHeight(130), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).Children(func() {
				ui.Icon(icon.Must("search")).Style(style.Size(28), style.TextColor(style.Palette.TextMuted))
				typography.Caption(tr(lang, "Enter an image name to pull it, or search Docker Hub by keyword."))
			})
		})
		a.hubSearchPanel()

		ui.Show(hasPullStatus, func() {
			layout.Panel(func() {
				ui.Show(a.pullRunning, func() {
					ui.Text(func() string {
						if lang == langZH {
							return "正在拉取 " + a.pullActiveRef.Get()
						}
						return "Pulling " + a.pullActiveRef.Get()
					}).Style(style.FontSize(12), style.FontWeight(550), style.SingleLine(true), style.Ellipsis("…")).Tooltip(a.pullActiveRef)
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
					ui.Text(func() string { return tr(lang, a.pullErr.Get()) }).Style(style.FontSize(12), style.TextColor(style.Palette.Danger), style.Width(style.Fill), style.LineHeight(1.35))
				})
			}).Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8, 12), style.Gap(4))
		})
	})
}

// searchHub queries Docker Hub for the term currently entered in pullRef.
func (a *App) searchHub() {
	a.pullDlgOpen.Set(true)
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
	lang := a.lang.Peek()
	hs := &a.hubSearch
	ui.Show(hs.Open, func() {
		layout.Panel(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				a.sectionHeading("Docker Hub results", "globe")
				ui.Spacer()
				button.Ghost(tr(lang, "Close"), func() { hs.Open.Set(false) }).Key("hub-close").Style(style.Height(24), style.Padding(1, 8))
			})
			ui.Dynamic(func() {
				switch hs.State.Get() {
				case LoadLoading:
					ui.Text(tr(lang, "Searching Docker Hub…")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
					return
				case LoadError:
					ui.Text(tr(lang, hs.Err.Get())).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
					return
				}
				results := hs.Results.Get()
				if len(results) == 0 {
					typography.Caption(tr(lang, "No images found on Docker Hub."))
					return
				}
				ui.ScrollView().Style(style.Width(style.Fill), style.MaxHeight(180)).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
						for _, item := range results {
							r := item
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8), style.Padding(4, 6), style.Radius(6), style.Background(style.Palette.Background)).Children(func() {
								ui.Text(r.Name).Style(style.FontSize(12.5), style.FontWeight(600), style.SingleLine(true))
								if r.IsOfficial {
									display.Badge(tr(lang, "Official"), display.BadgeOptions{Variant: display.BadgeSuccess})
								}
								typography.Caption(fmt.Sprintf("★ %d", r.StarCount)).Style(style.SingleLine(true))
								ui.Text(r.Description).Style(style.FontSize(11.5), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.Basis(0), style.SingleLine(true), style.Ellipsis("…")).Tooltip(r.Description)
								button.Outline(tr(lang, "Pull"), func() {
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
