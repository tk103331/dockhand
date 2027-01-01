package app

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/api/types/volume"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"dockhand/internal/docker"
)

func TestOrbStackHelpers(t *testing.T) {
	if !isOrbStackHost("unix:///Users/tk/.orbstack/run/docker.sock", "") {
		t.Fatal("expected orbstack socket to be detected")
	}
	if got := friendlyDaemonName("unix:///Users/tk/.orbstack/run/docker.sock", ""); got != "OrbStack" {
		t.Fatalf("friendlyDaemonName = %q, want OrbStack", got)
	}
	if got := friendlyDaemonName("unix:///Users/tk/.colima/default/docker.sock", ""); got != "Colima" {
		t.Fatalf("friendlyDaemonName = %q, want Colima", got)
	}

	doms := orbStackDomains(
		"unix:///Users/tk/.orbstack/run/docker.sock",
		"",
		"/mydb-local-clickhouse",
		map[string]string{
			labelOrbStackDomains: "custom.local, api.local",
			labelComposeProject:  "mydb",
			labelComposeService:  "clickhouse",
		},
	)
	wantDoms := []string{"custom.local", "api.local", "clickhouse.mydb.orb.local", "mydb-local-clickhouse.orb.local"}
	if !slices.Equal(doms, wantDoms) {
		t.Fatalf("orbStackDomains = %v, want %v", doms, wantDoms)
	}

	netBps, diskBps := computeIORates(
		docker.StatsSample{NetworkRx: 1000, NetworkTx: 2000, BlockRead: 500, BlockWrite: 500},
		docker.StatsSample{NetworkRx: 3000, NetworkTx: 4000, BlockRead: 4500, BlockWrite: 2500},
		2*time.Second,
	)
	if netBps != 2000 || diskBps != 3000 {
		t.Fatalf("rates = (%v, %v), want (2000, 3000)", netBps, diskBps)
	}
	if got := formatRateBytes(0); got != "0 kB/s" {
		t.Fatalf("formatRateBytes(0) = %q", got)
	}
	if got := formatRateBytes(33 * 1024); got != "33 kB/s" {
		t.Fatalf("formatRateBytes(33KB) = %q", got)
	}

	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	if got := formatRelativeTime(now.Add(-2*time.Hour), now); got != "2 hours ago" {
		t.Fatalf("formatRelativeTime = %q", got)
	}
	if got := formatRelativeTime(now.Add(-45*24*time.Hour), now); got != "6 weeks ago" {
		t.Fatalf("formatRelativeTime(45d) = %q", got)
	}
}

