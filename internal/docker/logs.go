package docker

import (
	"io"

	"github.com/moby/moby/api/pkg/stdcopy"
)

// LogReader returns a reader of plain log text from the stream Engine.Logs
// returns. Streams of containers without a TTY are multiplexed and are
// demultiplexed here, with stderr merged into stdout; TTY streams pass
// through unchanged. Closing the original stream unblocks the reader.
func LogReader(r io.Reader, tty bool) io.Reader {
	if tty || r == nil {
		return r
	}
	pr, pw := io.Pipe()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, r)
		_ = pw.CloseWithError(err)
	}()
	return pr
}
