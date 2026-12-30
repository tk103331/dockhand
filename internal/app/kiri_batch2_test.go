package app

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"

	"dockhand/internal/docker"
)

func TestEndpointSwitcherAndShortcuts(t *testing.T) {
	var switchedTo string
	eng1 := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
	}
	eng2 := &fakeEngine{
		host: "unix:///Users/ada/.kiri/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{ID: "k1", Names: []string{"/kiri-web"}, Image: "nginx", State: container.StateRunning}}, nil
		},
	}

	opts := syncOpts(eng1)
	opts.DiscoverEndpoints = func() []docker.EndpointOption {
		return []docker.EndpointOption{
			{Name: "System Docker", Host: eng1.host, Source: "socket"},
			{Name: "Kiri", Host: eng2.host, Source: "socket"},
		}
	}
	opts.NewEngine = func(host string) docker.Engine {
		switchedTo = host
		return eng2
	}

	a := New(opts)
	tt := ui.NewTester(a.view, 1040, 720)
	a.RefreshContainers()
	tt.Frame()

	// Switch daemon via endpoint dialog.
	a.openEndpointSwitcher()
	tt.Frame()
	if !tt.HasText("Switch Docker daemon") || !tt.HasText("Kiri") {
		t.Fatalf("endpoint switcher missing items: %v", tt.Texts())
	}
	a.switchHost(eng2.host)
	tt.Frame()
	if switchedTo != eng2.host || a.Host() != eng2.host || !tt.HasText("kiri-web") {
		t.Fatalf("switch failed: switchedTo=%q host=%q texts=%v", switchedTo, a.Host(), tt.Texts())
	}

	// Escape from detail page returns to containers list.
	a.openContainer("k1", "kiri-web")
	tt.Frame()
	if a.Page() != pageDetail {
		t.Fatalf("page = %q, want detail", a.Page())
	}
	a.escapeBack()
	tt.Frame()
	if a.Page() != pageContainers {
		t.Fatalf("escapeBack did not return to containers: page=%q", a.Page())
	}
}

func TestTrayMenuReflectsContainersAndStatus(t *testing.T) {
	a := New(syncOpts(&fakeEngine{host: "unix:///var/run/docker.sock"}))
	a.daemonState.Set(DaemonConnected)
	a.containers.Set(viewTestContainers())

	items := a.buildTrayMenuItems()
	var labels []string
	for _, it := range items {
		labels = append(labels, it.Label)
	}
	joined := strings.Join(labels, " | ")
	for _, want := range []string{"Docker: Connected (1 running)", "Show Dockhand", "● web", "○ db", "Quit Dockhand"} {
		if !strings.Contains(joined, want) {
			t.Errorf("tray menu missing %q; labels: %v", want, labels)
		}
	}
}

func TestBulkContainerActionsAndCommit(t *testing.T) {
	var stopped []string
	var commitRef, commitComment string
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		stop: func(_ context.Context, id string, _ *int) error {
			stopped = append(stopped, id)
			return nil
		},
		ctrCommit: func(_ context.Context, _, ref, comment string) (string, error) {
			commitRef, commitComment = ref, comment
			return "sha256:snap1234567890", nil
		},
	}

	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()

	ctrs := viewTestContainers()
	a.toggleContainerSelected(ctrs[0].ID)
	a.toggleContainerSelected(ctrs[1].ID)
	tt.Frame()
	if !tt.HasText("2 selected") || !tt.HasText("Stop selected") {
		t.Fatalf("bulk bar missing: %v", tt.Texts())
	}

	a.bulkContainerAction(actionStop)
	tt.Frame()
	if len(stopped) != 2 {
		t.Fatalf("bulk stop called %d times, want 2", len(stopped))
	}
	if len(a.selectedContainerIDs()) != 0 {
		t.Fatalf("selection not cleared after bulk action")
	}

	// Commit container dialog.
	a.openCommitForm(ctrs[0].ID, "web:snap1")
	tt.Frame()
	a.commit.Comment.Set("backup before upgrade")
	a.commitContainer()
	tt.Frame()
	if commitRef != "web:snap1" || commitComment != "backup before upgrade" {
		t.Fatalf("commit = (%q, %q)", commitRef, commitComment)
	}
	if !strings.Contains(a.notice.Get().text, "Committed image web:snap1") {
		t.Fatalf("notice = %+v", a.notice.Get())
	}
}