func TestOrbStackOverviewDomainIPHealthAndClone(t *testing.T) {
	var openedURL string
	ins := sampleInspect(true)
	ins.Name = "/mydb-local-clickhouse"
	ins.RestartCount = 2
	ins.State.Health = &container.Health{
		Status:        container.Healthy,
		FailingStreak: 0,
		Log:           []*container.HealthcheckResult{{Output: "OK"}},
	}
	ins.Config.Cmd = []string{"clickhouse-server", "--config-file=/etc/clickhouse.xml"}
	ins.Config.WorkingDir = "/var/lib/clickhouse"
	ins.HostConfig = &container.HostConfig{
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
	}
	ins.NetworkSettings.Networks = map[string]*network.EndpointSettings{
		"bridge": {
			NetworkID: "net123",
			IPAddress: netip.MustParseAddr("192.168.215.8"),
		},
	}

	engine := &fakeEngine{
		host: "unix:///Users/tk/.orbstack/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{
				ID:     ins.ID,
				Names:  []string{ins.Name},
				Image:  "clickhouse/clickhouse-server:24.8",
				State:  container.StateRunning,
				Status: "Up 26 hours",
			}}, nil
		},
		inspect: func(context.Context, string) (container.InspectResponse, error) { return ins, nil },
	}
	opts := syncOpts(engine)
	opts.OpenExternal = func(u string) error {
		openedURL = u
		return nil
	}
	a := New(opts)
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Friendly daemon badge in status bar.
	if !tt.HasText("OrbStack") {
		t.Fatalf("missing OrbStack status badge: %v", tt.Texts())
	}

	// Open container detail.
	click(t, tt, "mydb-local-clickhouse")
	for _, want := range []string{
		"mydb-local-clickhouse.orb.local",
		"192.168.215.8",
		"Port Forwards",
		"Host Port",
		"Container Port",
		"Protocol",
		"healthy",
		"Copy docker run",
		"Clone",
	} {
		if !tt.HasText(want) {
			t.Errorf("overview missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Clicking the OrbStack domain opens https://<name>.orb.local.
	click(t, tt, "mydb-local-clickhouse.orb.local")
	if openedURL != "https://mydb-local-clickhouse.orb.local" {
		t.Fatalf("openedURL = %q, want https://mydb-local-clickhouse.orb.local", openedURL)
	}

	// Reconstructed docker run command includes name, ports, env, mounts and image.
	cmd := buildDockerRunCommand(ins)
	for _, frag := range []string{"--name mydb-local-clickhouse", "--restart unless-stopped", "-p 8080:80", "-e A=1", "nginx:latest"} {
		if !strings.Contains(cmd, frag) {
			t.Errorf("docker run command %q missing %q", cmd, frag)
		}
	}

	// Clicking Clone pre-fills the Run container dialog.
	click(t, tt, "Clone")
	if !a.create.Open.Get() {
		t.Fatal("Clone did not open Run container dialog")
	}
	if a.create.Name.Get() != "mydb-local-clickhouse-copy" || a.create.Image.Get() != "nginx:latest" || a.create.WorkingDir.Get() != "/var/lib/clickhouse" {
		t.Fatalf("clone form = name:%q img:%q wd:%q", a.create.Name.Get(), a.create.Image.Get(), a.create.WorkingDir.Get())
	}
	if !strings.Contains(a.create.Ports.Get(), "8080:80") || !strings.Contains(a.create.Env.Get(), "A=1") {
		t.Fatalf("clone ports=%q env=%q", a.create.Ports.Get(), a.create.Env.Get())
	}
}

func TestBuildsPageListFilterDetailAndPrune(t *testing.T) {
	now := time.Now()
	pruned := false
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		diskUsage: func(context.Context) (docker.DiskUsageSummary, error) {
			items := []build.CacheRecord{
				{
					ID:          "rec-1",
					Type:        "regular",
					Description: "[build 1/2] RUN go build ./...",
					InUse:       true,
					Size:        50 * 1024 * 1024,
					UsageCount:  4,
					CreatedAt:   now.Add(-2 * time.Hour),
				},
				{
					ID:          "rec-2",
					Type:        "source.local",
					Description: "[stage-1] COPY . /app",
					InUse:       false,
					Size:        12 * 1024 * 1024,
					UsageCount:  1,
					CreatedAt:   now.Add(-48 * time.Hour),
				},
			}
			if pruned {
				items = items[:1]
			}
			return docker.DiskUsageSummary{
				BuildCache: docker.DiskUsageBucket{
					TotalCount:  int64(len(items)),
					ActiveCount: 1,
					TotalSize:   62 * 1024 * 1024,
					Reclaimable: 12 * 1024 * 1024,
				},
				BuildCacheItems: items,
			}, nil
		},
		pruneBuild: func(context.Context) (docker.PruneResult, error) {
			pruned = true
			return docker.PruneResult{Deleted: 1, Reclaimed: 12 * 1024 * 1024}, nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	tt.Frame()

	click(t, tt, "Builds")
	if a.Page() != pageBuilds {
		t.Fatalf("page = %q, want builds", a.Page())
	}
	for _, want := range []string{"[build 1/2] RUN go build ./...", "[stage-1] COPY . /app", "In Use", "Cached", "2 build records"} {
		if !tt.HasText(want) {
			t.Errorf("builds page missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Click a build step to open its detail panel, then close it before filtering.
	click(t, tt, "[build 1/2] RUN go build ./...")
	if !tt.HasText("Build step details") || !tt.HasText("rec-1") {
		t.Fatalf("build detail panel missing: %v", tt.Texts())
	}
	click(t, tt, "Close")

	// Filter builds to Unused only.
	a.buildStatusFilter.Set(buildFilterUnused)
	tt.Frame()
	if tt.HasText("[build 1/2] RUN go build ./...") || !tt.HasText("[stage-1] COPY . /app") {
		t.Fatalf("unused filter failed: %v", tt.Texts())
	}
	a.buildStatusFilter.Set(buildFilterAll)
	tt.Frame()

	// Prune build cache.
	click(t, tt, "Prune")
	click(t, tt, "Prune") // confirm dialog
	if !pruned || len(a.builds.Get()) != 1 {
		t.Fatalf("prune failed: pruned=%v len=%d", pruned, len(a.builds.Get()))
	}
}

func TestVolumeAndImageFilesTabsAndUsageFilters(t *testing.T) {
	// Create a temp dir to verify local-fallback Volume Files tab as well.
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "dump.rdb"), []byte("REDIS-SNAPSHOT"), 0o644); err != nil {
		t.Fatal(err)
	}

	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	content := []byte("hello from container file\n")
	_ = tw.WriteHeader(&tar.Header{Name: "entrypoint.sh", Mode: 0o644, Size: int64(len(content))})
	_, _ = tw.Write(content)
	_ = tw.Close()

	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{{
				ID:      "c-run",
				Names:   []string{"/redis"},
				Image:   "redis:7",
				ImageID: "sha256:img-redis",
				State:   container.StateRunning,
				Status:  "Up 1h",
				Mounts:  []container.MountPoint{{Name: "redis-data", Destination: "/data"}},
			}}, nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) {
			return []volume.Volume{
				{Name: "redis-data", Driver: "local", Mountpoint: "/var/lib/docker/volumes/redis-data/_data"},
				{Name: "unused-vol", Driver: "local", Mountpoint: tmpDir},
			}, nil
		},
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			return []image.Summary{
				{ID: "sha256:img-redis", RepoTags: []string{"redis:7"}, Size: 40 * 1024 * 1024},
				{ID: "sha256:img-alpine", RepoTags: []string{"alpine:3.20"}, Size: 8 * 1024 * 1024},
			}, nil
		},
		imageInspect: func(context.Context, string) (image.InspectResponse, error) {
			return image.InspectResponse{
				ID:           "sha256:img-redis",
				RepoTags:     []string{"redis:7"},
				Os:           "linux",
				Architecture: "arm64",
				Size:         40 * 1024 * 1024,
				Config: &dockerspec.DockerOCIImageConfig{
					ImageConfig: ocispec.ImageConfig{Volumes: map[string]struct{}{"/data": {}}},
				},
			}, nil
		},
		exec: func(_ context.Context, id string, cmd []string, _ bool) (docker.ExecResult, error) {
			if len(cmd) > 0 && cmd[len(cmd)-1] == "/etc" {
				return docker.ExecResult{
					ExitCode: 0,
					Output:   "-|regular file|120|1700000000|hosts\n",
				}, nil
			}
			return docker.ExecResult{
				ExitCode: 0,
				Output:   "-|directory|4096|1700000000|etc\n-|regular file|26|1700000000|entrypoint.sh\n",
			}, nil
		},
		copyFromCtr: func(context.Context, string, string) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(tarBuf.Bytes())), nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Volumes page: filter In Use vs Unused + open Volume Files tab.
	click(t, tt, "Volumes")
	if !tt.HasText("In Use") || !tt.HasText("Unused") {
		t.Fatalf("volumes usage badges missing: %v", tt.Texts())
	}
	a.volumeUsageFilter.Set(volFilterUnused)
	tt.Frame()
	if tt.HasText("redis-data") || !tt.HasText("unused-vol") {
		t.Fatalf("volume unused filter failed: %v", tt.Texts())
	}
	click(t, tt, "unused-vol")
	click(t, tt, "Files")
	if !tt.HasText("dump.rdb") {
		t.Fatalf("local volume files missing dump.rdb: %v", tt.Texts())
	}
	click(t, tt, "dump.rdb")
	if !tt.HasText("REDIS-SNAPSHOT") {
		t.Fatalf("local volume file preview missing: %v", tt.Texts())
	}

	// Images page: filter In Use + open Image Files tab.
	click(t, tt, "Images")
	a.imageUsageFilter.Set(imgFilterInUse)
	tt.Frame()
	if !tt.HasText("redis") || tt.HasText("alpine") {
		t.Fatalf("image in-use filter failed: %v", tt.Texts())
	}
	click(t, tt, "redis")
	if !tt.HasText("linux/arm64") || !tt.HasText("Pull update") {
		t.Fatalf("image detail missing platform or Pull update: %v", tt.Texts())
	}
	click(t, tt, "Files")
	if !tt.HasText("entrypoint.sh") || !tt.HasText("Folder") || !tt.HasText("File") {
		t.Fatalf("image files tab missing entries: %v", tt.Texts())
	}
	// Expand /etc inline in the image file tree!
	click(t, tt, "Toggle /etc")
	if !tt.HasText("hosts") {
		t.Fatalf("expanding /etc inline did not reveal hosts: %v", tt.Texts())
	}
	click(t, tt, "entrypoint.sh")
	if !tt.HasText("hello from container file") {
		t.Fatalf("image file preview missing: %v", tt.Texts())
	}
}

func TestCommandPaletteAndKeyboardShortcuts(t *testing.T) {
	engine := detailEngine(func(context.Context, string, docker.LogOptions) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("boot ok\n")), nil
	})
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Cmd+5 jumps directly to Builds page.
	tt.Key(ui.Cmd, ui.Key5)
	tt.Frame()
	if a.Page() != pageBuilds {
		t.Fatalf("Cmd+5 page = %q, want builds", a.Page())
	}

	// Cmd+K opens Command Palette.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !a.palette.Open.Get() || !tt.HasText("Quick Jump") {
		t.Fatalf("Cmd+K did not open command palette: %v", tt.Texts())
	}

	// Filter to "web" -> item 0 is "web", item 1 is "web — Logs".
	// Arrow down to highlight item 1 and press Enter to jump to Logs!
	a.palette.Query.Set("web")
	tt.Frame()
	if !tt.HasText("web — Logs") {
		t.Fatalf("palette missing 'web — Logs': %v", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.palette.ActiveIdx.Get() != 1 {
		t.Fatalf("ActiveIdx after KeyDown = %d, want 1", a.palette.ActiveIdx.Get())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.Page() != pageDetail || a.detail.Tab.Get() != tabLogs {
		t.Fatalf("palette jump failed: page=%q tab=%q", a.Page(), a.detail.Tab.Get())
	}
}

func TestComposeAggregatedLogsAndLogsStreamFilter(t *testing.T) {
	var optsMu sync.Mutex
	var gotOpts docker.LogOptions
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) {
			return []container.Summary{
				{
					ID:     "c-api",
					Names:  []string{"/myapp-api-1"},
					Image:  "myapp:latest",
					State:  container.StateRunning,
					Status: "Up 10m",
					Labels: map[string]string{
						labelComposeProject:    "myapp",
						labelComposeService:    "api",
						labelComposeWorkingDir: "/tmp/myapp",
					},
				},
				{
					ID:     "c-db",
					Names:  []string{"/myapp-db-1"},
					Image:  "postgres:16",
					State:  container.StateRunning,
					Status: "Up 10m",
					Labels: map[string]string{
						labelComposeProject: "myapp",
						labelComposeService: "db",
					},
				},
			}, nil
		},
		inspect: func(context.Context, string) (container.InspectResponse, error) {
			return sampleInspect(true), nil
		},
		logs: func(_ context.Context, id string, opts docker.LogOptions) (io.ReadCloser, error) {
			optsMu.Lock()
			gotOpts = opts
			optsMu.Unlock()
			if id == "c-api" {
				return io.NopCloser(strings.NewReader("2026-01-01T00:00:02Z api listening\n")), nil
			}
			return io.NopCloser(strings.NewReader("2026-01-01T00:00:01Z db ready\n")), nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Compose page: view combined stack logs.
	click(t, tt, "Compose")
	click(t, tt, "Logs")
	if !tt.HasText("Stack logs: myapp") || !tt.HasText("[api]") || !tt.HasText("[db]") {
		t.Fatalf("compose stack logs missing: %v", tt.Texts())
	}

	// Open container detail -> Logs -> switch stream to stderr.
	a.openContainerTab("c-api", "myapp-api-1", tabLogs)
	tt.Frame()
	a.detail.LogsStream.Set(logStreamStderr)
	a.loadLogs()
	tt.Frame()
	optsMu.Lock()
	captured := gotOpts
	optsMu.Unlock()
	if captured.Stdout || !captured.Stderr {
		t.Fatalf("stderr filter LogOptions = %+v, want Stdout=false Stderr=true", captured)
	}
}

func TestSelectAllAcrossTables(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			return []image.Summary{
				{ID: "sha256:1111", RepoTags: []string{"nginx:latest"}, Size: 2048},
				{ID: "sha256:2222", RepoTags: []string{"alpine:3.20"}, Size: 1024},
			}, nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) {
			return []volume.Volume{
				{Name: "vol-a", Driver: "local"},
				{Name: "vol-b", Driver: "local"},
			}, nil
		},
		listNetworks: func(context.Context) ([]network.Summary, error) {
			return []network.Summary{
				{ID: "n-bridge", Name: "bridge", Driver: "bridge", Scope: "local"},
				{ID: "n-app1", Name: "app-net-1", Driver: "bridge", Scope: "local"},
				{ID: "n-app2", Name: "app-net-2", Driver: "bridge", Scope: "local"},
			}, nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Containers: Select all -> 2 selected -> Deselect all -> 0 selected.
	click(t, tt, "Select all")
	if len(a.selectedContainerIDs()) != 2 || !tt.HasText("2 selected") || !tt.HasText("Deselect all") {
		t.Fatalf("containers select all failed: %d texts=%v", len(a.selectedContainerIDs()), tt.Texts())
	}
	click(t, tt, "Deselect all")
	if len(a.selectedContainerIDs()) != 0 {
		t.Fatalf("containers deselect all failed: %d", len(a.selectedContainerIDs()))
	}

	// Images: Filter then Select all selects only visible filtered rows.
	click(t, tt, "Images")
	a.imageFilter.Set("alpine")
	tt.Frame()
	click(t, tt, "Select all")
	if refs := a.selectedImageRefs(); len(refs) != 1 || refs[0] != "alpine:3.20" {
		t.Fatalf("filtered images select all = %v, want [alpine:3.20]", refs)
	}
	a.imageFilter.Set("")
	tt.Frame()
	// Partially selected shows Select all; clicking selects the remaining rows.
	click(t, tt, "Select all")
	if len(a.selectedImageRefs()) != 2 || !tt.HasText("Deselect all") {
		t.Fatalf("all images select all = %v", a.selectedImageRefs())
	}

	// Volumes: Select all selects both volumes.
	click(t, tt, "Volumes")
	click(t, tt, "Select all")
	if len(a.selectedVolumeNames()) != 2 || !tt.HasText("2 selected") {
		t.Fatalf("volumes select all = %v", a.selectedVolumeNames())
	}

	// Networks: Select all selects only custom (non-builtin) networks.
	click(t, tt, "Networks")
	click(t, tt, "Select all")
	if ids := a.selectedNetworkIDs(); len(ids) != 2 {
		t.Fatalf("networks select all = %v, want 2 custom networks", ids)
	}
}

func TestImageLayersGrouped(t *testing.T) {
	baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	appTime := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC).Unix()
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			return []image.Summary{{ID: "sha256:goimg", RepoTags: []string{"golang:1.27"}, Size: 800 * 1024 * 1024}}, nil
		},
		imageInspect: func(context.Context, string) (image.InspectResponse, error) {
			return image.InspectResponse{
				ID:           "sha256:goimg",
				RepoTags:     []string{"golang:1.27"},
				Os:           "linux",
				Architecture: "arm64",
				Size:         800 * 1024 * 1024,
				Config: &dockerspec.DockerOCIImageConfig{
					ImageConfig: ocispec.ImageConfig{
						Cmd:        []string{"bash"},
						WorkingDir: "/go",
						Env:        []string{"GOPATH=/go", "GOLANG_VERSION=1.27.3"},
					},
				},
			}, nil
		},
		imageHistory: func(context.Context, string) ([]image.HistoryResponseItem, error) {
			// Docker returns newest first.
			return []image.HistoryResponseItem{
				{CreatedBy: "/bin/sh -c #(nop) WORKDIR /go", Size: 1024, Created: appTime},
				{CreatedBy: "/bin/sh -c #(nop) ENV GOLANG_VERSION=1.27.3", Size: 0, Created: appTime},
				{CreatedBy: "COPY /target/ /", Size: 250 * 1024 * 1024, Created: appTime},
				{CreatedBy: "# debian.sh --arch 'arm64' out/ 'bookworm'", Size: 140 * 1024 * 1024, Created: baseTime},
			}, nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.navigate(pageImages)
	tt.Frame()
	a.openImage(imageRowsOf(a.images.Get())[0])
	tt.Frame()
	if !tt.HasText("How it runs") {
		t.Fatal("image info is missing the runtime configuration")
	}
	click(t, tt, "Layers")
	if tt.HasText("How it runs") {
		t.Fatal("image layers should omit the runtime configuration")
	}

	for _, want := range []string{
		"Added in this image",
		"From base image",
		"Config",
		"COPY /target/ /",
		"# debian.sh --arch 'arm64' out/ 'bookworm'",
	} {
		if !tt.HasText(want) {
			t.Errorf("image layers view missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestCreateContainerStructuredInputsAndImagePickers(t *testing.T) {
	var gotSpec docker.ContainerSpec
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			return []image.Summary{
				{ID: "sha256:111", RepoTags: []string{"nginx:alpine"}, Size: 40 * 1024 * 1024},
				{ID: "sha256:222", RepoTags: []string{"redis:7"}, Size: 120 * 1024 * 1024},
			}, nil
		},
		imageSearch: func(_ context.Context, term string, _ int) ([]registry.SearchResult, error) {
			return []registry.SearchResult{
				{Name: term, Description: "Official " + term, StarCount: 9999, IsOfficial: true},
			}, nil
		},
		create: func(_ context.Context, spec docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			gotSpec = spec
			return docker.ContainerCreateResult{ID: "new-ctr-123"}, nil
		},
		inspect: func(context.Context, string) (container.InspectResponse, error) {
			return sampleInspect(true), nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Open Run container modal.
	click(t, tt, "Run container")
	if !a.create.Open.Get() {
		t.Fatal("create dialog did not open")
	}

	// Escape should dismiss only the floating picker.
	click(t, tt, "Local")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !a.create.Open.Get() || tt.HasText("Local images") {
		t.Fatal("Escape should close only the image picker")
	}

	click(t, tt, "Hub")
	click(t, tt, "Local")
	if a.create.HubOpen.Get() || !a.create.LocalOpen.Get() {
		t.Fatal("switching to Local should replace the Hub popover")
	}
	// 1. Pick from Local images.
	if !tt.HasText("nginx:alpine") || !tt.HasText("redis:7") {
		t.Fatalf("local image picker missing images: %v", tt.Texts())
	}
	click(t, tt, "redis:7")
	if a.create.Image.Get() != "redis:7" {
		t.Fatalf("Image after local pick = %q, want redis:7", a.create.Image.Get())
	}

	// 2. Search Docker Hub and pick a result.
	click(t, tt, "Hub")
	a.create.HubQuery.Set("postgres")
	a.searchCreateHub()
	tt.Frame()
	if !tt.HasText("Official postgres") {
		t.Fatalf("hub picker missing search result: %v", tt.Texts())
	}
	click(t, tt, "Select postgres")
	if a.create.Image.Get() != "postgres:latest" {
		t.Fatalf("Image after hub pick = %q, want postgres:latest", a.create.Image.Get())
	}

	// 3. Add structured Env, Port, and Volume rows + verify Raw/Form roundtrip.
	a.create.addEnvRow("POSTGRES_PASSWORD", "secret")
	a.create.addPortRow("5432", "5432", "tcp")
	a.create.addVolumeRow("/tmp/pgdata", "/var/lib/postgresql/data", "rw")
	tt.Frame()

	// Toggle Raw mode for Env and back to Form mode.
	click(t, tt, "Raw")
	if !a.create.EnvRaw.Get() || a.create.Env.Get() != "POSTGRES_PASSWORD=secret" {
		t.Fatalf("Env raw mode failed: raw=%v text=%q", a.create.EnvRaw.Get(), a.create.Env.Get())
	}
	a.create.Env.Set("POSTGRES_PASSWORD=secret\nPOSTGRES_DB=app")
	click(t, tt, "Form")
	if len(a.create.EnvRows.Get()) != 2 {
		t.Fatalf("Env rows after Form toggle = %d, want 2", len(a.create.EnvRows.Get()))
	}

	// Submit and verify ContainerSpec received by engine.
	a.create.Name.Set("pg-test")
	a.createContainer()
	tt.Frame()
	if gotSpec.Image != "postgres:latest" || gotSpec.Name != "pg-test" {
		t.Fatalf("gotSpec image/name = %q/%q", gotSpec.Image, gotSpec.Name)
	}
	if len(gotSpec.Env) != 2 || gotSpec.Env[1] != "POSTGRES_DB=app" {
		t.Fatalf("gotSpec.Env = %v", gotSpec.Env)
	}
	if len(gotSpec.Ports) != 1 || gotSpec.Ports[0].HostPort != 5432 || gotSpec.Ports[0].ContainerPort != 5432 {
		t.Fatalf("gotSpec.Ports = %+v", gotSpec.Ports)
	}
	if len(gotSpec.Volumes) != 1 || gotSpec.Volumes[0] != "/tmp/pgdata:/var/lib/postgresql/data" {
		t.Fatalf("gotSpec.Volumes = %v", gotSpec.Volumes)
	}
}

func TestFullBilingualSwitchingAcrossViewsAndModals(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			return []image.Summary{{ID: "sha256:111", RepoTags: []string{"nginx:latest"}, Size: 1024 * 1024}}, nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) {
			return []volume.Volume{{Name: "pgdata", Driver: "local"}}, nil
		},
		listNetworks: func(context.Context) ([]network.Summary, error) {
			return []network.Summary{{ID: "n1", Name: "app-net", Driver: "bridge", Scope: "local"}}, nil
		},
		diskUsage: func(context.Context) (docker.DiskUsageSummary, error) {
			return docker.DiskUsageSummary{
				Images:     docker.DiskUsageBucket{TotalCount: 1, ActiveCount: 1, TotalSize: 1024},
				BuildCache: docker.DiskUsageBucket{TotalCount: 1, TotalSize: 512},
				BuildCacheItems: []build.CacheRecord{
					{ID: "bc1", Type: "regular", Description: "RUN apk add curl", Size: 512, InUse: true},
				},
			}, nil
		},
		inspect: func(context.Context, string) (container.InspectResponse, error) {
			return sampleInspect(true), nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Switch to Simplified Chinese.
	a.toggleLang()
	tt.Frame()

	// Sidebar + Containers page in Chinese.
	for _, want := range []string{"容器", "Compose", "镜像", "存储卷", "构建缓存", "网络", "系统", "运行容器", "全选", "自动刷新"} {
		if !tt.HasText(want) {
			t.Errorf("ZH containers view missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Images page in Chinese.
	a.navigate(pageImages)
	tt.Frame()
	for _, want := range []string{"拉取镜像", "导入 .tar", "仓库", "标签", "使用中"} {
		if !tt.HasText(want) {
			t.Errorf("ZH images view missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Volumes page in Chinese.
	a.navigate(pageVolumes)
	tt.Frame()
	for _, want := range []string{"创建存储卷", "驱动", "大小"} {
		if !tt.HasText(want) {
			t.Errorf("ZH volumes view missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Builds page in Chinese.
	a.navigate(pageBuilds)
	tt.Frame()
	for _, want := range []string{"构建缓存", "步骤 / 描述"} {
		if !tt.HasText(want) {
			t.Errorf("ZH builds view missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Storage page in Chinese.
	a.navigate(pageStorage)
	tt.Frame()
	for _, want := range []string{"回收空间", "磁盘占用", "资源", "可回收"} {
		if !tt.HasText(want) {
			t.Errorf("ZH storage view missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Container detail tabs in Chinese.
	a.openContainer("c1", "web")
	tt.Frame()
	for _, want := range []string{"概览", "日志", "监控", "终端", "文件", "进程", "变更", "克隆"} {
		if !tt.HasText(want) {
			t.Errorf("ZH detail view missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Run container modal in Chinese.
	a.openCreateForm()
	tt.Frame()
	for _, want := range []string{"运行容器", "本地镜像", "搜索 Hub", "环境变量", "端口映射", "卷挂载（可选）", "创建容器"} {
		if !tt.HasText(want) {
			t.Errorf("ZH create dialog missing %q; texts: %v", want, tt.Texts())
		}
	}
	a.closeCreateForm()

	// Pull / Search modal in Chinese.
	a.openPullDialog()
	tt.Frame()
	for _, want := range []string{"拉取 / 搜索镜像", "拉取", "搜索 Hub"} {
		if !tt.HasText(want) {
			t.Errorf("ZH pull dialog missing %q; texts: %v", want, tt.Texts())
		}
	}
	a.closePullDialog()

	// Quick Jump modal in Chinese.
	a.openCommandPalette()
	tt.Frame()
	for _, want := range []string{"快速跳转", "切换语言"} {
		if !tt.HasText(want) {
			t.Errorf("ZH palette missing %q; texts: %v", want, tt.Texts())
		}
	}
	a.closeCommandPalette()

	// Tray menu in Chinese.
	trayItems := a.buildTrayMenuItems()
	foundShowZH := false
	for _, it := range trayItems {
		if it.Label == "显示 Dockhand" {
			foundShowZH = true
		}
	}
	if !foundShowZH {
		t.Fatalf("ZH tray menu missing '显示 Dockhand'")
	}

	// Toggle back to English and verify clean restoration.
	a.toggleLang()
	a.navigate(pageContainers)
	tt.Frame()
	for _, want := range []string{"Containers", "Run container", "Select all", "Auto-refresh"} {
		if !tt.HasText(want) {
			t.Errorf("EN containers view missing %q after toggle back; texts: %v", want, tt.Texts())
		}
	}
}

func TestCommandPaletteScrollAndKeyboardReveal(t *testing.T) {
	a := New(syncOpts(nil))
	t.Cleanup(a.markClosed)
	var containers []container.Summary
	for i := range 25 {
		name := fmt.Sprintf("scroll-container-%02d", i)
		containers = append(containers, container.Summary{ID: name, Names: []string{"/" + name}, State: container.StateExited})
	}
	a.containers.Set(containers)
	tt := ui.NewTester(a.commandPaletteDialog, 1000, 640)
	a.openCommandPalette()
	tt.Frame()
	items := a.buildPaletteItems("")
	first, last := items[0].Title, items[len(items)-1].Title
	if err := tt.Hover(first); err != nil {
		t.Fatal(err)
	}
	row, ok := tt.Find(first)
	if !ok {
		t.Fatal("missing first result")
	}
	tt.Scroll(row.Center(), 0, 5000)
	tt.Frame()
	if result, ok := tt.Find(last); !ok || result.Y < 0 || result.Y+result.H > 640 {
		t.Fatalf("wheel did not reveal last result: %v", result)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if result, ok := tt.Find(first); !ok || result.Y >= 320 || result.Y < 0 {
		t.Fatalf("keyboard did not reveal first result: %v", result)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if result, ok := tt.Find(last); !ok || result.Y < 0 || result.Y+result.H > 640 {
		t.Fatalf("keyboard wrap did not reveal last result: %v", result)
	}
}
