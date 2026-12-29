package app

import (
	"context"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/image"

	"dockhand/internal/docker"
)

func TestEventsStreamsNewestFirstAndRenders(t *testing.T) {
	ch1 := make(chan docker.Event)
	ch2 := make(chan docker.Event)
	var subCalls atomic.Int64
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		events: func(_ context.Context, since string) (docker.EventStream, error) {
			if since != "" {
				t.Errorf("Events since = %q, want live", since)
			}
			if subCalls.Add(1) == 1 {
				return docker.EventStream{Events: ch1}, nil
			}
			return docker.EventStream{Events: ch2}, nil
		},
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
	}
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	p := newPumper(sched)
	baseline := runtime.NumGoroutine()

	click(t, tt, "Events")
	if a.Page() != pageEvents {
		t.Fatalf("page = %q, want events", a.Page())
	}
	if !tt.HasText("Subscribing to Docker events…") || !tt.HasText("Pause") || tt.HasExactText("Live") {
		t.Fatalf("unexpected subscription state: %v", tt.Texts())
	}
	p.until(t, "events subscribed", func() bool { return a.eventsState.Get() == LoadLoaded && a.eventsStreaming.Get() })
	tt.Frame()
	if !tt.HasText("Waiting for events…") || !tt.HasExactText("Live") {
		t.Fatalf("waiting state missing; texts: %v", tt.Texts())
	}

	events := []docker.Event{
		{Type: "container", Action: "start", ActorID: "aaaa1111bbbb2222", ActorName: "web", Time: 1767323045},
		{Type: "container", Action: "die", ActorID: "aaaa1111bbbb2222", ActorName: "web", Time: 1767323050},
		{Type: "network", Action: "connect", ActorID: "cccc3333dddd4444", ActorName: "", Time: 1767323060},
	}
	for _, ev := range events {
		ch1 <- ev
	}
	p.until(t, "three events", func() bool { return len(a.events.Get()) == 3 })
	tt.Frame()
	if a.events.Get()[0].ev.Action != "connect" || a.events.Get()[1].ev.Action != "die" || a.events.Get()[2].ev.Action != "start" {
		t.Fatalf("events not newest first: %+v", a.events.Get())
	}
	for _, want := range []string{
		"Events", "Pause", "Clear", "3 events", "Time", "Type", "Action", "Actor",
		"container", "die", "connect", "web", "network", "cccc3333dddd",
		"2026-01-02 03:04:05 UTC",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Pause cancels the stream and keeps the events received so far.
	click(t, tt, "Pause")
	if a.eventsStreaming.Get() || !a.eventsPaused.Get() || !tt.HasText("Resume") || tt.HasText("Pause") {
		t.Fatalf("after Pause: streaming=%v paused=%v texts=%v", a.eventsStreaming.Get(), a.eventsPaused.Get(), tt.Texts())
	}
	if len(a.events.Get()) != 3 {
		t.Fatalf("events lost on pause: %d", len(a.events.Get()))
	}

	// Clear empties the list while paused.
	click(t, tt, "Clear")
	if len(a.events.Get()) != 0 || !tt.HasText("0 events") || !tt.HasText("Paused. Press Resume to keep receiving events.") {
		t.Fatalf("after Clear: events=%d texts=%v", len(a.events.Get()), tt.Texts())
	}

	// Resume opens a fresh subscription.
	click(t, tt, "Resume")
	p.until(t, "resubscribed", func() bool {
		return a.eventsStreaming.Get() && a.eventsState.Get() == LoadLoaded && subCalls.Load() >= 2
	})
	tt.Frame()
	ch2 <- docker.Event{Type: "image", Action: "pull", ActorName: "alpine:latest", Time: 1767323070}
	p.until(t, "resumed event", func() bool { return len(a.events.Get()) == 1 })
	tt.Frame()
	if !tt.HasText("image") || !tt.HasText("alpine:latest") || !tt.HasText("Pause") {
		t.Fatalf("resumed event not rendered; texts: %v", tt.Texts())
	}

	// Navigating away cancels the subscription and exits the reader goroutine,
	// even though the fake channel is never closed.
	click(t, tt, "Images")
	p.until(t, "images loaded", func() bool { return a.ImageState() == LoadLoaded })
	if a.eventsStreaming.Get() || a.eventsCancel != nil {
		t.Fatalf("event stream still live after navigating away: streaming=%v", a.eventsStreaming.Get())
	}
	waitGoroutines(t, baseline)
}

func TestEventsCapAndNewestFirst(t *testing.T) {
	sched := &manualScheduler{}
	a := New(Options{Engine: &fakeEngine{host: "unix:///x"}, Async: sched.async, Post: sched.post})
	for i := 0; i < maxEvents+15; i++ {
		a.prependEvent(docker.Event{Type: "container", Action: fmt.Sprintf("a%d", i), ActorName: "web", Time: int64(1000 + i)})
	}
	if len(a.events.Get()) != maxEvents {
		t.Fatalf("events = %d, want %d", len(a.events.Get()), maxEvents)
	}
	if a.events.Get()[0].ev.Action != fmt.Sprintf("a%d", maxEvents+14) {
		t.Fatalf("newest = %q", a.events.Get()[0].ev.Action)
	}
	if a.events.Get()[len(a.events.Get())-1].ev.Action != "a15" {
		t.Fatalf("oldest kept = %q, want a15", a.events.Get()[len(a.events.Get())-1].ev.Action)
	}
}

