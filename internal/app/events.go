package app

import (
	"context"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"dockhand/internal/docker"
)

// maxEvents is how many daemon events the events view keeps in memory.
const maxEvents = 500

// startEvents subscribes to the daemon's live event stream. It runs off the
// UI thread via runAsync and posts each event to the UI thread; the
// subscription is canceled by stopEvents (navigate away, pause, close) and
// the reader exits on ctx.Done even if a broken engine fails to close its
// channel. Subscription failures — an immediate connection error or a later
// mid-stream decode error — are rendered on the events page rather than
// discarded.
func (a *App) startEvents() {
	a.stopEvents()
	a.eventsPaused.Set(false)
	a.eventsErr.Set("")
	a.eventsErrKind.Set(docker.Kind(""))
	if a.engine == nil {
		a.eventsState.Set(LoadError)
		a.eventsErr.Set("Docker is not configured: no engine is available.")
		a.eventsErrKind.Set(docker.KindUnavailable)
		a.invalidate()
		return
	}
	a.eventsSeq++
	seq := a.eventsSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.eventsCancel = cancel
	a.eventsStreaming.Set(true)
	a.eventsState.Set(LoadLoading)
	a.invalidate()

	engine := a.engine
	a.runAsync(func() {
		stream, err := engine.Events(ctx, "")
		if err != nil {
			cancel()
			a.post(func() {
				if a.closed || seq != a.eventsSeq {
					return
				}
				a.eventsState.Set(LoadError)
				a.eventsErr.Set(docker.UserMessage(err))
				a.eventsErrKind.Set(docker.KindOf(err))
				a.eventsStreaming.Set(false)
				a.eventsCancel = nil
				a.noteDaemonError(err)
			})
			return
		}
		a.post(func() {
			if a.closed || seq != a.eventsSeq {
				return
			}
			if a.eventsState.Get() == LoadLoading {
				a.eventsState.Set(LoadLoaded)
			}
			a.eventsErr.Set("")
		})

		var eventsCh <-chan docker.Event
		if stream.Events == nil {
			// A contract-violating engine returned no stream; treat it as an
			// empty one instead of blocking on a nil channel.
			ch := make(chan docker.Event)
			close(ch)
			eventsCh = ch
		} else {
			eventsCh = stream.Events
		}
		var errCh <-chan error
		if stream.Err == nil {
			ch := make(chan error)
			close(ch)
			errCh = ch
		} else {
			errCh = stream.Err
		}

		finish := func() {
			a.post(func() {
				if a.closed || seq != a.eventsSeq {
					return
				}
				a.eventsStreaming.Set(false)
				a.eventsCancel = nil
				if a.eventsState.Get() == LoadLoading {
					a.eventsState.Set(LoadLoaded)
				}
			})
		}

		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-eventsCh:
				if !ok {
					// The events channel closed, but a terminal error may still
					// be buffered on the error channel. Keep waiting for it
					// instead of recording normal completion and dropping the
					// failure nondeterministically.
					eventsCh = nil
					if errCh == nil {
						finish()
						return
					}
					continue
				}
				got := ev
				a.post(func() {
					if a.closed || seq != a.eventsSeq || a.eventsPaused.Get() {
						return
					}
					a.prependEvent(got)
				})
			case err, ok := <-errCh:
				if !ok {
					// The subscription ended without an error; keep waiting for
					// the events channel to close unless it already has.
					errCh = nil
					if eventsCh == nil {
						finish()
						return
					}
					continue
				}
				if err == nil {
					continue
				}
				a.post(func() {
					if a.closed || seq != a.eventsSeq {
						return
					}
					a.eventsState.Set(LoadError)
					a.eventsErr.Set(docker.UserMessage(err))
					a.eventsErrKind.Set(docker.KindOf(err))
					a.eventsStreaming.Set(false)
					a.eventsCancel = nil
					a.noteDaemonError(err)
				})
				return
			}
		}
	})
}

// stopEvents cancels the event subscription and discards posts still in
// flight from it.
func (a *App) stopEvents() {
	if a.eventsCancel != nil {
		a.eventsCancel()
		a.eventsCancel = nil
	}
	a.eventsSeq++
	a.eventsStreaming.Set(false)
}

