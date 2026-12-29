package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"dockhand/internal/docker"
)

const (
	// maxLogLines is how many log lines the viewer keeps in memory.
	maxLogLines = 5000
	// logBatchLines flushes the line batch once it reaches this size.
	logBatchLines = 200
	// logBatchDelay flushes a partial batch after this long.
	logBatchDelay = 80 * time.Millisecond
)

// stopLogs cancels the active log stream, if any. The lines already shown
// stay. Call it on the UI thread.
func (a *App) stopLogs() {
	if a.detail.logsCancel != nil {
		a.detail.logsCancel()
		a.detail.logsCancel = nil
	}
	a.detail.LogsStreaming = false
}

// stopFollowing is the Stop following control: it ends the live stream and
// keeps the lines received so far.
func (a *App) stopFollowing() {
	d := &a.detail
	d.LogsFollow = false
	d.LogsSeq++ // discard any post still in flight from the stopped stream
	a.stopLogs()
	if d.LogsState == LoadLoading {
		d.LogsState = LoadLoaded
	}
	a.invalidate()
}

// startFollowing is the Follow control: it loads the last N lines again and
// keeps streaming new ones.
func (a *App) startFollowing() {
	a.detail.LogsFollow = true
	a.loadLogs()
}

// scanLogLines reads log lines from reader, sending each to lines until the
// context is canceled or the reader is exhausted. It always reports the final
// scan error on readDone — including when the context is canceled mid-stream —
// and closes lines on return, so a caller that drains lines until it closes can
// then read readDone without ever blocking. readDone must be buffered.
func scanLogLines(ctx context.Context, reader io.ReadCloser, lines chan<- string, readDone chan<- error) {
	defer close(lines)
	// Closing the reader on every exit path unblocks the demux goroutine
	// (io.Pipe write) when the scan is canceled mid-stream.
	defer reader.Close()
	sc := bufio.NewScanner(reader)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	// Signal completion on every exit path: the ctx.Done branch below returns
	// without scanning to EOF, so without this defer readDone would stay empty
	// and a caller blocked on <-readDone would hang forever.
	defer func() { readDone <- sc.Err() }()
	for sc.Scan() {
		select {
		case lines <- sc.Text():
		case <-ctx.Done():
			return
		}
	}
}

// loadLogs opens a new log stream for the detail view's container: the last
// tail lines, following when LogsFollow is set. It clears the lines shown and
// discards results of any previous stream.
func (a *App) loadLogs() {
	d := &a.detail
	id := d.ID
	if id == "" {
		return
	}
	a.stopLogs()
	d.LogsSeq++
	seq := d.LogsSeq
	gen := a.detailGen
	d.Logs = nil
	d.LogsBase = 0
	d.LogsErr = ""
	if a.engine == nil {
		d.LogsState = LoadError
		d.LogsErr = "Docker is not configured: no engine is available."
		a.invalidate()
		return
	}
	d.LogsState = LoadLoading
	d.LogsStreaming = true
	a.invalidate()

	ctx, cancel := context.WithCancel(context.Background())
	d.logsCancel = cancel
	engine := a.engine
	follow := d.LogsFollow
	tail := d.LogsTail
	if tail == "" {
		tail = defaultLogTail
	}
	tty := d.Tty

	a.runAsync(func() {
		rc, err := engine.Logs(ctx, id, docker.LogOptions{Follow: follow, Tail: tail})
		if err != nil {
			cancel()
			a.post(func() {
				if a.closed || gen != a.detailGen || seq != a.detail.LogsSeq {
					return
				}
				a.detail.LogsState = LoadError
				a.detail.LogsErr = docker.UserMessage(err)
				a.detail.LogsStreaming = false
				a.detail.logsCancel = nil
				a.noteDaemonError(err)
			})
			return
		}

		// A contract-violating engine may return (nil, nil); treat that as an
		// empty stream so Close and the scanner below stay safe.
		if rc == nil {
			rc = io.NopCloser(bytes.NewReader(nil))
		}

		reader := docker.LogReader(rc, tty)
		lines := make(chan string)
		readDone := make(chan error, 1)
		go scanLogLines(ctx, reader, lines, readDone)

		flush := func(batch []string) {
			if len(batch) == 0 {
				return
			}
			chunk := batch
			a.post(func() {
				if a.closed || gen != a.detailGen || seq != a.detail.LogsSeq {
					return
				}
				a.appendLogs(chunk)
				a.detail.LogsState = LoadLoaded
				a.detail.LogsErr = ""
			})
		}

		ticker := time.NewTicker(logBatchDelay)
		defer ticker.Stop()
		finish := func(err error) {
			wasCanceled := ctx.Err() != nil
			cancel()
			_ = rc.Close()
			a.post(func() {
				if a.closed || gen != a.detailGen || seq != a.detail.LogsSeq {
					return
				}
				a.detail.logsCancel = nil
				a.detail.LogsStreaming = false
				if a.detail.LogsState == LoadLoading {
					a.detail.LogsState = LoadLoaded
				}
				if err != nil && !errors.Is(err, io.EOF) && !wasCanceled {
					a.detail.LogsState = LoadError
					a.detail.LogsErr = "The log stream failed: " + err.Error()
				}
			})
		}

		var batch []string
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					flush(batch)
					finish(<-readDone)
					return
				}
				batch = append(batch, line)
				if len(batch) >= logBatchLines {
					flush(batch)
					batch = nil
				}
			case <-ticker.C:
				flush(batch)
				batch = nil
			case <-ctx.Done():
				flush(batch)
				finish(nil)
				return
			}
		}
	})
}

// appendLogs adds lines to the log buffer, dropping the oldest lines beyond
// maxLogLines. It runs on the UI thread.
func (a *App) appendLogs(lines []string) {
	d := &a.detail
	if len(lines) == 0 {
		return
	}
	d.Logs = append(d.Logs, lines...)
	if over := len(d.Logs) - maxLogLines; over > 0 {
		keep := make([]string, len(d.Logs)-over)
		copy(keep, d.Logs[over:])
		d.Logs = keep
		d.LogsBase += over
	}
}
