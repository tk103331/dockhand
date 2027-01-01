package app

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	dockerspec "github.com/moby/docker-image-spec/specs-go/v1"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"dockhand/internal/docker"
)

func TestComposeProjectsGroupAndUnitActions(t *testing.T) {
	var stopped []string
	var started []string
	var removed []string
	containers := []container.Summary{
		{
			ID:     "cmp1",
			Names:  []string{"/shop-web-1"},
			Image:  "nginx:latest",
			State:  container.StateRunning,
			Status: "Up 1 hour",
			Labels: map[string]string{
				labelComposeProject:    "shop",
				labelComposeService:    "web",
				labelComposeWorkingDir: "/srv/shop",
			},
		},
		{
			ID:     "cmp2",
			Names:  []string{"/shop-db-1"},
			Image:  "postgres:16",
			State:  container.StateExited,
			Status: "Exited (0)",
			Labels: map[string]string{
				labelComposeProject: "shop",
				labelComposeService: "db",
			},
		},
		{
			ID:     "standalone",
			Names:  []string{"/solo"},
			Image:  "alpine:latest",
			State:  container.StateRunning,
			Status: "Up 10m",
		},
	}
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return containers, nil },
		start: func(_ context.Context, id string) error {
			started = append(started, id)
			return nil
		},
		stop: func(_ context.Context, id string, _ *int) error {
			stopped = append(stopped, id)
			return nil
		},
		remove: func(_ context.Context, id string, _ docker.RemoveOptions) error {
			removed = append(removed, id)
			return nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.navigate(pageCompose)
	tt.Frame()

	for _, want := range []string{"Compose", "1 project", "shop", "1/2 running", "/srv/shop", "shop-web-1", "shop-db-1"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts: %v", want, tt.Texts())
		}
	}
	if tt.HasText("solo") {
		t.Fatal("standalone container should not appear in Compose view")
	}

	// Start all starts only the stopped member.
	a.composeAction("shop", actionStart)
	tt.Frame()
	if len(started) != 1 || started[0] != "cmp2" {
		t.Fatalf("started = %v, want [cmp2]", started)
	}

	// Stop all stops only the running member.
	a.composeAction("shop", actionStop)
	tt.Frame()
	if len(stopped) != 1 || stopped[0] != "cmp1" {
		t.Fatalf("stopped = %v, want [cmp1]", stopped)
	}

	// Remove project asks for confirmation and removes all members.
	a.askRemoveComposeProject(composeProjectsOf(containers)[0])
	tt.Frame()
	if !tt.HasText(`Remove Compose project "shop"?`) {
		t.Fatalf("missing remove confirm: %v", tt.Texts())
	}
	click(t, tt, "Remove")
	if len(removed) != 2 {
		t.Fatalf("removed = %v, want 2 containers", removed)
	}
}

func TestContainerStateFilterPrunePauseAndRename(t *testing.T) {
	var pausedID, unpausedID, renamedID, renamedTo string
	pruned := 0
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		pause: func(_ context.Context, id string) error {
			pausedID = id
			return nil
		},
		unpause: func(_ context.Context, id string) error {
			unpausedID = id
			return nil
		},
		rename: func(_ context.Context, id, newName string) error {
			renamedID, renamedTo = id, newName
			return nil
		},
		pruneCtrs: func(context.Context) (docker.PruneResult, error) {
			pruned++
			return docker.PruneResult{Deleted: 1, Reclaimed: 1024}, nil
		},
	}

	a, tt := newContainersApp(t, engine)
	a.RefreshContainers()
	tt.Frame()

	// State filter: Running shows only web; Stopped shows only db.
	a.containerStateFilter.Set(containerFilterRunning)
	tt.Frame()
	if !tt.HasText("web") || tt.HasText("postgres:16") || !tt.HasText("1 of 2 containers") {
		t.Fatalf("running filter texts: %v", tt.Texts())
	}
	a.containerStateFilter.Set(containerFilterStopped)
	tt.Frame()
	if !tt.HasText("db") || tt.HasText("nginx:latest") {
		t.Fatalf("stopped filter texts: %v", tt.Texts())
	}
	a.containerStateFilter.Set(containerFilterAll)
	tt.Frame()

	// Prune stopped containers asks confirmation.
	click(t, tt, "Prune")
	if !tt.HasText("Prune stopped containers?") {
		t.Fatalf("missing prune confirm: %v", tt.Texts())
	}
	click(t, tt, "Prune")
	if pruned != 1 || !strings.Contains(a.notice.Get().text, "Pruned 1 container, reclaimed 1.0 kB.") {
		t.Fatalf("prune = %d notice=%+v", pruned, a.notice.Get())
	}

	// Pause & Unpause actions work cleanly.
	a.containerAction("c1", actionPause)
	a.containerAction("c1", actionUnpause)
	if pausedID != "c1" || unpausedID != "c1" {
		t.Fatalf("pause=%q unpause=%q", pausedID, unpausedID)
	}

	// Rename modal submits to engine.
	a.openRenameForm("c1", "web")
	tt.Frame()
	a.rename.NewName.Set("web-v2")
	a.renameContainer()
	tt.Frame()
	if renamedID != "c1" || renamedTo != "web-v2" {
		t.Fatalf("rename(%q, %q)", renamedID, renamedTo)
	}
}

