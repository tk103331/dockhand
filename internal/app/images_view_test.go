package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/image"

	"dockhand/internal/docker"
)

func sampleImages() []image.Summary {
	return []image.Summary{
		{
			ID:       "sha256:1111111111111111111111111111111111111111111111111111111111111111",
			RepoTags: []string{"nginx:latest", "nginx:stable"},
			Size:     2048,
			Created:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Unix(),
		},
		{
			ID:       "sha256:2222222222222222222222222222222222222222222222222222222222222222",
			RepoTags: nil,
			Size:     1024,
			Created:  time.Date(2025, 12, 31, 23, 59, 0, 0, time.UTC).Unix(),
		},
	}
}

func newImagesApp(t *testing.T, engine *fakeEngine) (*App, *ui.Tester) {
	t.Helper()
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageImages)
	tt.Frame()
	return a, tt
}

func TestImagesLoadingState(t *testing.T) {
	sched := &manualScheduler{}
	engine := &fakeEngine{
		host:       "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
	}
	a := New(Options{Engine: engine, Version: "0.1.0", RuntimeOS: "darwin", Async: sched.async, Post: sched.post})
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageImages)
	tt.Frame()
	if a.ImageState() != LoadLoading || !tt.HasText("Loading images…") {
		t.Fatalf("state=%v texts=%v", a.ImageState(), tt.Texts())
	}
	if !tt.HasText("Images") || !tt.HasText("Prune") || !tt.HasText("Refresh") {
		t.Fatalf("toolbar missing: %v", tt.Texts())
	}
	sched.runJob(0)
	sched.runPosts()
	tt.Frame()
	if a.ImageState() != LoadLoaded || !tt.HasText("nginx") || tt.HasText("Loading images…") {
		t.Fatalf("after load: state=%v texts=%v", a.ImageState(), tt.Texts())
	}
}

