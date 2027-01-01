package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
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

	logLevelAll   = "All"
	logLevelError = "Error"
	logLevelWarn  = "Warn"
	logLevelInfo  = "Info"

	logStreamAll    = "All"
	logStreamStdout = "stdout"
	logStreamStderr = "stderr"
)

var (
	logLevelOptions  = []string{logLevelAll, logLevelError, logLevelWarn, logLevelInfo}
	logStreamOptions = []string{logStreamAll, logStreamStdout, logStreamStderr}
)

// detectLogLevel classifies a raw container log line heuristically for
// level-based filtering, matching Kiri's log filter levels.
func detectLogLevel(line string) string {
	low := strings.ToLower(line)
	switch {
	case strings.Contains(low, "error") || strings.Contains(low, "fatal") || strings.Contains(low, "panic") || strings.Contains(low, "err=") || strings.Contains(low, "[err]"):
		return logLevelError
	case strings.Contains(low, "warn") || strings.Contains(low, "wrn"):
		return logLevelWarn
	default:
		return logLevelInfo
	}
}

// clearLogs empties the log buffer while keeping any live stream active.
func (a *App) clearLogs() {
	d := &a.detail
	d.LogsBase.Set(d.LogsBase.Get() + len(d.Logs.Get()))
	d.Logs.Set(nil)
	a.invalidate()
}

// stopLogs cancels the active log stream, if any. The lines already shown
// stay. Call it on the UI thread.
func (a *App) stopLogs() {
	if a.detail.logsCancel != nil {
		a.detail.logsCancel()
		a.detail.logsCancel = nil
	}
	a.detail.LogsStreaming.Set(false)
}

// stopFollowing is the Stop following control: it ends the live stream and
// keeps the lines received so far.
func (a *App) stopFollowing() {
	d := &a.detail
	d.LogsFollow.Set(false)
	d.LogsSeq++ // discard any post still in flight from the stopped stream
	a.stopLogs()
	if d.LogsState.Get() == LoadLoading {
		d.LogsState.Set(LoadLoaded)
	}
	a.invalidate()
}

// startFollowing is the Follow control: it loads the last N lines again and
// keeps streaming new ones.
func (a *App) startFollowing() {
	a.detail.LogsFollow.Set(true)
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
	id := d.ID.Get()
	if id == "" || d.Tab.Get() != tabLogs || d.InspectState.Get() != LoadLoaded {
		return
	}
	a.stopLogs()
	d.LogsSeq++
	seq := d.LogsSeq
	gen := a.detailGen
	d.Logs.Set(nil)
	d.LogsBase.Set(0)
	d.LogsErr.Set("")
	if a.engine == nil {
		d.LogsState.Set(LoadError)
		d.LogsErr.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	d.LogsState.Set(LoadLoading)
	d.LogsStreaming.Set(true)
	a.invalidate()

	ctx, cancel := context.WithCancel(context.Background())
	d.logsCancel = cancel
	engine := a.engine
	follow := d.LogsFollow.Get()
	tail := d.LogsTail.Get()
	if tail == "" {
		tail = defaultLogTail
	}
	tty := d.Tty.Get()
	timestamps := d.LogsTimestamps.Get()
	stream := d.LogsStream.Get()
	var wantStdout, wantStderr bool
	switch stream {
	case logStreamStdout:
		wantStdout = true
	case logStreamStderr:
		wantStderr = true
	}

	a.runAsync(func() {
		rc, err := engine.Logs(ctx, id, docker.LogOptions{
			Stdout:     wantStdout,
			Stderr:     wantStderr,
			Follow:     follow,
			Tail:       tail,
			Timestamps: timestamps,
		})
		if err != nil {
			cancel()
			a.post(func() {
				if a.closed || gen != a.detailGen || seq != a.detail.LogsSeq {
					return
				}
				a.detail.LogsState.Set(LoadError)
				a.detail.LogsErr.Set(docker.UserMessage(err))
				a.detail.LogsStreaming.Set(false)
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
				a.detail.LogsState.Set(LoadLoaded)
				a.detail.LogsErr.Set("")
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
				a.detail.LogsStreaming.Set(false)
				if a.detail.LogsState.Get() == LoadLoading {
					a.detail.LogsState.Set(LoadLoaded)
				}
				if err != nil && !errors.Is(err, io.EOF) && !wasCanceled {
					a.detail.LogsState.Set(LoadError)
					a.detail.LogsErr.Set(a.trf("The log stream failed: %s", err.Error()))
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
	logs := append(append([]string(nil), d.Logs.Get()...), lines...)
	base := d.LogsBase.Get()
	if over := len(logs) - maxLogLines; over > 0 {
		logs = logs[over:]
		base += over
	}
	d.Logs.Set(logs)
	d.LogsBase.Set(base)
}
