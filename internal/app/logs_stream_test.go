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
	sched.waitFor(t, "inspect", func() bool { return a.detail.InspectState.Get() == LoadLoaded })
	tt.Frame()
	click(t, tt, "Logs")

	// Baseline before the log stream's goroutines (log job, scanner, demux)
	// start, so a leak is observable as a permanent increase.
	baseline := runtime.NumGoroutine()

	sched.runJob(2)
	tt.Frame()

	// Stream one multiplexed line and confirm it is demultiplexed and shown.
	go func() { _, _ = rawW.Write(multiplexLogFrame(stdcopy.Stdout, "demuxed line\n")) }()
	sched.waitFor(t, "demuxed line", func() bool {
		return len(a.detail.Logs.Get()) == 1 && a.detail.Logs.Get()[0] == "demuxed line"
	})

	// Navigate away mid-stream: cancels the log context and closes the reader.
	click(t, tt, "Images")
	sched.runJob(3)
	sched.waitFor(t, "images loaded", func() bool { return a.ImageState() == LoadLoaded })

	waitGoroutines(t, baseline)

	_ = rawW.Close()
	_ = rawR.Close()
}

// TestScanLogLinesSignalsDoneOnCancel is the regression test for the readDone
// deadlock: canceling mid-stream takes the scan loop's ctx.Done branch, which
// previously skipped reporting completion. readDone must always receive a value
// (and lines must close) so the caller never blocks on <-readDone.
func TestScanLogLinesSignalsDoneOnCancel(t *testing.T) {
	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	lines := make(chan string)
	readDone := make(chan error, 1)

	go scanLogLines(ctx, pr, lines, readDone)

	// Feed a line without reading it: the loop scans it and blocks sending on
	// the unbuffered lines channel, i.e. it is inside its select when we cancel.
	if _, err := pw.Write([]byte("blocked line\n")); err != nil {
		t.Fatalf("write: %v", err)
	}

	cancel()

	// The loop must report completion even though it exits via ctx.Done.
	select {
	case err := <-readDone:
		if err != nil {
			t.Fatalf("scan error = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("scan loop did not report completion after cancel")
	}

	// And it must close lines on the way out.
	select {
	case line, ok := <-lines:
		if ok {
			t.Fatalf("unexpected line after cancel: %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("lines channel did not close after cancel")
	}

	_ = pw.Close()
	_ = pr.Close()
}

// TestLoadLogsCancelMidStreamReturns is the integration guard for the same
// defect at the loadLogs level: canceling the log stream mid-flight must let
// the background log job finish (close the reader) rather than hang.
func TestLoadLogsCancelMidStreamReturns(t *testing.T) {
	pr, pw := io.Pipe()
	engine := detailEngine(func(_ context.Context, _ string, _ docker.LogOptions) (io.ReadCloser, error) {
		return pr, nil
	})
	engine.listImages = func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil }

	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()

	a.RefreshContainers()
	sched.runJob(0)
	sched.waitFor(t, "containers loaded", func() bool { return a.ContainersState() == LoadLoaded })
	tt.Frame()

	if err := tt.Click("web"); err != nil {
		t.Fatalf("click web: %v", err)
	}
	tt.Frame()
	sched.runJob(1)
	sched.waitFor(t, "inspect loaded", func() bool { return a.detail.InspectState.Get() == LoadLoaded })
	tt.Frame()
	click(t, tt, "Logs")

	baseline := runtime.NumGoroutine()
	sched.runJob(2) // the log stream job
	tt.Frame()

	// Stream one line to prove the stream is live.
	if _, err := pw.Write([]byte("mid-stream line\n")); err != nil {
		t.Fatalf("write line: %v", err)
	}
	sched.waitFor(t, "mid-stream line", func() bool { return len(a.detail.Logs.Get()) == 1 })

	// Cancel mid-stream by navigating away.
	click(t, tt, "Images")
	sched.runJob(3)
	sched.waitFor(t, "images loaded", func() bool { return a.ImageState() == LoadLoaded })

	// The log job's finish path closes the reader; a write to the pipe then
	// reports the closed pipe instead of blocking forever. If loadLogs hangs on
	// <-readDone, this write never returns and the test fails here.
	writeErr := make(chan error, 1)
	go func() { _, err := pw.Write([]byte("after-cancel\n")); writeErr <- err }()
	select {
	case <-writeErr:
		// reader closed: the log job returned
	case <-time.After(10 * time.Second):
		t.Fatal("loadLogs did not return after cancel: log reader was never closed")
	}

	waitGoroutines(t, baseline)

	_ = pw.Close()
	_ = pr.Close()
}
