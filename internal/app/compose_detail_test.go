package app

import (
	"context"
	"io"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

func composeTestContainers() []container.Summary {
	return []container.Summary{
		{
			ID:     "c-api",
			Names:  []string{"/myapp-api-1"},
			Image:  "myapp/api:latest",
			State:  container.StateRunning,
			Status: "Up 2 hours",
			Labels: map[string]string{
				labelComposeProject:    "myapp",
				labelComposeService:    "api",
				labelComposeWorkingDir: "/srv/myapp",
				labelComposeConfigFile: "/srv/myapp/compose.yaml",
			},
			Mounts: []container.MountPoint{
				{Name: "myapp_data", Destination: "/data", RW: true},
			},
			NetworkSettings: &container.NetworkSettingsSummary{
				Networks: map[string]*network.EndpointSettings{
					"myapp_net": {NetworkID: "net-myapp"},
				},
			},
		},
		{
			ID:     "c-db",
			Names:  []string{"/myapp-db-1"},
			Image:  "postgres:16",
			State:  container.StateRunning,
			Status: "Up 2 hours",
			Labels: map[string]string{
				labelComposeProject:    "myapp",
				labelComposeService:    "db",
				labelComposeWorkingDir: "/srv/myapp",
				labelComposeConfigFile: "/srv/myapp/compose.yaml",
			},
			Mounts: []container.MountPoint{
				{Name: "myapp_pg", Destination: "/var/lib/postgresql/data", RW: true},
			},
			NetworkSettings: &container.NetworkSettingsSummary{
				Networks: map[string]*network.EndpointSettings{
					"myapp_net": {NetworkID: "net-myapp"},
				},
			},
		},
		{
			ID:     "c-worker",
			Names:  []string{"/myapp-worker-1"},
			Image:  "myapp/worker:latest",
			State:  container.StateExited,
			Status: "Exited (0) 5 minutes ago",
			Labels: map[string]string{
				labelComposeProject:    "myapp",
				labelComposeService:    "worker",
				labelComposeWorkingDir: "/srv/myapp",
				labelComposeConfigFile: "/srv/myapp/compose.yaml",
			},
		},
		{
			ID:     "c-solo",
			Names:  []string{"/standalone-nginx"},
			Image:  "nginx:alpine",
			State:  container.StateRunning,
			Status: "Up 10 minutes",
		},
	}
}

func TestComposeDetailOverviewLogsAndShellServiceSwitch(t *testing.T) {
	hasTerminal := terminal.Load() == nil

	var mu sync.Mutex
	var execIDs []string
	sessions := map[string]*testSession{}

	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return composeTestContainers(), nil },
		inspect: func(_ context.Context, id string) (container.InspectResponse, error) {
			ins := sampleInspect(true)
			ins.ID = id
			ins.Name = "/myapp-api-1"
			ins.Config.Labels = map[string]string{labelComposeProject: "myapp", labelComposeService: "api"}
			return ins, nil
		},
		logs: func(_ context.Context, id string, _ docker.LogOptions) (io.ReadCloser, error) {
			switch id {
			case "c-api":
				return io.NopCloser(strings.NewReader("2026-01-01T00:00:02Z api server started\n")), nil
			case "c-db":
				return io.NopCloser(strings.NewReader("2026-01-01T00:00:01Z db ready for connections\n")), nil
			default:
				return io.NopCloser(strings.NewReader("")), nil
			}
		},
		interactive: func(_ context.Context, id string, _ []string) (docker.ExecSession, error) {
			sess := newTestSession()
			mu.Lock()
			execIDs = append(execIDs, id)
			sessions[id] = sess
			mu.Unlock()
			return sess, nil
		},
	}

	a, tt, p := newDetailApp(t, engine)
	t.Cleanup(a.WaitForTerminals)
	a.RefreshContainers()
	p.until(t, "containers loaded", func() bool { return a.containersState.Get() == LoadLoaded })
	tt.Frame()

	// Navigate to Compose and open myapp detail page.
	click(t, tt, "Compose")
	p.until(t, "compose loaded", func() bool { return a.containersState.Get() == LoadLoaded })
	tt.Frame()
	click(t, tt, "Open Compose myapp")
	tt.Frame()
	if a.Page() != pageComposeDetail || a.composeDetail.Project.Get() != "myapp" {
		t.Fatalf("expected compose detail for myapp, got page=%s proj=%q", a.Page(), a.composeDetail.Project.Get())
	}

	// Overview tab displays metadata, networks, volumes, and services.
	for _, want := range []string{"/srv/myapp", "/srv/myapp/compose.yaml", "myapp_net", "myapp_data", "myapp-api-1", "myapp-db-1", "myapp-worker-1"} {
		if !tt.HasText(want) {
			t.Fatalf("compose overview missing %q in %v", want, tt.Texts())
		}
	}

	// Jump to container detail and back via Compose badge.
	click(t, tt, "Open myapp-api-1")
	p.until(t, "inspect loaded", func() bool { return a.detail.InspectState.Get() == LoadLoaded })
	tt.Frame()
	if a.Page() != pageDetail {
		t.Fatalf("expected pageDetail, got %s", a.Page())
	}
	click(t, tt, "Compose: myapp")
	tt.Frame()
	if a.Page() != pageComposeDetail {
		t.Fatalf("clicking Compose badge should return to pageComposeDetail, got %s", a.Page())
	}

	// Switch to Logs tab and switch between services.
	click(t, tt, "Logs")
	p.until(t, "compose logs loaded", func() bool { return a.composeLogs.State.Get() == LoadLoaded })
	tt.Frame()
	if !tt.HasText("[api]") || !tt.HasText("[db]") {
		t.Fatalf("expected both [api] and [db] logs, got %v", tt.Texts())
	}
	a.composeDetail.LogService.Set("api")
	tt.Frame()
	if !tt.HasText("[api]") || tt.HasText("[db]") {
		t.Fatalf("service filter 'api' should show only [api], got %v", tt.Texts())
	}
	a.composeDetail.LogService.Set(logLevelAll)
	tt.Frame()
	if !tt.HasText("[api]") || !tt.HasText("[db]") {
		t.Fatalf("clearing service filter should show both services, got %v", tt.Texts())
	}

	// Switch to Shell tab: defaults to running service c-api, then switches to c-db, then stopped c-worker.
	if hasTerminal {
		click(t, tt, "Shell")
		p.until(t, "compose shell started", func() bool { return a.composeDetail.shell.term.Get() != nil })
		tt.Frame()
		mu.Lock()
		gotFirst := append([]string(nil), execIDs...)
		mu.Unlock()
		if len(gotFirst) != 1 || gotFirst[0] != "c-api" {
			t.Fatalf("initial compose shell targets = %v, want [c-api]", gotFirst)
		}

		// Switch shell to service db (c-db).
		a.selectComposeShellTarget("c-db")
		p.until(t, "compose shell switched to db", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(execIDs) == 2 && a.composeDetail.shell.term.Get() != nil
		})
		tt.Frame()
		mu.Lock()
		gotSecond := append([]string(nil), execIDs...)
		mu.Unlock()
		if len(gotSecond) != 2 || gotSecond[1] != "c-db" {
			t.Fatalf("switched compose shell targets = %v, want [c-api c-db]", gotSecond)
		}

		// Switch shell to stopped service worker (c-worker) -> no exec, shows start hint.
		a.selectComposeShellTarget("c-worker")
		tt.Frame()
		if a.composeDetail.shell.term.Get() != nil {
			t.Fatalf("stopped service should not keep a live terminal")
		}
		if !tt.HasText("Start this service to open an interactive shell.") {
			t.Fatalf("expected stopped service shell prompt, got %v", tt.Texts())
		}
		mu.Lock()
		execCount := len(execIDs)
		mu.Unlock()
		if execCount != 2 {
			t.Fatalf("stopped service should not start exec, got %d exec calls", execCount)
		}
	}

	// Chinese labels render cleanly on Compose detail.
	a.lang.Set(langZH)
	tt.Frame()
	for _, zh := range []string{"概览", "日志", "终端"} {
		if !tt.HasText(zh) {
			t.Fatalf("expected Chinese tab %q on compose detail, got %v", zh, tt.Texts())
		}
	}

	// Escape returns to Compose list.
	a.escapeBack()
	tt.Frame()
	if a.Page() != pageCompose {
		t.Fatalf("escapeBack should return to pageCompose, got %s", a.Page())
	}
}

