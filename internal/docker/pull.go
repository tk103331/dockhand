package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/moby/moby/api/types/jsonstream"
	"github.com/moby/moby/client"
)

// PullProgress is one message from an image pull progress stream.
type PullProgress struct {
	Status  string
	ID      string
	Current int64
	Total   int64
	Error   string
}

// PullResult reports the requested reference and, when the daemon reported
// one, the pulled image's digest.
type PullResult struct {
	Ref    string
	Digest string
}

// pullMessage mirrors Docker's JSON progress stream for image pull, accepting
// both the structured errorDetail and the legacy top-level error string.
type pullMessage struct {
	Status         string `json:"status"`
	ID             string `json:"id"`
	ProgressDetail struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progressDetail"`
	Error       string            `json:"error"`
	ErrorDetail *jsonstream.Error `json:"errorDetail"`
	Aux         json.RawMessage   `json:"aux"`
}

// ImagePull implements Engine. It pulls ref into the daemon, decoding the
// JSON progress stream and calling progress (when non-nil) for every message.
// A non-empty error message in the stream is reported as a typed *Error.
// There is no default timeout: the caller's context bounds the pull.
func (c *Client) ImagePull(ctx context.Context, ref string, progress func(PullProgress)) (PullResult, error) {
	ctx, cancel, e := c.prepare(ctx, "ImagePull", 0)
	if e != nil {
		return PullResult{}, e
	}
	defer cancel()
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return PullResult{}, &Error{
			Op:      "ImagePull",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "An image reference is required.",
		}
	}

	res, err := c.cli.ImagePull(ctx, ref, client.ImagePullOptions{})
	if err != nil {
		if strings.Contains(err.Error(), "invalid reference format") {
			return PullResult{}, &Error{
				Op:      "ImagePull",
				Kind:    KindInvalid,
				Host:    c.host,
				Message: fmt.Sprintf("The image reference %q is not valid.", ref),
				Err:     err,
			}
		}
		return PullResult{}, c.wrap("ImagePull", err)
	}
	if res == nil {
		return PullResult{}, &Error{
			Op:      "ImagePull",
			Kind:    KindUnknown,
			Host:    c.host,
			Message: "The Docker daemon returned an empty pull stream.",
		}
	}
	defer res.Close()

	out := PullResult{Ref: ref}
	dec := json.NewDecoder(res)
	saw := false
	// terminal is set once the daemon confirms the pull finished; Docker's
	// classic JSON stream ends with a "Status: …" line.
	terminal := false
	// outstanding tracks layers whose progress reported an incomplete transfer
	// (0 < current < total). A layer is removed once it reaches total, so an
	// EOF with any layer still outstanding is an interrupted pull, not success.
	outstanding := map[string]struct{}{}
	for {
		var msg pullMessage
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				// A canceled pull must report cancellation, not success, when
				// the daemon also closed the stream.
				if ctxErr := ctx.Err(); ctxErr != nil {
					return PullResult{}, c.wrap("ImagePull", ctxErr)
				}
				if !saw {
					return PullResult{}, &Error{
						Op:      "ImagePull",
						Kind:    KindUnknown,
						Host:    c.host,
						Message: "Docker returned an empty pull stream with no progress.",
					}
				}
				if !terminal {
					if len(outstanding) > 0 {
						return PullResult{}, &Error{
							Op:      "ImagePull",
							Kind:    KindUnknown,
							Host:    c.host,
							Message: "Docker closed the pull stream before the download finished.",
						}
					}
					return PullResult{}, &Error{
						Op:      "ImagePull",
						Kind:    KindUnknown,
						Host:    c.host,
						Message: "Docker closed the pull stream without reporting a completed pull.",
					}
				}
				return out, nil
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return PullResult{}, c.wrap("ImagePull", ctxErr)
			}
			return PullResult{}, c.wrap("ImagePull", err)
		}
		saw = true

		if isTerminalPullStatus(msg.Status) {
			terminal = true
		}
		if msg.ProgressDetail.Total > 0 {
			key := msg.ID
			if key == "" {
				key = msg.Status
			}
			if key == "" {
				key = "*"
			}
			if msg.ProgressDetail.Current >= msg.ProgressDetail.Total {
				delete(outstanding, key)
			} else {
				outstanding[key] = struct{}{}
			}
		}

		p := PullProgress{
			Status:  msg.Status,
			ID:      msg.ID,
			Current: msg.ProgressDetail.Current,
			Total:   msg.ProgressDetail.Total,
		}
		var streamErr error
		errorMessage := ""
		if msg.ErrorDetail != nil && msg.ErrorDetail.Message != "" {
			errorMessage = msg.ErrorDetail.Message
			streamErr = msg.ErrorDetail
		} else if msg.Error != "" {
			errorMessage = msg.Error
			streamErr = errors.New(msg.Error)
		}
		p.Error = errorMessage

		if d := digestFromStatus(msg.Status); d != "" {
			out.Digest = d
		} else if out.Digest == "" {
			if d := digestFromAux(msg.Aux); d != "" {
				out.Digest = d
			}
		}

		if progress != nil {
			progress(p)
		}
		if errorMessage != "" {
			return PullResult{}, &Error{
				Op:      "ImagePull",
				Kind:    KindUnknown,
				Host:    c.host,
				Message: "Docker could not pull the image: " + errorMessage,
				Err:     streamErr,
			}
		}
	}
}

func digestFromStatus(status string) string {
	status = strings.TrimSpace(status)
	const prefix = "Digest: "
	if strings.HasPrefix(status, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(status, prefix))
	}
	return ""
}

// isTerminalPullStatus reports whether status is one of the daemon's final
// pull messages. Docker's classic JSON stream ends the pull with a
// "Status: …" line (either "Downloaded newer image for …" or "Image is up to
// date for …"); intermediate messages ("Pulling from …", "Downloading",
// "Extracting", "Pull complete") never carry that prefix.
func isTerminalPullStatus(status string) bool {
	return strings.HasPrefix(strings.TrimSpace(status), "Status: ")
}

func digestFromAux(aux json.RawMessage) string {
	if len(aux) == 0 {
		return ""
	}
	var v struct {
		ID string `json:"ID"`
	}
	if err := json.Unmarshal(aux, &v); err != nil {
		return ""
	}
	if strings.HasPrefix(v.ID, "sha256:") {
		return v.ID
	}
	return ""
}
