package docker

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

func nextEvent(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("event channel closed before the expected event")
		}
		return ev
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for an event")
		return Event{}
	}
}

func waitEventChannelClosed(t *testing.T, ch <-chan Event, within time.Duration) {
	t.Helper()
	deadline := time.After(within)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("event channel did not close")
		}
	}
}

func TestEventsStreamsDecodedEventsAndClosesOnCancel(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	// Warm the HTTP transport before the baseline so the only goroutines
	// counted below are the event stream's own.
	if _, err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	baseline := runtime.NumGoroutine()

	ctx, cancel := context.WithCancel(context.Background())
	stream, err := c.Events(ctx, "0")
	if err != nil {
		t.Fatalf("Events: %v", err)
	}

	ev1 := nextEvent(t, stream.Events)
	if ev1.Type != "container" || ev1.Action != "start" || ev1.ActorID != "cid1" ||
		ev1.ActorName != "web" || ev1.Time != 1700000000 ||
		ev1.Attributes["name"] != "web" || ev1.Attributes["image"] != "nginx:latest" {
		t.Fatalf("event 1 = %+v", ev1)
	}
	ev2 := nextEvent(t, stream.Events)
	if ev2.Type != "image" || ev2.Action != "pull" || ev2.ActorID != "sha256:abc" ||
		ev2.ActorName != "" || ev2.Time != 1700000001 || len(ev2.Attributes) != 0 {
		t.Fatalf("event 2 = %+v", ev2)
	}
	if !d.hasRequest("GET /v1.56/events", "since=0") {
		t.Errorf("events request missing since=0; requests: %v", d.full)
	}

	cancel()
	waitEventChannelClosed(t, stream.Events, 3*time.Second)
	select {
	case <-d.eventsClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("events response body was not closed after cancel")
	}
	waitGoroutines(t, baseline)
}

func TestEventsReportsHTTPError(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	stream, err := c.Events(context.Background(), "500")
	if err != nil {
		t.Fatalf("Events sync error: %v", err)
	}
	select {
	case err := <-stream.Err:
		de, ok := AsError(err)
		if !ok {
			t.Fatalf("Events(500) error = %T, want *Error", err)
		}
		if de.Op != "Events" || de.Kind != KindInternal || !strings.Contains(de.Message, "events exploded") {
			t.Fatalf("Events(500) = %#v", de)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no error delivered for an HTTP 500 event subscription")
	}
}

func TestEventsCanceledContextClosesStream(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stream, err := c.Events(ctx, "")
	if err != nil {
		// A canceled context may surface synchronously; either way the stream
		// must not hang.
		_ = err
		return
	}
	waitEventChannelClosed(t, stream.Events, 3*time.Second)
}
