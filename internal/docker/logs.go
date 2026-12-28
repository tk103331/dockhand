package docker

import (
	"bytes"
	"io"

	"github.com/moby/moby/api/pkg/stdcopy"
)

// LogReader returns a reader of plain log text from the stream Engine.Logs
// returns. Streams of containers without a TTY are multiplexed and are
// demultiplexed here, with stderr merged into stdout; TTY streams pass
// through unchanged. The returned reader is always non-nil and safe to close:
// closing it unblocks the demultiplexing goroutine even mid-stream, so callers
// that stop early must close it.
func LogReader(r io.Reader, tty bool) io.ReadCloser {
	if r == nil {
		return io.NopCloser(bytes.NewReader(nil))
	}
	if tty {
		return io.NopCloser(r)
	}
	pr, pw := io.Pipe()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, r)
		_ = pw.CloseWithError(err)
	}()
	return pr
}
