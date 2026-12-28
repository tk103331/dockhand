package app

import (
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// threadedScheduler queues background jobs and UI-thread posts so streaming
// tests can run jobs on goroutines and apply posts on the test goroutine.
type threadedScheduler struct {
	mu    sync.Mutex
	jobs  []func()
	posts []func()
}

func (s *threadedScheduler) async(fn func()) {
	s.mu.Lock()
	s.jobs = append(s.jobs, fn)
	s.mu.Unlock()
}

func (s *threadedScheduler) post(fn func()) {
	s.mu.Lock()
	s.posts = append(s.posts, fn)
	s.mu.Unlock()
}

func (s *threadedScheduler) jobCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.jobs)
}

// runJob starts job i on its own goroutine.
func (s *threadedScheduler) runJob(i int) {
	s.mu.Lock()
	fn := s.jobs[i]
	s.mu.Unlock()
	go fn()
}

// runPosts applies the queued posts on the calling goroutine, as
// Window.Update would on the UI thread, and reports how many it ran.
func (s *threadedScheduler) runPosts() int {
	s.mu.Lock()
	posts := s.posts
	s.posts = nil
	s.mu.Unlock()
	for _, p := range posts {
		p()
	}
	return len(posts)
}

// waitFor drains posts until cond holds or the timeout expires.
func (s *threadedScheduler) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		n := s.runPosts()
		if cond() {
			return
		}
		if n == 0 {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// click clicks the control showing label and renders the next frame.
func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("Click(%q): %v (texts: %v)", label, err, tt.Texts())
	}
	tt.Frame()
}

// pumper drains queued posts on the test goroutine and runs each queued
// background job once on its own goroutine, so tests of timers and streams
// can advance real time while keeping UI state on the test goroutine.
type pumper struct {
	s       *threadedScheduler
	started int
}

func newPumper(s *threadedScheduler) *pumper { return &pumper{s: s} }

// step applies pending posts and starts background jobs queued so far.
func (p *pumper) step() {
	p.s.runPosts()
	for p.started < p.s.jobCount() {
		p.s.runJob(p.started)
		p.started++
	}
}

// until steps until cond holds or three seconds pass.
func (p *pumper) until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		p.step()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// forDuration steps for d, so tickers can fire with nothing to wait for.
func (p *pumper) forDuration(d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		p.step()
		time.Sleep(2 * time.Millisecond)
	}
}