func TestDetailLogsFilteringAndFilesBrowser(t *testing.T) {
	tarFile := func(name, content string) io.ReadCloser {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0644, Size: int64(len(content))})
		_, _ = tw.Write([]byte(content))
		_ = tw.Close()
		return io.NopCloser(bytes.NewReader(buf.Bytes()))
	}

	var gotTimestamps bool
	engine := detailEngine(func(_ context.Context, _ string, opts docker.LogOptions) (io.ReadCloser, error) {
		gotTimestamps = opts.Timestamps
		return io.NopCloser(strings.NewReader("INFO server started\nWARN slow query\nERROR disk full\n")), nil
	})
	engine.exec = func(_ context.Context, _ string, cmd []string, _ bool) (docker.ExecResult, error) {
		dir := cmd[len(cmd)-1]
		if dir == "/etc" {
			return docker.ExecResult{ExitCode: 0, Output: "-|regular file|12|1700000000|hosts\n"}, nil
		}
		return docker.ExecResult{ExitCode: 0, Output: "-|directory|4096|1700000000|etc\n-|regular file|11|1700000000|README.txt\n"}, nil
	}
	engine.copyFromCtr = func(_ context.Context, _, filePath string) (io.ReadCloser, error) {
		if filePath == "/README.txt" {
			return tarFile("README.txt", "hello world"), nil
		}
		return tarFile("bin.dat", "\x00\x01\x02\xff"), nil
	}

	a, tt, p := newDetailApp(t, engine)
	openDetail(t, a, tt, p)

	// Overview shows full env vars (A=1) and Copy ID button.
	for _, want := range []string{"Environment variables", "A", "Copy ID"} {
		if !tt.HasText(want) {
			t.Errorf("overview missing %q; texts: %v", want, tt.Texts())
		}
	}

	// Logs tab filtering by level and substring + clear + timestamps.
	openLogs(t, a, tt, p)
	a.detail.LogsLevel.Set(logLevelError)
	tt.Frame()
	if !tt.HasText("ERROR disk full") || tt.HasText("INFO server started") || !tt.HasText("1 of 3 lines") {
		t.Fatalf("level filter failed: %v", tt.Texts())
	}
	a.detail.LogsLevel.Set(logLevelAll)
	a.detail.LogsFilter.Set("slow")
	tt.Frame()
	if !tt.HasText("WARN slow query") || tt.HasText("ERROR disk full") {
		t.Fatalf("text filter failed: %v", tt.Texts())
	}
	a.detail.LogsFilter.Set("")
	a.detail.LogsTimestamps.Set(true)
	a.loadLogs()
	p.until(t, "timestamps logs", func() bool { return a.detail.LogsState.Get() == LoadLoaded })
	if !gotTimestamps {
		t.Fatal("Timestamps option was not forwarded to Engine.Logs")
	}
	a.clearLogs()
	tt.Frame()
	if len(a.detail.Logs.Get()) != 0 {
		t.Fatalf("clearLogs did not empty logs: %d", len(a.detail.Logs.Get()))
	}

	// Files tab: lists root, previews README.txt, navigates to /etc, handles binary.
	click(t, tt, "Files")
	p.until(t, "files loaded", func() bool { return a.detail.files.State.Get() == LoadLoaded })
	tt.Frame()
	if !tt.HasText("etc/") || !tt.HasText("README.txt") {
		t.Fatalf("files listing missing entries: %v", tt.Texts())
	}
	a.previewFile("/README.txt")
	p.until(t, "preview loaded", func() bool { return a.detail.files.PreviewLoad.Get() == LoadLoaded })
	tt.Frame()
	if !tt.HasText("hello world") {
		t.Fatalf("file preview missing content: %v", tt.Texts())
	}
	a.previewFile("/bin.dat")
	p.until(t, "binary preview loaded", func() bool { return a.detail.files.PreviewLoad.Get() == LoadLoaded })
	if !strings.Contains(a.detail.files.PreviewNote.Get(), "Binary file") {
		t.Fatalf("expected binary note, got %q", a.detail.files.PreviewNote.Get())
	}
	a.loadFiles("/etc")
	p.until(t, "/etc loaded", func() bool { return a.detail.files.State.Get() == LoadLoaded && a.detail.files.Path.Get() == "/etc" })
	tt.Frame()
	if !tt.HasText("hosts") {
		t.Fatalf("/etc missing hosts: %v", tt.Texts())
	}
}