func TestEventsSubscribeErrorAndRetry(t *testing.T) {
	const msg = "Cannot reach the Docker daemon at unix:///x."
	var fail atomic.Bool
	fail.Store(true)
	ch := make(chan docker.Event)
	close(ch)
	engine := &fakeEngine{
		host: "unix:///x",
		events: func(context.Context, string) (docker.EventStream, error) {
			if fail.Load() {
				return docker.EventStream{}, &docker.Error{Op: "Events", Kind: docker.KindUnavailable, Host: "unix:///x", Message: msg}
			}
			return docker.EventStream{Events: ch}, nil
		},
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	click(t, tt, "Events")
	if a.Page() != pageEvents || a.eventsState.Get() != LoadError {
		t.Fatalf("page=%q state=%v", a.Page(), a.eventsState.Get())
	}
	for _, want := range []string{"Docker daemon unreachable", msg, "Retry"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	fail.Store(false)
	click(t, tt, "Retry")
	if a.eventsState.Get() != LoadLoaded || !tt.HasText("Waiting for events…") {
		t.Fatalf("after retry: state=%v texts=%v", a.eventsState.Get(), tt.Texts())
	}
}

func TestEventsNilStreamIsEmptyStream(t *testing.T) {
	engine := &fakeEngine{
		host:   "unix:///x",
		events: func(context.Context, string) (docker.EventStream, error) { return docker.EventStream{}, nil },
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageEvents)
	tt.Frame()
	if a.eventsState.Get() != LoadLoaded || !tt.HasText("Waiting for events…") {
		t.Fatalf("state=%v texts=%v", a.eventsState.Get(), tt.Texts())
	}
	if a.eventsStreaming.Get() {
		t.Fatal("nil stream still marked streaming")
	}
}

func TestEventsPauseWhileLoadingShowsPaused(t *testing.T) {
	sched := &manualScheduler{}
	a := New(Options{Engine: &fakeEngine{host: "unix:///x"}, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageEvents)
	tt.Frame()
	if a.eventsState.Get() != LoadLoading || !a.eventsStreaming.Get() {
		t.Fatalf("state=%v streaming=%v", a.eventsState.Get(), a.eventsStreaming.Get())
	}
	click(t, tt, "Pause") // pause before the subscription finished loading
	if a.eventsState.Get() != LoadLoaded || a.eventsStreaming.Get() || !a.eventsPaused.Get() {
		t.Fatalf("after pause while loading: state=%v streaming=%v paused=%v", a.eventsState.Get(), a.eventsStreaming.Get(), a.eventsPaused.Get())
	}
}

func TestEventsAsyncErrorRendered(t *testing.T) {
	sched := &threadedScheduler{}
	errCh := make(chan error, 1)
	const msg = "Docker returned an error: events exploded"
	engine := &fakeEngine{
		host: "unix:///x",
		events: func(_ context.Context, _ string) (docker.EventStream, error) {
			events := make(chan docker.Event) // open: the reader blocks until the error arrives
			return docker.EventStream{Events: events, Err: errCh}, nil
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	defer a.markClosed()
	p := newPumper(sched)
	a.navigate(pageEvents)
	p.until(t, "subscribed", func() bool { return a.eventsState.Get() == LoadLoaded })
	errCh <- &docker.Error{Op: "Events", Kind: docker.KindInternal, Host: "unix:///x", Message: msg}
	p.until(t, "error rendered", func() bool { return a.eventsState.Get() == LoadError })
	if a.eventsErr.Get() != msg || a.eventsStreaming.Get() {
		t.Fatalf("err=%q streaming=%v", a.eventsErr.Get(), a.eventsStreaming.Get())
	}
}

// TestEventsTerminalErrorWinsOverClosedEvents is the regression test for a
// subscription failure disappearing nondeterministically: when the producer
// buffers a terminal error then closes both channels, the reader may select the
// closed Events channel and record normal completion. The reader must drain the
// error first, every time.
func TestEventsTerminalErrorWinsOverClosedEvents(t *testing.T) {
	const msg = "Docker returned an error: events exploded"
	for i := 0; i < 200; i++ {
		events := make(chan docker.Event)
		close(events)
		errs := make(chan error, 1)
		errs <- &docker.Error{Op: "Events", Kind: docker.KindInternal, Host: "unix:///x", Message: msg}
		close(errs)

		sched := &threadedScheduler{}
		engine := &fakeEngine{
			host: "unix:///x",
			events: func(context.Context, string) (docker.EventStream, error) {
				return docker.EventStream{Events: events, Err: errs}, nil
			},
		}
		a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
		p := newPumper(sched)
		a.navigate(pageEvents)
		p.until(t, "events settled", func() bool { return !a.eventsStreaming.Get() })
		a.markClosed()
		if a.eventsState.Get() != LoadError || a.eventsErr.Get() != msg {
			t.Fatalf("iteration %d: terminal error was lost: state=%v err=%q", i, a.eventsState.Get(), a.eventsErr.Get())
		}
	}
}
