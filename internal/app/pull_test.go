package app

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/image"

	"dockhand/internal/docker"
)

func TestImagesPullStreamsProgressAndRefreshes(t *testing.T) {
	var listCalls atomic.Int64
	var gotRef string
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			listCalls.Add(1)
			return sampleImages(), nil
		},
		pull: func(_ context.Context, ref string, progress func(docker.PullProgress)) (docker.PullResult, error) {
			gotRef = ref
			progress(docker.PullProgress{Status: "Pulling from library/alpine", ID: "abc"})
			progress(docker.PullProgress{Status: "Downloading", ID: "abc", Current: 50, Total: 100})
			progress(docker.PullProgress{Status: "Download complete", ID: "abc", Current: 100, Total: 100})
			progress(docker.PullProgress{Status: "Digest: sha256:deadbeef"})
			return docker.PullResult{Ref: ref, Digest: "sha256:deadbeef"}, nil
		},
	}
	a, tt := newImagesApp(t, engine)
	if listCalls.Load() != 1 {
		t.Fatalf("initial listImages calls = %d, want 1", listCalls.Load())
	}
	click(t, tt, "Pull image")
	click(t, tt, "Image reference")
	tt.Type("alpine:latest")
	tt.Frame()
	click(t, tt, "Pull")
	if gotRef != "alpine:latest" {
		t.Fatalf("ImagePull ref = %q", gotRef)
	}
	if a.pullRunning.Get() || a.pullErr.Get() != "" || a.pullProgress.Get() != 1 {
		t.Fatalf("pull state: running=%v err=%q progress=%v", a.pullRunning.Get(), a.pullErr.Get(), a.pullProgress.Get())
	}
	wantNotice := "Pulled alpine:latest (sha256:deadbeef)."
	if a.notice.Get().text != wantNotice || a.notice.Get().err || !tt.HasText(wantNotice) {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
	for _, want := range []string{
		"Downloading abc 50% (50 B / 100 B)",
		"Download complete abc 100% (100 B / 100 B)",
		"Digest: sha256:deadbeef",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	if listCalls.Load() != 2 {
		t.Fatalf("listImages calls = %d, want 2 (initial + refresh after pull)", listCalls.Load())
	}
}

func TestImagesPullShowsProgressWhileRunning(t *testing.T) {
	var listCalls atomic.Int64
	sent := make(chan struct{})
	release := make(chan struct{})
	engine := &fakeEngine{
		host: "unix:///x",
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			listCalls.Add(1)
			return sampleImages(), nil
		},
		pull: func(_ context.Context, ref string, progress func(docker.PullProgress)) (docker.PullResult, error) {
			progress(docker.PullProgress{Status: "Downloading", ID: "layer1", Current: 30, Total: 100})
			close(sent)
			<-release
			return docker.PullResult{Ref: ref}, nil
		},
	}
	sched := &threadedScheduler{}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	p := newPumper(sched)
	a.navigate(pageImages)
	p.until(t, "images loaded", func() bool { return a.ImageState() == LoadLoaded })
	tt.Frame()

	a.pullRef.Set("alpine")
	a.pullImage()
	p.until(t, "pull progress applied", func() bool {
		return a.pullRunning.Get() && len(a.pullStatus.Get()) == 1 && math.Abs(a.pullProgress.Get()-0.3) < 1e-9
	})
	tt.Frame()
	for _, want := range []string{"Pulling alpine", "Pull progress", "Downloading layer1 30% (30 B / 100 B)"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	if !tt.HasText("(") { // sanity: status line shown
		t.Fatalf("texts: %v", tt.Texts())
	}

	close(release)
	p.until(t, "pull finished and images refreshed", func() bool {
		return !a.pullRunning.Get() && a.notice.Get().text == "Pulled alpine." && listCalls.Load() >= 2 && a.ImageState() == LoadLoaded
	})
	tt.Frame()
	if !tt.HasText("Pulled alpine.") {
		t.Fatalf("success notice not rendered; texts: %v", tt.Texts())
	}
}

func TestImagesPullErrorShowsInlineAndKeepsList(t *testing.T) {
	var listCalls atomic.Int64
	const msg = "Docker could not pull the image: pull access denied"
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			listCalls.Add(1)
			return sampleImages(), nil
		},
		pull: func(_ context.Context, _ string, progress func(docker.PullProgress)) (docker.PullResult, error) {
			progress(docker.PullProgress{Status: "Pulling from nosuch/image", ID: "abc"})
			return docker.PullResult{}, &docker.Error{Op: "ImagePull", Kind: docker.KindNotFound, Host: "unix:///var/run/docker.sock", Message: msg}
		},
	}
	a, tt := newImagesApp(t, engine)
	click(t, tt, "Pull image")
	click(t, tt, "Image reference")
	tt.Type("nosuch/image")
	tt.Frame()
	click(t, tt, "Pull")
	if a.pullRunning.Get() || a.pullErr.Get() != msg {
		t.Fatalf("pull state: running=%v err=%q", a.pullRunning.Get(), a.pullErr.Get())
	}
	if !tt.HasText(msg) || !tt.HasText("Pulling from nosuch/image abc") {
		t.Fatalf("pull error not shown inline; texts: %v", tt.Texts())
	}
	if a.notice.Get().text != "" {
		t.Fatalf("unexpected success notice: %+v", a.notice.Get())
	}
	if listCalls.Load() != 1 {
		t.Fatalf("images refreshed after a failed pull: calls = %d", listCalls.Load())
	}
}

