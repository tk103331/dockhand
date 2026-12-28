package docker

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"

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
	if LogReader(nil, false) != nil {
		t.Fatal("nil reader should pass through as nil")
	}
}
