package docker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
)

func multiplexFrame(typ stdcopy.StdType, payload string) []byte {
	hdr := make([]byte, 8)
	hdr[0] = byte(typ)
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(payload)))
	return append(hdr, payload...)
}

func TestLogReaderDemuxesMultiplexedStream(t *testing.T) {
	var buf bytes.Buffer
	buf.Write(multiplexFrame(stdcopy.Stdout, "hello from stdout\n"))
	buf.Write(multiplexFrame(stdcopy.Stderr, "oops from stderr\n"))
	got, err := io.ReadAll(LogReader(bytes.NewReader(buf.Bytes()), false))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	text := string(got)
	if !strings.Contains(text, "hello from stdout\n") || !strings.Contains(text, "oops from stderr\n") {
		t.Fatalf("demuxed = %q", text)
	}
}

func TestLogReaderPassesTTYStreamThrough(t *testing.T) {
	got, err := io.ReadAll(LogReader(strings.NewReader("raw tty line\n"), true))
	if err != nil || string(got) != "raw tty line\n" {
		t.Fatalf("tty = %q, %v", got, err)
	}
}

func TestLogReaderNilReturnsEmptyReadCloser(t *testing.T) {
	r := LogReader(nil, false)
	if r == nil {
		t.Fatal("LogReader(nil, false) returned nil")
	}
	got, err := io.ReadAll(r)
	if err != nil || len(got) != 0 {
		t.Fatalf("nil reader = %q, %v", got, err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// TestLogReaderCloseUnblocksStdCopy is the regression test for the goroutine
// leak in the non-TTY stream: canceling mid-stream (here, closing the read
// end) must unblock the demultiplexing goroutine that is stuck writing to the
// io.Pipe, so it exits instead of leaking with a full scanner buffer.
func TestLogReaderCloseUnblocksStdCopy(t *testing.T) {
	baseline := runtime.NumGoroutine()

	rawR, rawW := io.Pipe()
	r := LogReader(rawR, false)

	// Prove the demux goroutine is live by reading one multiplexed line back.
	go func() { _, _ = rawW.Write(multiplexFrame(stdcopy.Stdout, "hello\n")) }()
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil || line != "hello\n" {
		t.Fatalf("first line = %q, %v", line, err)
	}

	// Feed a frame larger than any pipe buffering while nobody reads the
	// demuxed side. StdCopy consumes the whole frame from rawR, then blocks
	// writing its payload to the pipe.
	payload := strings.Repeat("x", 1<<20)
	written := make(chan struct{})
	go func() {
		_, _ = rawW.Write(multiplexFrame(stdcopy.Stdout, payload))
		close(written)
	}()
	select {
	case <-written:
	case <-time.After(3 * time.Second):
		t.Fatal("StdCopy did not consume the frame")
	}

	// Closing the read end must unblock the pending pipe write, letting the
	// demux goroutine return.
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitGoroutines(t, baseline)

	_ = rawW.Close()
	_ = rawR.Close()
}

func waitGoroutines(t *testing.T, baseline int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if n := runtime.NumGoroutine(); n <= baseline {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutine leak: %d goroutines remain, baseline %d", runtime.NumGoroutine(), baseline)
		}
		time.Sleep(time.Millisecond)
	}
}