func TestImageVolumeNetworkDetailsAndCreation(t *testing.T) {
	var createdVolName, createdNetName, removedNetID string
	var prunedVols, prunedNets int
	engine := &fakeEngine{
		host:       "unix:///var/run/docker.sock",
		list:       func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
		imageInspect: func(_ context.Context, _ string) (image.InspectResponse, error) {
			return image.InspectResponse{
				ID:           "sha256:1111111111111111111111111111111111111111111111111111111111111111",
				RepoTags:     []string{"nginx:latest"},
				Os:           "linux",
				Architecture: "arm64",
				Size:         2048,
				Created:      "2026-01-02T03:04:05Z",
				Config: &dockerspec.DockerOCIImageConfig{
					ImageConfig: ocispec.ImageConfig{
						Cmd:    []string{"nginx", "-g", "daemon off;"},
						Env:    []string{"NGINX_VERSION=1.27"},
						Labels: map[string]string{"maintainer": "ops"},
					},
				},
			}, nil
		},
		imageHistory: func(_ context.Context, _ string) ([]image.HistoryResponseItem, error) {
			return []image.HistoryResponseItem{
				{ID: "sha256:1111", Created: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC).Unix(), CreatedBy: "/bin/sh -c #(nop) CMD [\"nginx\"]", Size: 1024},
			}, nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) { return sampleVolumes(), nil },
		createVolume: func(_ context.Context, name, driver string) (volume.Volume, error) {
			createdVolName = name
			return volume.Volume{Name: name, Driver: driver}, nil
		},
		pruneVolumes: func(context.Context) (docker.PruneResult, error) {
			prunedVols++
			return docker.PruneResult{Deleted: 1, Reclaimed: 4096}, nil
		},
		listNetworks: func(context.Context) ([]network.Summary, error) {
			nets := sampleNetworks()
			nets = append(nets, network.Summary{Network: network.Network{Name: "appnet", ID: "n3cccccccccccc", Driver: "bridge", Scope: "local"}})
			return nets, nil
		},
		inspectNet: func(_ context.Context, _ string) (network.Inspect, error) {
			return network.Inspect{
				Network: network.Network{
					Name:   "appnet",
					ID:     "n3cccccccccccc",
					Driver: "bridge",
					Scope:  "local",
					IPAM: network.IPAM{
						Config: []network.IPAMConfig{{
							Subnet:  netip.MustParsePrefix("172.20.0.0/16"),
							Gateway: netip.MustParseAddr("172.20.0.1"),
						}},
					},
				},
				Containers: map[string]network.EndpointResource{
					"c1": {Name: "web", IPv4Address: netip.MustParsePrefix("172.20.0.2/16")},
				},
			}, nil
		},
		createNet: func(_ context.Context, spec docker.NetworkCreateSpec) (string, error) {
			createdNetName = spec.Name
			return "n4", nil
		},
		removeNet: func(_ context.Context, id string) error {
			removedNetID = id
			return nil
		},
		pruneNets: func(context.Context) (docker.PruneResult, error) {
			prunedNets++
			return docker.PruneResult{Deleted: 2}, nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1040, 720)
	a.RefreshContainers()

	// Image detail + Layers tab + Run pre-fill.
	a.navigate(pageImages)
	tt.Frame()
	a.openImage(imageRowsOf(sampleImages())[0])
	tt.Frame()
	for _, want := range []string{"nginx:latest", "linux/arm64", "NGINX_VERSION", "web"} {
		if !tt.HasText(want) {
			t.Errorf("image detail missing %q; texts: %v", want, tt.Texts())
		}
	}
	click(t, tt, "Layers")
	if !tt.HasText(`CMD ["nginx"]`) {
		t.Fatalf("layers tab missing cleaned command: %v", tt.Texts())
	}
	a.openCreateFormWithImage("nginx:latest")
	if !a.create.Open.Get() || a.create.Image.Get() != "nginx:latest" {
		t.Fatalf("openCreateFormWithImage failed: open=%v image=%q", a.create.Open.Get(), a.create.Image.Get())
	}
	a.closeCreateForm()

	// Volume create, prune, detail.
	a.navigate(pageVolumes)
	tt.Frame()
	a.openVolumeCreateForm()
	a.volCreate.Name.Set("appdata")
	a.createVolume()
	if createdVolName != "appdata" {
		t.Fatalf("createdVolName = %q", createdVolName)
	}
	a.pruneVolumes()
	if prunedVols != 1 {
		t.Fatalf("prunedVols = %d", prunedVols)
	}
	a.openVolume(sampleVolumes()[0])
	tt.Frame()
	if !tt.HasText("/var/lib/docker/volumes/pgdata/_data") {
		t.Fatalf("volume detail missing mountpoint: %v", tt.Texts())
	}

	// Network filter, create, remove, prune, detail.
	a.navigate(pageNetworks)
	tt.Frame()
	a.networkFilter.Set("appnet")
	tt.Frame()
	if !tt.HasText("1 of 3 networks") || !tt.HasText("appnet") || tt.HasText("host") {
		t.Fatalf("network filter failed: %v", tt.Texts())
	}
	a.networkFilter.Set("")
	a.openNetworkCreateForm()
	a.netCreate.Name.Set("backend")
	a.createNetwork()
	if createdNetName != "backend" {
		t.Fatalf("createdNetName = %q", createdNetName)
	}
	a.removeNetwork("n3cccccccccccc", "appnet")
	if removedNetID != "n3cccccccccccc" {
		t.Fatalf("removedNetID = %q", removedNetID)
	}
	a.pruneNetworks()
	if prunedNets != 1 {
		t.Fatalf("prunedNets = %d", prunedNets)
	}
	a.openNetwork("n3cccccccccccc", "appnet")
	tt.Frame()
	for _, want := range []string{"172.20.0.0/16", "172.20.0.1", "172.20.0.2/16", "web"} {
		if !tt.HasText(want) {
			t.Errorf("network detail missing %q; texts: %v", want, tt.Texts())
		}
	}
}

