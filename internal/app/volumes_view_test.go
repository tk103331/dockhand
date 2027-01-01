package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

func sampleVolumes() []volume.Volume {
	return []volume.Volume{
		{
			Name:       "pgdata",
			Driver:     "local",
			Mountpoint: "/var/lib/docker/volumes/pgdata/_data",
			CreatedAt:  "2026-01-02T03:04:05Z",
			UsageData:  &volume.UsageData{RefCount: 1, Size: 4096},
		},
		{
			Name:      "cache",
			Driver:    "local",
			CreatedAt: "2026-01-02T03:04:05Z",
		},
	}
}

func newVolumesApp(t *testing.T, engine *fakeEngine) (*App, *ui.Tester) {
	t.Helper()
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageVolumes)
	tt.Frame()
	return a, tt
}

func TestVolumesLoadingState(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host:        "unix:///var/run/docker.sock",
		listVolumes: func(context.Context) ([]volume.Volume, error) { return sampleVolumes(), nil },
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageVolumes)
	tt.Frame()
	if a.VolumeState() != LoadLoading || !tt.HasText("Loading volumes…") {
		t.Fatalf("state=%v texts=%v", a.VolumeState(), tt.Texts())
	}
	sched.runJob(0)
	sched.runPosts()
	tt.Frame()
	if a.VolumeState() != LoadLoaded || !tt.HasText("pgdata") || tt.HasText("Loading volumes…") {
		t.Fatalf("after load: state=%v texts=%v", a.VolumeState(), tt.Texts())
	}
}

func TestVolumesPopulatedTable(t *testing.T) {
	engine := &fakeEngine{
		host:        "unix:///var/run/docker.sock",
		listVolumes: func(context.Context) ([]volume.Volume, error) { return sampleVolumes(), nil },
	}
	a, tt := newVolumesApp(t, engine)
	if a.Page() != pageVolumes {
		t.Fatalf("page = %q", a.Page())
	}
	for _, want := range []string{
		"Volumes", "Filter volumes", "Refresh", "2 volumes",
		"Name", "Driver", "Size", "Created", "Actions",
		"pgdata", "cache", "local", "4.0 kB", "—", "2026-01-02 03:04:05 UTC", "Remove",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	if got := volumeSizeLabel(sampleVolumes()[0]); got != "4.0 kB" {
		t.Fatalf("volumeSizeLabel = %q", got)
	}
	if got := volumeSizeLabel(volume.Volume{UsageData: &volume.UsageData{Size: -1}}); got != "—" {
		t.Fatalf("volumeSizeLabel(-1) = %q", got)
	}
}

func TestVolumesFilterBox(t *testing.T) {
	engine := &fakeEngine{
		host:        "unix:///var/run/docker.sock",
		listVolumes: func(context.Context) ([]volume.Volume, error) { return sampleVolumes(), nil },
	}
	a, tt := newVolumesApp(t, engine)
	click(t, tt, "Filter volumes")
	tt.Type("cache")
	tt.Frame()
	if !tt.HasText("1 of 2 volumes") || !tt.HasText("cache") || tt.HasText("pgdata") {
		t.Fatalf("filtered texts: %v", tt.Texts())
	}
	a.volumeFilter.Set("zzz")
	tt.Frame()
	if !tt.HasText("No volumes match the filter.") || !tt.HasText("Clear filter") {
		t.Fatalf("no-match texts: %v", tt.Texts())
	}
	click(t, tt, "Clear filter")
	if a.volumeFilter.Get() != "" || !tt.HasText("2 volumes") {
		t.Fatalf("clear filter: %q texts=%v", a.volumeFilter.Get(), tt.Texts())
	}
}

func TestVolumesEmptyState(t *testing.T) {
	engine := &fakeEngine{
		host:        "unix:///var/run/docker.sock",
		listVolumes: func(context.Context) ([]volume.Volume, error) { return nil, nil },
	}
	_, tt := newVolumesApp(t, engine)
	if !tt.HasText("No volumes") || !tt.HasText("0 volumes") {
		t.Fatalf("empty state texts: %v", tt.Texts())
	}
}

func TestVolumesErrorAndRetry(t *testing.T) {
	const host = "unix:///tmp/dockhand-volumes.sock"
	msg := "Cannot reach the Docker daemon at " + host + ". Make sure Docker or OrbStack is running, then try again."
	fail := true
	engine := &fakeEngine{
		host: host,
		listVolumes: func(context.Context) ([]volume.Volume, error) {
			if fail {
				return nil, &docker.Error{Op: "ListVolumes", Kind: docker.KindUnavailable, Host: host, Message: msg, Err: errors.New("no such file")}
			}
			return sampleVolumes(), nil
		},
	}
	a, tt := newVolumesApp(t, engine)
	for _, want := range []string{"Docker daemon unreachable", msg, "Socket: /tmp/dockhand-volumes.sock", "Retry"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	fail = false
	click(t, tt, "Retry")
	if a.VolumeState() != LoadLoaded || !tt.HasText("pgdata") || tt.HasText(msg) {
		t.Fatalf("after retry: state=%v texts=%v", a.VolumeState(), tt.Texts())
	}
}

func singleVolumeApp(t *testing.T, engine *fakeEngine) (*App, *ui.Tester) {
	t.Helper()
	engine.listVolumes = func(context.Context) ([]volume.Volume, error) {
		return []volume.Volume{{Name: "pgdata", Driver: "local", CreatedAt: "2026-01-02T03:04:05Z"}}, nil
	}
	return newVolumesApp(t, engine)
}

func TestVolumeRemoveAsksForConfirmation(t *testing.T) {
	var removed string
	var force bool
	calls := 0
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		removeVolume: func(_ context.Context, name string, f bool) error {
			calls++
			removed, force = name, f
			return nil
		},
	}
	a, tt := singleVolumeApp(t, engine)
	click(t, tt, "Remove")
	if a.confirm.Get() == nil || !tt.HasText(`Remove volume "pgdata"?`) || !tt.HasText("Cancel") {
		t.Fatalf("confirmation not shown: %v", tt.Texts())
	}
	if calls != 0 {
		t.Fatal("RemoveVolume called before confirmation")
	}
	click(t, tt, "Cancel")
	if a.confirm.Get() != nil || calls != 0 {
		t.Fatalf("after Cancel: confirm=%v calls=%d", a.confirm.Get() != nil, calls)
	}
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	if calls != 1 || removed != "pgdata" || force {
		t.Fatalf("RemoveVolume(name=%q, force=%v) calls=%d", removed, force, calls)
	}
	if a.confirm.Get() != nil || a.notice.Get().text != "Removed volume pgdata." || !tt.HasText("Removed volume pgdata.") {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
	if a.VolumeState() != LoadLoaded {
		t.Fatalf("volumes not refreshed: %v", a.VolumeState())
	}
	tt.Advance(5 * time.Second)
	tt.Frame()
	if tt.HasText("Removed volume pgdata.") || a.notice.Get().text != "" {
		t.Fatal("volume removal toast did not expire")
	}
}

func TestVolumeRemoveErrorNotice(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		removeVolume: func(context.Context, string, bool) error {
			return &docker.Error{Op: "RemoveVolume", Kind: docker.KindConflict, Host: "unix:///var/run/docker.sock", Message: "Docker refused the request: volume is in use - [c1]"}
		},
	}
	a, tt := singleVolumeApp(t, engine)
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	want := "Could not remove volume pgdata: Docker refused the request: volume is in use - [c1]"
	if !a.notice.Get().err || a.notice.Get().text != want || !tt.HasText(want) {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
}
