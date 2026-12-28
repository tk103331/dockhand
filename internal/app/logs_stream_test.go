package app

import (
	"context"
	"encoding/binary"
	"io"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"

	"dockhand/internal/docker"
)

// multiplexLogFrame builds a Docker multiplexed log frame for the given
// stream type and payload, so a non-TTY log stream can be exercised end to end.
func multiplexLogFrame(typ stdcopy.StdType, payload string) []byte {
	hdr := make([]byte, 8)
	hdr[0] = byte(typ)
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(payload)))
	return append(hdr, payload...)
}

// waitGoroutines waits until the number of goroutines returns to baseline,
// failing after a timeout if some are leaked.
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

// TestDetailLogsNonTTYStreamCanceledExitsReader is the regression test for the
// non-TTY (multiplexed) log stream leak: navigating away mid-stream must cancel
// the scan, close the demultiplexed reader, and let the demux goroutine exit.
func TestDetailLogsNonTTYStreamCanceledExitsReader(t *testing.T) {
	rawR, rawW := io.Pipe()
	engine := detailEngine(func(_ context.Context, _ string, _ docker.LogOptions) (io.ReadCloser, error) {
		return rawR, nil
	})
	engine.inspect = func(context.Context, string) (container.InspectResponse, error) {
		ins := sampleInspect(true)
		ins.Config.Tty = false // non-TTY: the pipe path is exercised
		return ins, nil
	}
	engine.listImages = func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil }

	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()

	a.RefreshContainers()
	sched.runJob(0)
	sched.waitFor(t, "containers", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()
	if err := tt.Click("web"); err != nil {
		t.Fatalf("click web: %v", err)
	}
	tt.Frame()
	sched.runJob(1)
	sched.waitFor(t, "inspect", func() bool { return a.detail.InspectState == LoadLoaded })

	// Baseline before the log stream's goroutines (log job, scanner, demux)
	// start, so a leak is observable as a permanent increase.
	baseline := runtime.NumGoroutine()

	sched.runJob(2)
	tt.Frame()

	// Stream one multiplexed line and confirm it is demultiplexed and shown.
	go func() { _, _ = rawW.Write(multiplexLogFrame(stdcopy.Stdout, "demuxed line\n")) }()
	sched.waitFor(t, "demuxed line", func() bool {
		return len(a.detail.Logs) == 1 && a.detail.Logs[0] == "demuxed line"
	})

	// Navigate away mid-stream: cancels the log context and closes the reader.
	click(t, tt, "Images")
	sched.runJob(3)
	sched.waitFor(t, "images loaded", func() bool { return a.ImageState() == LoadLoaded })

	waitGoroutines(t, baseline)

	_ = rawW.Close()
	_ = rawR.Close()
}