func TestImagesPopulatedTable(t *testing.T) {
	engine := &fakeEngine{
		host:       "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
	}
	a, tt := newImagesApp(t, engine)
	if a.Page() != pageImages {
		t.Fatalf("page = %q", a.Page())
	}
	for _, want := range []string{
		"Images", "Filter images", "Prune", "Refresh", "3 images",
		"Repository", "Tag", "ID", "Size", "Created", "Actions",
		"nginx", "latest", "stable", "<none>",
		"111111111111", "222222222222",
		"2.0 kB", "1.0 kB", "2026-01-02 03:04:05 UTC", "Remove",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	rows := imageRowsOf(sampleImages())
	if len(rows) != 3 || rows[0].ref != "nginx:latest" || rows[1].ref != "nginx:stable" || rows[2].repo != "<none>" || rows[2].ref != sampleImages()[1].ID {
		t.Fatalf("imageRowsOf = %+v", rows)
	}
	repo, tag := splitRepoTag("localhost:5000/app:v1")
	if repo != "localhost:5000/app" || tag != "v1" {
		t.Fatalf("splitRepoTag = %q, %q", repo, tag)
	}
}

func TestImagesLegacyDanglingRemoveByID(t *testing.T) {
	imgs := sampleImages()
	for i := range imgs {
		imgs[i].RepoTags = []string{"<none>:<none>"}
	}
	imgs = append(imgs, image.Summary{ID: "sha256:333333333333", RepoTags: []string{"app:v1", "app:v1"}})
	var removed string
	_, tt := newImagesApp(t, &fakeEngine{
		listImages: func(context.Context, bool) ([]image.Summary, error) { return imgs, nil },
		removeImage: func(_ context.Context, ref string, _ docker.ImageRemoveOptions) error {
			removed = ref
			return nil
		},
	})
	if !tt.HasExactText("3 images") || !tt.HasText("<none>") || !tt.HasText("app") {
		t.Fatalf("expected two dangling images and one tag: %v", tt.Texts())
	}
	// Click the second row by its displayed ID, independently of the row key.
	id, ok := tt.Find(shortImageID(imgs[1].ID))
	button, found := tt.AccessByRole(ui.RoleButton, "Remove")
	if !ok || !found {
		t.Fatalf("missing ID or Remove button: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: button.Bounds.Center().X, Y: id.Center().Y})
	tt.Frame()
	if !tt.HasExactText(`Remove image "` + imgs[1].ID + `"?`) {
		t.Fatalf("wrong confirmation: %v", tt.Texts())
	}
	click(t, tt, "Remove")
	if removed != imgs[1].ID {
		t.Fatalf("removed %q, want %q", removed, imgs[1].ID)
	}
}

func TestImagesFilterBox(t *testing.T) {
	engine := &fakeEngine{
		host:       "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
	}
	a, tt := newImagesApp(t, engine)
	click(t, tt, "Filter images")
	tt.Type("stable")
	tt.Frame()
	if !tt.HasText("1 of 3 images") || !tt.HasText("stable") || tt.HasText("<none>") {
		t.Fatalf("filtered texts: %v", tt.Texts())
	}
	a.imageFilter.Set("zzz-no-match")
	tt.Frame()
	if !tt.HasText("No images match the filter.") || !tt.HasText("Clear filter") {
		t.Fatalf("no-match texts: %v", tt.Texts())
	}
	click(t, tt, "Clear filter")
	if a.imageFilter.Get() != "" || !tt.HasText("3 images") {
		t.Fatalf("clear filter: %q texts=%v", a.imageFilter.Get(), tt.Texts())
	}
}

func TestImagesEmptyState(t *testing.T) {
	engine := &fakeEngine{
		host:       "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) { return nil, nil },
	}
	_, tt := newImagesApp(t, engine)
	if !tt.HasText("No images") || !tt.HasText("0 images") {
		t.Fatalf("empty state texts: %v", tt.Texts())
	}
}

func TestImagesErrorAndRetry(t *testing.T) {
	const host = "unix:///tmp/dockhand-images.sock"
	msg := "Cannot reach the Docker daemon at " + host + ". Make sure Docker or OrbStack is running, then try again."
	fail := true
	engine := &fakeEngine{
		host: host,
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			if fail {
				return nil, &docker.Error{Op: "ListImages", Kind: docker.KindUnavailable, Host: host, Message: msg, Err: errors.New("no such file")}
			}
			return sampleImages(), nil
		},
	}
	a, tt := newImagesApp(t, engine)
	for _, want := range []string{"Docker daemon unreachable", msg, "Socket: /tmp/dockhand-images.sock", "Retry"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	fail = false
	click(t, tt, "Retry")
	if a.ImageState() != LoadLoaded || !tt.HasText("nginx") || tt.HasText(msg) {
		t.Fatalf("after retry: state=%v texts=%v", a.ImageState(), tt.Texts())
	}
}

func singleImageApp(t *testing.T, engine *fakeEngine) (*App, *ui.Tester) {
	t.Helper()
	engine.listImages = func(context.Context, bool) ([]image.Summary, error) {
		return []image.Summary{{ID: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", RepoTags: []string{"nginx:latest"}, Size: 1024, Created: 1767323045}}, nil
	}
	return newImagesApp(t, engine)
}

func TestImageRemoveAsksForConfirmation(t *testing.T) {
	var gotRef string
	var gotOpts docker.ImageRemoveOptions
	removed := false
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		removeImage: func(_ context.Context, id string, opts docker.ImageRemoveOptions) error {
			removed = true
			gotRef, gotOpts = id, opts
			return nil
		},
	}
	a, tt := singleImageApp(t, engine)
	click(t, tt, "Remove")
	if a.confirm.Get() == nil || !tt.HasText(`Remove image "nginx:latest"?`) || !tt.HasText("Cancel") {
		t.Fatalf("confirmation not shown: confirm=%v texts=%v", a.confirm.Get() != nil, tt.Texts())
	}
	if removed {
		t.Fatal("RemoveImage called before confirmation")
	}
	click(t, tt, "Cancel")
	if a.confirm.Get() != nil || removed {
		t.Fatalf("after Cancel: confirm=%v removed=%v", a.confirm.Get() != nil, removed)
	}
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	if !removed || gotRef != "nginx:latest" || gotOpts.Force || gotOpts.PruneChildren {
		t.Fatalf("RemoveImage(ref=%q, opts=%+v)", gotRef, gotOpts)
	}
	if a.confirm.Get() != nil || a.notice.Get().text != "Removed image nginx:latest." || !tt.HasText("Removed image nginx:latest.") {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
	if a.ImageState() != LoadLoaded {
		t.Fatalf("images not refreshed: %v", a.ImageState())
	}
}

func TestImageRemoveErrorNotice(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		removeImage: func(context.Context, string, docker.ImageRemoveOptions) error {
			return &docker.Error{Op: "RemoveImage", Kind: docker.KindConflict, Host: "unix:///var/run/docker.sock", Message: "Docker refused the request: image is being used by running container web"}
		},
	}
	a, tt := singleImageApp(t, engine)
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	want := "Could not remove image nginx:latest: Docker refused the request: image is being used by running container web"
	if !a.notice.Get().err || a.notice.Get().text != want || !tt.HasText(want) {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
}

func TestImagePruneAsksForConfirmation(t *testing.T) {
	pruned := 0
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		pruneImages: func(context.Context) (docker.PruneResult, error) {
			pruned++
			return docker.PruneResult{Deleted: 2, Reclaimed: 2048}, nil
		},
	}
	a, tt := singleImageApp(t, engine)
	click(t, tt, "Prune")
	if a.confirm.Get() == nil || !tt.HasText("Prune unused images?") {
		t.Fatalf("prune confirmation not shown: %v", tt.Texts())
	}
	if pruned != 0 {
		t.Fatal("PruneImages called before confirmation")
	}
	click(t, tt, "Prune")
	if pruned != 1 {
		t.Fatalf("PruneImages calls = %d", pruned)
	}
	want := "Pruned 2 images, reclaimed 2.0 kB."
	if a.notice.Get().err || a.notice.Get().text != want || !tt.HasText(want) {
		t.Fatalf("notice = %+v texts=%v", a.notice.Get(), tt.Texts())
	}
	if a.pruning.Get() || a.ImageState() != LoadLoaded {
		t.Fatalf("after prune: pruning=%v state=%v", a.pruning.Get(), a.ImageState())
	}
}

func TestImagePruneNothingToDoAndError(t *testing.T) {
	fail := false
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		pruneImages: func(context.Context) (docker.PruneResult, error) {
			if fail {
				return docker.PruneResult{}, &docker.Error{Op: "PruneImages", Kind: docker.KindInternal, Host: "unix:///var/run/docker.sock", Message: "The Docker daemon reported an error: disk busy"}
			}
			return docker.PruneResult{}, nil
		},
	}
	a, tt := singleImageApp(t, engine)
	a.pruneImages()
	tt.Frame()
	if a.notice.Get().text != "No unused images to prune." {
		t.Fatalf("notice = %+v", a.notice.Get())
	}
	fail = true
	a.pruneImages()
	tt.Frame()
	if !a.notice.Get().err || !strings.Contains(a.notice.Get().text, "Could not prune images: The Docker daemon reported an error: disk busy") {
		t.Fatalf("notice = %+v", a.notice.Get())
	}
	if a.pruning.Get() {
		t.Fatal("pruning flag stuck")
	}
}
