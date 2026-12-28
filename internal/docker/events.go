package docker

import (
	"context"
	"runtime"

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

// Events implements Engine. It subscribes to the daemon's event stream since
// the given timestamp or duration ("" for live events only) and returns a
// channel of decoded events. The channel closes when ctx is done or the
// stream ends. Canceling ctx also ends the client's reader goroutine and
// closes the response body.
func (c *Client) Events(ctx context.Context, since string) (<-chan Event, error) {
	ctx, cancel, e := c.prepare(ctx, "Events", 0)
	if e != nil {
		return nil, e
	}
	_ = cancel

	res := c.cli.Events(ctx, client.EventsListOptions{Since: since})
	// The moby Events helper reports an immediate connection or query failure
	// on res.Err right after its internal start signal. Yield briefly so an
	// already-failed subscription surfaces as this method's error instead of
	// looking like an idle stream that ends immediately.
	for i := 0; i < 32; i++ {
		select {
		case err, ok := <-res.Err:
			if err != nil {
				return nil, c.wrap("Events", err)
			}
			if !ok {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return nil, c.wrap("Events", ctxErr)
				}
				return nil, &Error{
					Op:      "Events",
					Kind:    KindUnknown,
					Host:    c.host,
					Message: "The Docker event stream ended unexpectedly.",
				}
			}
		default:
			runtime.Gosched()
		}
	}

	out := make(chan Event)
	go func() {
		defer close(out)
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
			case _, ok := <-res.Err:
				// A stream error or EOF ends the stream; closing out lets the
				// caller reopen it. Moby's own goroutine closes the body.
				_ = ok
				return
			}
		}
	}()
	return out, nil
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