func TestContainersComposeBadgeAndHideToggle(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return composeTestContainers(), nil },
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// By default, Compose containers and their Compose badge are shown.
	if !tt.HasText("myapp-api-1") || !tt.HasText("standalone-nginx") {
		t.Fatalf("expected both compose and standalone containers: %v", tt.Texts())
	}
	if _, ok := tt.Find("Compose: myapp"); !ok {
		t.Fatalf("expected clickable Compose badge in containers table")
	}

	// Toggling Hide Compose hides Compose containers while keeping standalone ones.
	click(t, tt, "Hide Compose")
	if !a.hideComposeContainers.Get() {
		t.Fatalf("expected hideComposeContainers=true after toggle")
	}
	if tt.HasText("myapp-api-1") || !tt.HasText("standalone-nginx") {
		t.Fatalf("expected compose containers hidden and standalone visible: %v", tt.Texts())
	}

	// Turning it off restores Compose containers, and clicking the badge opens Compose detail.
	click(t, tt, "Hide Compose")
	if !tt.HasText("myapp-api-1") {
		t.Fatalf("expected compose containers restored: %v", tt.Texts())
	}
	click(t, tt, "Compose: myapp")
	if a.Page() != pageComposeDetail || a.composeDetail.Project.Get() != "myapp" {
		t.Fatalf("clicking container Compose badge should open Compose detail, got page=%s proj=%q", a.Page(), a.composeDetail.Project.Get())
	}
}