func TestStorageViewAndThemeToggle(t *testing.T) {
	var pruneOrder []string
	engine := &fakeEngine{
		host: "unix:///Users/ada/.kiri/run/docker.sock",
		info: func(context.Context) (system.Info, error) {
			return system.Info{
				ServerVersion:     "29.8.2",
				OperatingSystem:   "Kiri Linux",
				KernelVersion:     "6.18.0",
				Architecture:      "aarch64",
				NCPU:              8,
				MemTotal:          8 * 1024 * 1024 * 1024,
				Driver:            "overlay2",
				DockerRootDir:     "/var/lib/docker",
				DriverStatus:      [][2]string{{"Backing Filesystem", "extfs"}},
				DefaultRuntime:    "runc",
				CgroupDriver:      "cgroupfs",
				LoggingDriver:     "json-file",
				Plugins:           system.PluginsInfo{Network: []string{"bridge", "host"}},
				SecurityOptions:   []string{"name=seccomp,profile=builtin"},
				Warnings:          []string{"Test daemon warning"},
				Containers:        3,
				ContainersRunning: 2,
				ContainersStopped: 1,
			}, nil
		},
		diskUsage: func(context.Context) (docker.DiskUsageSummary, error) {
			return docker.DiskUsageSummary{
				Images:     docker.DiskUsageBucket{TotalCount: 4, ActiveCount: 2, TotalSize: 2048, Reclaimable: 1024},
				Containers: docker.DiskUsageBucket{TotalCount: 3, ActiveCount: 2, TotalSize: 512, Reclaimable: 256},
				Volumes:    docker.DiskUsageBucket{TotalCount: 1, ActiveCount: 1, TotalSize: 1024, Reclaimable: 0},
				BuildCache: docker.DiskUsageBucket{TotalCount: 2, ActiveCount: 0, TotalSize: 4096, Reclaimable: 4096},
			}, nil
		},
		pruneBuild: func(context.Context) (docker.PruneResult, error) {
			pruneOrder = append(pruneOrder, "build")
			return docker.PruneResult{Deleted: 2, Reclaimed: 4096}, nil
		},
		pruneCtrs: func(context.Context) (docker.PruneResult, error) {
			pruneOrder = append(pruneOrder, "containers")
			return docker.PruneResult{Deleted: 1, Reclaimed: 256}, nil
		},
		pruneImages: func(context.Context) (docker.PruneResult, error) {
			pruneOrder = append(pruneOrder, "images")
			return docker.PruneResult{Deleted: 1, Reclaimed: 1024}, nil
		},
		pruneNets: func(context.Context) (docker.PruneResult, error) {
			pruneOrder = append(pruneOrder, "networks")
			return docker.PruneResult{Deleted: 1}, nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 980)
	a.navigate(pageStorage)
	tt.Frame()

	for _, want := range []string{"System", "Disk usage", "Docker daemon", "Kiri Linux", "overlay2", "Build cache", "Test daemon warning"} {
		if !tt.HasText(want) {
			t.Errorf("storage overview missing %q; texts: %v", want, tt.Texts())
		}
	}
	if tt.HasText("/var/lib/docker") || tt.HasText("json-file") {
		t.Fatal("Docker details should start collapsed")
	}
	for _, tc := range []struct {
		section string
		values  []string
	}{
		{"Host environment", []string{"6.18.0"}},
		{"Docker storage", []string{"/var/lib/docker", "extfs"}},
		{"Container runtime", []string{"runc", "cgroupfs", "json-file"}},
		{"Docker plugins", []string{"bridge, host"}},
		{"Network and security", []string{"name=seccomp,profile=builtin"}},
	} {
		click(t, tt, tc.section)
		for _, value := range tc.values {
			if !tt.HasText(value) {
				t.Errorf("%s missing %q", tc.section, value)
			}
		}
	}
	if tt.HasText("json-file") {
		t.Fatal("opening another section should collapse runtime details")
	}

	click(t, tt, "Reclaim space")
	if !tt.HasText("Reclaim unused Docker storage?") {
		t.Fatalf("missing reclaim confirmation: %v", tt.Texts())
	}
	click(t, tt, "Reclaim")
	if strings.Join(pruneOrder, ",") != "build,containers,images,networks" {
		t.Fatalf("prune order = %v", pruneOrder)
	}
	if !strings.Contains(a.notice.Get().text, "Reclaimed 5.2 kB") {
		t.Fatalf("notice = %+v", a.notice.Get())
	}

	// Theme toggle cycles System -> Light -> Dark -> System.
	if a.themeSource.Get() != mygo.ThemeSystem {
		t.Fatalf("initial theme = %q", a.themeSource.Get())
	}
	a.cycleTheme()
	if a.themeSource.Get() != mygo.ThemeLight {
		t.Fatalf("after 1st cycle = %q", a.themeSource.Get())
	}
	a.cycleTheme()
	if a.themeSource.Get() != mygo.ThemeDark {
		t.Fatalf("after 2nd cycle = %q", a.themeSource.Get())
	}
	a.cycleTheme()
	if a.themeSource.Get() != mygo.ThemeSystem {
		t.Fatalf("after 3rd cycle = %q", a.themeSource.Get())
	}
}

func TestRunContainerVolumesWorkdirRestartPolicy(t *testing.T) {
	var gotSpec docker.ContainerSpec
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		create: func(_ context.Context, spec docker.ContainerSpec) (docker.ContainerCreateResult, error) {
			gotSpec = spec
			return docker.ContainerCreateResult{ID: "new-ctr"}, nil
		},
	}
	a := New(syncOpts(engine))
	a.openCreateForm()
	a.create.Image.Set("alpine:latest")
	a.create.WorkingDir.Set("/app")
	a.create.Volumes.Set("/host/data:/data:ro\npgvol:/var/lib/pg")
	a.create.RestartPolicy.Set("unless-stopped")
	a.createContainer()

	if gotSpec.WorkingDir != "/app" || gotSpec.RestartPolicy != "unless-stopped" {
		t.Fatalf("spec = %+v", gotSpec)
	}
	if len(gotSpec.Volumes) != 2 || gotSpec.Volumes[0] != "/host/data:/data:ro" || gotSpec.Volumes[1] != "pgvol:/var/lib/pg" {
		t.Fatalf("volumes = %v", gotSpec.Volumes)
	}
}
