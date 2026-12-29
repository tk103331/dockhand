package app

import (
	"context"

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
	a.eventsPaused = false
	a.eventsErr = ""
	a.eventsErrKind = ""
	if a.engine == nil {
		a.eventsState = LoadError
		a.eventsErr = "Docker is not configured: no engine is available."
		a.eventsErrKind = docker.KindUnavailable
		a.invalidate()
		return
	}
	a.eventsSeq++
	seq := a.eventsSeq
	ctx, cancel := context.WithCancel(context.Background())
	a.eventsCancel = cancel
	a.eventsStreaming = true
	a.eventsState = LoadLoading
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
				a.eventsState = LoadError
				a.eventsErr = docker.UserMessage(err)
				a.eventsErrKind = docker.KindOf(err)
				a.eventsStreaming = false
				a.eventsCancel = nil
				a.noteDaemonError(err)
			})
			return
		}
		a.post(func() {
			if a.closed || seq != a.eventsSeq {
				return
			}
			if a.eventsState == LoadLoading {
				a.eventsState = LoadLoaded
			}
			a.eventsErr = ""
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
				a.eventsStreaming = false
				a.eventsCancel = nil
				if a.eventsState == LoadLoading {
					a.eventsState = LoadLoaded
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
					if a.closed || seq != a.eventsSeq || a.eventsPaused {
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
					a.eventsState = LoadError
					a.eventsErr = docker.UserMessage(err)
					a.eventsErrKind = docker.KindOf(err)
					a.eventsStreaming = false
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
	a.eventsStreaming = false
}

// toggleEvents pauses the stream (keeping the list so far) or resumes it.
func (a *App) toggleEvents() {
	if a.eventsStreaming {
		a.eventsPaused = true
		a.stopEvents()
		if a.eventsState == LoadLoading {
			// Pausing before the subscription finished loading must not strand
			// the page on "Subscribing…" forever.
			a.eventsState = LoadLoaded
		}
		a.invalidate()
		return
	}
	a.eventsPaused = false
	a.startEvents()
}

// clearEvents empties the events list without touching the subscription.
func (a *App) clearEvents() {
	a.events = nil
	a.invalidate()
}

// prependEvent adds ev as the newest event, dropping the oldest beyond
// maxEvents. It runs on the UI thread.
func (a *App) prependEvent(ev docker.Event) {
	a.eventsNextID++
	entry := eventEntry{num: a.eventsNextID, ev: ev}
	a.events = append([]eventEntry{entry}, a.events...)
	if len(a.events) > maxEvents {
		a.events = a.events[:maxEvents]
	}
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
func (a *App) eventsView(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, "Events").FontSize(20).Bold().SingleLine()
		if a.eventsStreaming {
			ui.Spinner(c).Size(14, 14)
		}
		ui.Spacer(c)
		toggle := "Resume"
		if a.eventsStreaming {
			toggle = "Pause"
		}
		ui.Button(c.Key("events-toggle"), toggle).OnClick(a.toggleEvents)
		ui.Button(c.Key("events-clear"), "Clear").OnClick(a.clearEvents)
	})

	switch a.eventsState {
	case LoadIdle:
		ui.Text(c, "Events have not been loaded yet.").TextColor(t.TextMuted)
		return
	case LoadError:
		a.errorState(c, "Could not subscribe to events", a.eventsErr, a.eventsErrKind == docker.KindUnavailable, func() {
			a.RefreshStatus()
			a.startEvents()
		})
		return
	case LoadLoading:
		ui.Text(c, "Subscribing to Docker events…").FontSize(12.5).TextColor(t.TextMuted)
		return
	}

	label := plural(len(a.events), "event", "events")
	if !a.eventsStreaming && !a.eventsPaused {
		label += " · stream ended"
	}
	if a.eventsPaused {
		label += " · paused"
	}
	ui.Text(c, label).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)

	if len(a.events) == 0 {
		text := "Waiting for events…"
		if a.eventsPaused {
			text = "Paused. Press Resume to keep receiving events."
		}
		ui.Text(c, text).FontSize(12.5).TextColor(t.TextMuted)
		return
	}

	rows := a.events
	cols := []ui.TableColumn{
		{Title: "Time", Width: 172},
		{Title: "Type", Width: 104},
		{Title: "Action", MinWidth: 120},
		{Title: "Actor", MinWidth: 140},
	}
	a.eventsList.Key = func(i int) any { return rows[i].num }
	a.eventsList.Label = func(i int) string {
		ev := rows[i].ev
		return "event " + ev.Type + " " + ev.Action + " " + actorLabel(ev)
	}
	ui.Table(c, &a.eventsList, cols, len(rows), func(row, col int) {
		ev := rows[row].ev
		switch col {
		case 0:
			ui.Text(c, formatUnix(ev.Time)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		case 1:
			ui.Text(c, ev.Type).FontSize(12.5).SingleLine().Ellipsis("…").Tooltip(ev.Type)
		case 2:
			ui.Text(c, ev.Action).FontSize(12.5).FontWeight(550).SingleLine().Ellipsis("…").Tooltip(ev.Action)
		case 3:
			actor := actorLabel(ev)
			el := ui.Text(c, actor).FontSize(12.5).SingleLine().Ellipsis("…").Tooltip(actor)
			if ev.ActorID != "" {
				el.Tooltip(actor + "\n" + ev.ActorID)
			}
		}
	}).Grow(1)
}
