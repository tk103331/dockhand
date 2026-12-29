package docker

import (
	"context"
	"errors"
	"io"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

// Event is one Docker daemon event. Attributes holds the actor's attributes,
// such as a container's name, image and labels.
type Event struct {
	Type       string
	Action     string
	ActorID    string
	ActorName  string
	Time       int64
	Attributes map[string]string
}

// EventStream is a live subscription to daemon events. Events carries decoded
// events until the stream ends or ctx is done; Err carries the subscription's
// terminal error, if any, and is closed once the subscription is over. An
// error may be an immediate connection or query failure (reported once the
// stream opens) or a later mid-stream decode failure; either way it is exposed
// to the caller instead of being discarded.
type EventStream struct {
	Events <-chan Event
	Err    <-chan error
}

// Events implements Engine. It subscribes to the daemon's event stream since
// the given timestamp or duration ("" for live events only) and returns a
// stream of decoded events plus a channel of asynchronous errors. The Events
// channel closes when ctx is done or the stream ends; the Err channel closes
// once the subscription is over, possibly after carrying one error. Canceling
// ctx also ends the client's reader goroutine and closes the response body.
func (c *Client) Events(ctx context.Context, since string) (EventStream, error) {
	ctx, cancel, e := c.prepare(ctx, "Events", 0)
	if e != nil {
		return EventStream{}, e
	}
	_ = cancel

	res := c.cli.Events(ctx, client.EventsListOptions{Since: since})
	out := make(chan Event)
	errs := make(chan error, 1)

	go func() {
		defer close(out)
		defer close(errs)
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-res.Messages:
				if !ok {
					return
				}
				ev := eventFromMessage(msg)
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			case err, ok := <-res.Err:
				if !ok {
					// The subscription ended without an error.
					return
				}
				if err == nil {
					continue
				}
				// Normal stream end (io.EOF) and cancellation are not failures
				// the caller must render.
				if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
					return
				}
				errs <- c.wrap("Events", err)
				return
			}
		}
	}()
	return EventStream{Events: out, Err: errs}, nil
}

func eventFromMessage(msg events.Message) Event {
	attrs := make(map[string]string, len(msg.Actor.Attributes))
	for k, v := range msg.Actor.Attributes {
		attrs[k] = v
	}
	return Event{
		Type:       string(msg.Type),
		Action:     string(msg.Action),
		ActorID:    msg.Actor.ID,
		ActorName:  msg.Actor.Attributes["name"],
		Time:       msg.Time,
		Attributes: attrs,
	}
}
