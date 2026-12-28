// Package docker wraps the Docker Engine API for Dockhand.
//
// Every operation goes through the Engine interface, whose methods are safe
// to call when the daemon is unreachable: they never panic and always return
// a typed *Error with a message that can be shown to the user as is.
package docker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// Kind classifies an Engine error so the UI can decide how to present it.
type Kind string

const (
	// KindUnavailable means the daemon could not be reached: it is not
	// running, the socket is missing, or access was denied.
	KindUnavailable Kind = "unavailable"
	// KindTimeout means the daemon did not answer in time.
	KindTimeout Kind = "timeout"
	// KindCanceled means the caller's context was canceled.
	KindCanceled Kind = "canceled"
	// KindNotFound means the container, image, volume or network does not exist.
	KindNotFound Kind = "not_found"
	// KindConflict means the daemon refused the request in its current state,
	// such as removing a running container.
	KindConflict Kind = "conflict"
	// KindInvalid means the request or its arguments were rejected by the client
	// or the daemon.
	KindInvalid Kind = "invalid"
	// KindInternal means the daemon reported an internal error.
	KindInternal Kind = "internal"
	// KindUnknown is any other failure.
	KindUnknown Kind = "unknown"
)

// Error is the typed error returned by every Engine method. Message is a
// complete sentence suitable for showing to the user; Err keeps the
// underlying cause for logs and errors.Is/As checks.
type Error struct {
	// Op is the Engine method that failed, e.g. "ListContainers".
	Op string
	// Kind classifies the failure.
	Kind Kind
	// Host is the daemon endpoint the client was talking to.
	Host string
	// Message is the user-presentable description.
	Message string
	// Err is the underlying error, if any.
	Err error
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	op := e.Op
	if op == "" {
		op = "request"
	}
	if e.Err != nil {
		return fmt.Sprintf("docker %s: %s: %v", op, e.Message, e.Err)
	}
	return fmt.Sprintf("docker %s: %s", op, e.Message)
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// UserMessage returns the message to show the user, or "" for a nil error.
func (e *Error) UserMessage() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// AsError extracts a *Error from err, if err is or wraps one.
func AsError(err error) (*Error, bool) {
	var de *Error
	if errors.As(err, &de) && de != nil {
		return de, true
	}
	return nil, false
}

// KindOf returns the Kind of err, or "" when err is nil.
func KindOf(err error) Kind {
	if err == nil {
		return ""
	}
	if de, ok := AsError(err); ok {
		return de.Kind
	}
	return KindUnknown
}

// IsNotFound reports whether err is a not-found error, whether it came from
// the daemon or was built by hand.
func IsNotFound(err error) bool {
	return KindOf(err) == KindNotFound || cerrdefs.IsNotFound(err)
}

// UserMessage returns a message that can be shown to the user for any error
// and is "" for a nil error.
func UserMessage(err error) string {
	if err == nil {
		return ""
	}
	if de, ok := AsError(err); ok {
		return de.Message
	}
	return err.Error()
}

// classify turns any error returned by the moby client into a typed *Error.
func classify(op, host string, err error) *Error {
	if err == nil {
		return nil
	}
	if de, ok := AsError(err); ok {
		if de.Op == "" {
			de.Op = op
		}
		if de.Host == "" {
			de.Host = host
		}
		return de
	}
	e := &Error{Op: op, Host: host, Err: err}
	where := host
	if where == "" {
		where = "the configured endpoint"
	}
	detail := daemonDetail(err)

	switch {
	case errors.Is(err, context.Canceled), cerrdefs.IsCanceled(err):
		e.Kind = KindCanceled
		e.Message = "The request was canceled."
	case errors.Is(err, context.DeadlineExceeded), cerrdefs.IsDeadlineExceeded(err):
		e.Kind = KindTimeout
		e.Message = fmt.Sprintf("The Docker daemon at %s did not respond in time.", where)
	case client.IsErrConnectionFailed(err), errors.Is(err, os.ErrNotExist),
		errors.Is(err, os.ErrPermission), cerrdefs.IsUnavailable(err):
		e.Kind = KindUnavailable
		e.Message = fmt.Sprintf("Cannot reach the Docker daemon at %s. Make sure Docker or OrbStack is running, then try again.", where)
	case cerrdefs.IsNotFound(err):
		e.Kind = KindNotFound
		if detail != "" {
			e.Message = "Docker could not find the requested object: " + detail
		} else {
			e.Message = "Docker could not find the requested object."
		}
	case cerrdefs.IsConflict(err), cerrdefs.IsAlreadyExists(err), cerrdefs.IsFailedPrecondition(err):
		e.Kind = KindConflict
		if detail != "" {
			e.Message = "Docker refused the request: " + detail
		} else {
			e.Message = "Docker refused the request because of the object's current state."
		}
	case cerrdefs.IsInvalidArgument(err), cerrdefs.IsOutOfRange(err), cerrdefs.IsNotImplemented(err):
		e.Kind = KindInvalid
		if detail != "" {
			e.Message = "Docker rejected the request: " + detail
		} else {
			e.Message = "Docker rejected the request."
		}
	case cerrdefs.IsUnauthorized(err), cerrdefs.IsPermissionDenied(err):
		e.Kind = KindUnavailable
		e.Message = fmt.Sprintf("Access to the Docker daemon at %s was denied. Check the socket's permissions.", where)
	case cerrdefs.IsInternal(err):
		e.Kind = KindInternal
		if detail != "" {
			e.Message = "The Docker daemon reported an error: " + detail
		} else {
			e.Message = "The Docker daemon reported an internal error."
		}
	default:
		e.Kind = KindUnknown
		if detail != "" {
			e.Message = "The Docker daemon returned an error: " + detail
		} else {
			e.Message = "The Docker daemon returned an error."
		}
	}
	return e
}

// daemonDetail strips the client's decoration from an error message so the
// user sees the daemon's own words.
func daemonDetail(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	const prefix = "Error response from daemon: "
	msg = strings.TrimPrefix(msg, prefix)
	return msg
}