func TestDetailPortsOpenRawJSONTopDiffAndLogExport(t *testing.T) {
	var openedURL string
	tmpDir := t.TempDir()
	logOutPath := filepath.Join(tmpDir, "web.log")

	engine := detailEngine(func(_ context.Context, _ string, _ docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("alpha\nbeta\n")), nil
	})
	engine.ctrTop = func(_ context.Context, _ string) (docker.ContainerTopResult, error) {
		return docker.ContainerTopResult{
			Titles:    []string{"PID", "USER", "CMD"},
			Processes: [][]string{{"1", "root", "nginx -g daemon off;"}},
		}, nil
	}
	engine.ctrDiff = func(_ context.Context, _ string) ([]container.FilesystemChange, error) {
		return []container.FilesystemChange{
			{Kind: container.ChangeAdd, Path: "/tmp/created.txt"},
			{Kind: container.ChangeModify, Path: "/etc/nginx/nginx.conf"},
			{Kind: container.ChangeDelete, Path: "/tmp/old.log"},
		}, nil
	}

	sched := &threadedScheduler{}
	a := New(Options{
		Engine:    engine,
		Version:   "0.1.0",
		RuntimeOS: "darwin",
		Async:     sched.async,
		Post:      sched.post,
		OpenExternal: func(u string) error {
			openedURL = u
			return nil
		},
		SaveDialog: func(mygo.SaveDialogOptions) (string, error) {
			return logOutPath, nil
		},
	})
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()
	t.Cleanup(a.markClosed)
	p := newPumper(sched)

	openDetail(t, a, tt, p)

	// Published port URL button opens in browser.
	click(t, tt, "Open http://localhost:8080")
	if openedURL != "http://localhost:8080" {
		t.Fatalf("openedURL = %q, want http://localhost:8080", openedURL)
	}

	// Raw JSON toggle shows raw inspect JSON.
	click(t, tt, "Raw JSON")
	if !tt.HasText("Copy JSON") || !tt.HasText(`"Image":`) {
		t.Fatalf("Raw JSON missing: %v", tt.Texts())
	}
	click(t, tt, "Summary")

	// Export logs writes buffered lines to disk.
	openLogs(t, a, tt, p)
	a.exportLogs()
	p.until(t, "logs exported", func() bool { return strings.Contains(a.notice.Get().text, "Exported 2 log lines") })
	b, err := os.ReadFile(logOutPath)
	if err != nil || string(b) != "alpha\nbeta\n" {
		t.Fatalf("exported log file = %q, err=%v", string(b), err)
	}

	// Processes (Top) tab.
	click(t, tt, "Processes")
	p.until(t, "top loaded", func() bool { return a.detail.TopState.Get() == LoadLoaded })
	tt.Frame()
	if !tt.HasText("nginx -g daemon off;") {
		t.Fatalf("top tab missing process: %v", tt.Texts())
	}

	// Changes (Diff) tab.
	click(t, tt, "Changes")
	p.until(t, "diff loaded", func() bool { return a.detail.DiffState.Get() == LoadLoaded })
	tt.Frame()
	for _, want := range []string{"Added", "/tmp/created.txt", "Modified", "/etc/nginx/nginx.conf", "Deleted", "/tmp/old.log"} {
		if !tt.HasText(want) {
			t.Errorf("diff tab missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestContainerFileDownloadAndUpload(t *testing.T) {
	tmpDir := t.TempDir()
	dlPath := filepath.Join(tmpDir, "downloaded.txt")
	upSrc := filepath.Join(tmpDir, "upload.txt")
	if err := os.WriteFile(upSrc, []byte("uploaded payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	var uploadedDir string
	var uploadedFileName, uploadedContent string
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("")), nil
	})
	engine.copyFromCtr = func(_ context.Context, _, _ string) (io.ReadCloser, error) {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		data := []byte("downloaded payload")
		_ = tw.WriteHeader(&tar.Header{Name: "cfg.ini", Mode: 0o644, Size: int64(len(data))})
		_, _ = tw.Write(data)
		_ = tw.Close()
		return io.NopCloser(bytes.NewReader(buf.Bytes())), nil
	}
	engine.copyToCtr = func(_ context.Context, _, dstDir string, content io.Reader) error {
		uploadedDir = dstDir
		tr := tar.NewReader(content)
		hdr, err := tr.Next()
		if err != nil {
			return err
		}
		uploadedFileName = hdr.Name
		b, _ := io.ReadAll(tr)
		uploadedContent = string(b)
		return nil
	}

	opts := syncOpts(engine)
	opts.SaveDialog = func(mygo.SaveDialogOptions) (string, error) { return dlPath, nil }
	opts.OpenDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{upSrc}, nil }

	a := New(opts)
	a.detail.ID.Set("c1")
	a.detail.files.Path.Set("/etc")

	a.downloadContainerFile("/etc/cfg.ini")
	got, err := os.ReadFile(dlPath)
	if err != nil || string(got) != "downloaded payload" {
		t.Fatalf("downloaded = %q, err=%v", string(got), err)
	}

	a.uploadFileToContainer()
	if uploadedDir != "/etc" || uploadedFileName != "upload.txt" || uploadedContent != "uploaded payload" {
		t.Fatalf("uploaded = (%q, %q, %q)", uploadedDir, uploadedFileName, uploadedContent)
	}
}