// toggleEvents pauses the stream (keeping the list so far) or resumes it.
func (a *App) toggleEvents() {
	if a.eventsStreaming.Get() {
		a.eventsPaused.Set(true)
		a.stopEvents()
		if a.eventsState.Get() == LoadLoading {
			// Pausing before the subscription finished loading must not strand
			// the page on "Subscribing…" forever.
			a.eventsState.Set(LoadLoaded)
		}
		a.invalidate()
		return
	}
	a.eventsPaused.Set(false)
	a.startEvents()
}

// clearEvents empties the events list without touching the subscription.
func (a *App) clearEvents() {
	a.events.Set(nil)
	a.invalidate()
}

// prependEvent adds ev as the newest event, dropping the oldest beyond
// maxEvents. It runs on the UI thread.
func (a *App) prependEvent(ev docker.Event) {
	a.eventsNextID++
	entry := eventEntry{num: a.eventsNextID, ev: ev}
	events := append([]eventEntry{entry}, a.events.Get()...)
	if len(events) > maxEvents {
		events = events[:maxEvents]
	}
	a.events.Set(events)
}

// actorLabel is the name of the event's actor, or its short ID when it has
// no name.
func actorLabel(ev docker.Event) string {
	if ev.ActorName != "" {
		return ev.ActorName
	}
	if ev.ActorID != "" {
		return shortID(ev.ActorID)
	}
	return "—"
}

// eventsView draws the daemon event stream, newest first.
func (a *App) eventsView() {
	lang := a.lang.Peek()
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		typography.Heading(tr(lang, "Events"), 3).Style(s.SingleLine(true))
		ui.Show(func() bool { return a.eventsStreaming.Get() && a.eventsState.Get() == LoadLoaded }, func() {
			display.StatusBadge(tr(lang, "Live"), true).Style(s.AlignSelf(s.Center))
		})
		ui.Spacer()
		ui.Show(func() bool { return a.eventsStreaming.Get() }, func() {
			button.IconLabel(tr(lang, "Pause"), "pause", a.toggleEvents).Key("events-toggle")
		}, func() {
			button.IconLabel(tr(lang, "Resume"), "play", a.toggleEvents).Key("events-toggle")
		})
		button.IconLabel(tr(lang, "Clear"), "list-x", a.clearEvents).Key("events-clear")
	})

	ui.Dynamic(func() {
		switch a.eventsState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Events have not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			a.errorState("Could not subscribe to events", a.eventsErr.Get(), a.eventsErrKind.Get() == docker.KindUnavailable, func() {
				a.RefreshStatus()
				a.startEvents()
			})
			return
		case LoadLoading:
			ui.Text(tr(lang, "Subscribing to Docker events…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		label := trPlural(lang, len(a.events.Get()), "event", "events", "条事件")
		if !a.eventsStreaming.Get() && !a.eventsPaused.Get() {
			if lang == langZH {
				label += " · 流已结束"
			} else {
				label += " · stream ended"
			}
		}
		if a.eventsPaused.Get() {
			label += " · " + tr(lang, "paused")
		}
		typography.Caption(label).Style(s.NoShrink(true))

		if len(a.events.Get()) == 0 {
			text := tr(lang, "Waiting for events…")
			if a.eventsPaused.Get() {
				text = tr(lang, "Paused. Press Resume to keep receiving events.")
			}
			ui.Text(text).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		}

		rows := a.events.Get()
		cols := []ui.TableColumn{
			{Title: tr(lang, "Time"), Width: 172},
			{Title: tr(lang, "Type"), Width: 104},
			{Title: tr(lang, "Action"), MinWidth: 120},
			{Title: tr(lang, "Actor"), MinWidth: 140},
		}
		data.DataTable("Events", rows, func(e eventEntry) int { return e.num }, cols, func(e eventEntry, col int) {
			ev := e.ev
			switch col {
			case 0:
				ui.Text(formatUnix(ev.Time)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			case 1:
				ui.Text(ev.Type).Style(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ev.Type)
			case 2:
				ui.Text(ev.Action).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ev.Action)
			case 3:
				actor := actorLabel(ev)
				el := ui.Text(actor).Style(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(actor)
				if ev.ActorID != "" {
					el.Tooltip(actor + "\n" + ev.ActorID)
				}
			}
		}, data.DataTableOptions[int]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}