func TestImagesPullEmptyRef(t *testing.T) {
	called := false
	engine := &fakeEngine{
		host:       "unix:///x",
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
		pull: func(context.Context, string, func(docker.PullProgress)) (docker.PullResult, error) {
			called = true
			return docker.PullResult{}, nil
		},
	}
	a, tt := newImagesApp(t, engine)
	click(t, tt, "Pull image")
	const hint = "Enter an image name to pull it, or search Docker Hub by keyword."
	if !tt.HasText(hint) {
		t.Fatal("missing empty pull dialog hint")
	}
	click(t, tt, "Pull")
	if tt.HasText(hint) {
		t.Fatal("empty state still visible alongside validation error")
	}
	if called {
		t.Fatal("ImagePull called with an empty reference")
	}
	if a.pullErr.Get() != "Enter an image reference to pull." || !tt.HasText("Enter an image reference to pull.") {
		t.Fatalf("pullErr=%q texts=%v", a.pullErr.Get(), tt.Texts())
	}
}

func TestFormatPullProgress(t *testing.T) {
	got := formatPullProgress(docker.PullProgress{Status: "Downloading", ID: "abc", Current: 512, Total: 1024})
	if got != "Downloading abc 50% (512 B / 1.0 kB)" {
		t.Fatalf("formatPullProgress = %q", got)
	}
	got = formatPullProgress(docker.PullProgress{Status: "Pulling from library/alpine"})
	if got != "Pulling from library/alpine" {
		t.Fatalf("formatPullProgress = %q", got)
	}
	got = formatPullProgress(docker.PullProgress{Error: "denied"})
	if !strings.Contains(got, "denied") {
		t.Fatalf("formatPullProgress error = %q", got)
	}
}

func TestPullCanceledOnNavigateAway(t *testing.T) {
	sched := &manualScheduler{}
	var pullCtx context.Context
	engine := &fakeEngine{
		host: "unix:///x",
		pull: func(ctx context.Context, _ string, _ func(docker.PullProgress)) (docker.PullResult, error) {
			pullCtx = ctx
			<-ctx.Done()
			return docker.PullResult{}, ctx.Err()
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	a.page.Set(pageImages)
	a.pullRef.Set("alpine")
	a.pullImage()
	if !a.pullRunning.Get() {
		t.Fatal("pull not marked running")
	}
	if len(sched.jobs) != 1 {
		t.Fatalf("jobs = %d, want 1", len(sched.jobs))
	}
	a.navigate(pageContainers) // leaving Images stops the pull
	if a.pullRunning.Get() {
		t.Fatal("pull still running after navigating away")
	}
	sched.runJob(0)
	sched.runPosts()
	if pullCtx == nil || pullCtx.Err() == nil {
		t.Fatal("pull context not canceled on navigate away")
	}
}

func TestPullCanceledOnNavigateAwayClearsStatusTail(t *testing.T) {
	sched := &threadedScheduler{}
	release := make(chan struct{})
	defer close(release)
	engine := &fakeEngine{
		host: "unix:///x",
		pull: func(_ context.Context, _ string, progress func(docker.PullProgress)) (docker.PullResult, error) {
			progress(docker.PullProgress{Status: "Downloading", ID: "layer1", Current: 30, Total: 100})
			<-release
			return docker.PullResult{}, context.Canceled
		},
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	defer a.markClosed()
	p := newPumper(sched)
	a.page.Set(pageImages)
	a.pullRef.Set("alpine")
	a.pullImage()
	p.until(t, "pull progress", func() bool { return len(a.pullStatus.Get()) > 0 })
	if !a.pullRunning.Get() || len(a.pullStatus.Get()) == 0 {
		t.Fatalf("pull state before leaving: running=%v status=%v", a.pullRunning.Get(), a.pullStatus.Get())
	}

	a.navigate(pageContainers)
	if a.pullRunning.Get() || len(a.pullStatus.Get()) != 0 || a.pullErr.Get() != "" {
		t.Fatalf("stale pull status after navigating away: running=%v status=%v err=%q", a.pullRunning.Get(), a.pullStatus.Get(), a.pullErr.Get())
	}
}