func TestHubSearchImageTagSaveLoadAndNetworkConnect(t *testing.T) {
	tmpDir := t.TempDir()
	saveTar := filepath.Join(tmpDir, "nginx.tar")
	loadTar := filepath.Join(tmpDir, "load.tar")
	if err := os.WriteFile(loadTar, []byte("tar-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	var taggedSrc, taggedDst string
	var connectedCtr, disconnectedCtr string
	engine := &fakeEngine{
		host:       "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
		imageSearch: func(_ context.Context, term string, _ int) ([]registry.SearchResult, error) {
			return []registry.SearchResult{
				{Name: term, IsOfficial: true, StarCount: 15000, Description: "Official image"},
			}, nil
		},
		imageTag: func(_ context.Context, src, dst string) error {
			taggedSrc, taggedDst = src, dst
			return nil
		},
		imageSave: func(_ context.Context, _ []string) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("saved-image-tar")), nil
		},
		imageLoad: func(_ context.Context, _ io.Reader) (string, error) {
			return "Loaded image: custom:v1", nil
		},
		inspectNet: func(_ context.Context, _ string) (network.Inspect, error) {
			return network.Inspect{Network: network.Network{ID: "n1", Name: "appnet", Driver: "bridge"}}, nil
		},
		netConnect: func(_ context.Context, _, cid string) error {
			connectedCtr = cid
			return nil
		},
		netDisconn: func(_ context.Context, _, cid string, _ bool) error {
			disconnectedCtr = cid
			return nil
		},
	}

	opts := syncOpts(engine)
	opts.SaveDialog = func(mygo.SaveDialogOptions) (string, error) { return saveTar, nil }
	opts.OpenDialog = func(mygo.OpenDialogOptions) ([]string, error) { return []string{loadTar}, nil }

	a := New(opts)
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageImages)
	tt.Frame()

	// Docker Hub Search.
	a.pullRef.Set("redis")
	a.searchHub()
	tt.Frame()
	if !tt.HasText("Docker Hub results") || !tt.HasText("redis") || !tt.HasText("Official") {
		t.Fatalf("hub search missing results: %v", tt.Texts())
	}

	// Image Tag, Save .tar, Load .tar.
	a.openImageTagForm("nginx:latest")
	a.imgTag.Target.Set("myrepo/nginx:v2")
	a.tagImage()
	if taggedSrc != "nginx:latest" || taggedDst != "myrepo/nginx:v2" {
		t.Fatalf("tag = (%q, %q)", taggedSrc, taggedDst)
	}
	a.saveImageTar("nginx:latest")
	saved, err := os.ReadFile(saveTar)
	if err != nil || string(saved) != "saved-image-tar" {
		t.Fatalf("saved tar = %q, err=%v", string(saved), err)
	}
	a.loadImageTar()
	if !strings.Contains(a.notice.Get().text, "Loaded image: custom:v1") {
		t.Fatalf("load notice = %+v", a.notice.Get())
	}

	// Network Connect / Disconnect.
	a.netConnectTarget.Set("web")
	a.connectToNetwork("n1")
	if connectedCtr != "web" {
		t.Fatalf("connectedCtr = %q", connectedCtr)
	}
	a.disconnectFromNetwork("n1", "c1", "web")
	if disconnectedCtr != "c1" {
		t.Fatalf("disconnectedCtr = %q", disconnectedCtr)
	}
}