func TestListTableActionButtonsIconOnlyWithTooltips(t *testing.T) {
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return viewTestContainers(), nil },
		listImages: func(context.Context, bool) ([]image.Summary, error) {
			return []image.Summary{{ID: "sha256:1111", RepoTags: []string{"nginx:latest"}, Size: 2048}}, nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) {
			return []volume.Volume{{Name: "pgdata", Driver: "local"}}, nil
		},
		listNetworks: func(context.Context) ([]network.Summary, error) {
			return []network.Summary{{ID: "net-1", Name: "app-net", Driver: "bridge", Scope: "local"}}, nil
		},
	}
	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Containers table: icon-only Stop/Restart/Start/Remove (compact square icon buttons).
	for _, label := range []string{"Stop", "Restart", "Start", "Remove"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("containers table missing icon action %q", label)
		}
		if r.W > 32 {
			t.Fatalf("containers table action %q should be icon-only, got width %.1f", label, r.W)
		}
	}

	// Images table: icon-only Run/Remove.
	click(t, tt, "Images")
	for _, label := range []string{"Run", "Remove"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("images table missing icon action %q", label)
		}
		if r.W > 32 {
			t.Fatalf("images table action %q should be icon-only, got width %.1f", label, r.W)
		}
	}

	// Volumes table: icon-only Remove.
	click(t, tt, "Volumes")
	if r, ok := tt.Find("Remove"); !ok {
		t.Fatalf("volumes table missing icon action Remove")
	} else if r.W > 32 {
		t.Fatalf("volumes table Remove should be icon-only, got width %.1f", r.W)
	}

	// Networks table: icon-only Remove.
	click(t, tt, "Networks")
	if r, ok := tt.Find("Remove"); !ok {
		t.Fatalf("networks table missing icon action Remove")
	} else if r.W > 32 {
		t.Fatalf("networks table Remove should be icon-only, got width %.1f", r.W)
	}
}

func TestNetworkAndVolumeDetailRedesignedCards(t *testing.T) {
	subnet := netip.MustParsePrefix("172.28.100.0/24")
	gw := netip.MustParseAddr("172.28.100.1")
	epIP := netip.MustParsePrefix("172.28.100.2/24")

	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		list: func(context.Context, bool) ([]container.Summary, error) { return composeTestContainers(), nil },
		inspectNet: func(context.Context, string) (network.Inspect, error) {
			return network.Inspect{
				Network: network.Network{
					ID:         "net-myapp",
					Name:       "myapp_net",
					Driver:     "bridge",
					Scope:      "local",
					Created:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
					Attachable: true,
					IPAM: network.IPAM{
						Config: []network.IPAMConfig{{Subnet: subnet, Gateway: gw}},
					},
					Options: map[string]string{"com.docker.network.bridge.enable_icc": "true"},
					Labels: map[string]string{
						labelComposeProject:              "myapp",
						"com.docker.compose.network":     "myapp_net",
						"com.docker.compose.config-hash": "79fc0d761aa1",
					},
				},
				Containers: map[string]network.EndpointResource{
					"c-api": {Name: "myapp-api-1", IPv4Address: epIP},
				},
			}, nil
		},
	}

	a := New(syncOpts(engine))
	tt := ui.NewTester(a.view, 1160, 740)
	t.Cleanup(a.markClosed)
	a.RefreshContainers()
	tt.Frame()

	// Network detail shows grouped cards, aligned IPv4/MAC columns, Options, full Labels, and icon-only Disconnect.
	a.openNetwork("net-myapp", "myapp_net")
	tt.Frame()
	for _, want := range []string{"172.28.100.0/24", "172.28.100.1", "IPv4", "MAC", "172.28.100.2/24", "com.docker.compose.network", "com.docker.network.bridge.enable_icc", "Compose: myapp"} {
		if !tt.HasText(want) {
			t.Fatalf("network detail missing %q in %v", want, tt.Texts())
		}
	}
	if r, ok := tt.Find("Disconnect"); !ok {
		t.Fatalf("network detail missing Disconnect icon button")
	} else if r.W > 32 {
		t.Fatalf("network detail Disconnect button should be icon-only, got width %.1f", r.W)
	}

	// Volume detail shows grouped cards, Used by mount table, Options, full Labels, and Compose badge.
	a.openVolume(volume.Volume{
		Name:       "myapp_data",
		Driver:     "local",
		Scope:      "local",
		Mountpoint: "/var/lib/docker/volumes/myapp_data/_data",
		Options:    map[string]string{"type": "tmpfs"},
		Labels: map[string]string{
			labelComposeProject:           "myapp",
			"com.docker.volume.anonymous": "",
		},
	})
	tt.Frame()
	for _, want := range []string{"myapp_data", "/var/lib/docker/volumes/myapp_data/_data", "myapp-api-1", "/data", "Read-write", "com.docker.volume.anonymous", "tmpfs", "Compose: myapp"} {
		if !tt.HasText(want) {
			t.Fatalf("volume detail missing %q in %v", want, tt.Texts())
		}
	}
}
