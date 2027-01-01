package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

func TestContainerUpdateLimitsModal(t *testing.T) {
	var gotID string
	var gotSpec docker.ContainerUpdateSpec
	engine := &fakeEngine{
		host: "unix:///var/run/docker.sock",
		ctrUpdate: func(_ context.Context, id string, spec docker.ContainerUpdateSpec) error {
			gotID, gotSpec = id, spec
			return nil
		},
	}

	a := New(syncOpts(engine))
	ins := sampleInspect(true)
	ins.HostConfig = &container.HostConfig{
		Resources:     container.Resources{Memory: 256 * 1024 * 1024, NanoCPUs: 1_000_000_000},
		RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyAlways},
	}
	a.openUpdateForm(ins)
	if a.update.MemoryMB.Get() != "256" || a.update.CPUs.Get() != "1" || a.update.RestartPolicy.Get() != "always" {
		t.Fatalf("prefill failed: mem=%q cpu=%q rp=%q", a.update.MemoryMB.Get(), a.update.CPUs.Get(), a.update.RestartPolicy.Get())
	}

	// Invalid memory rejected inline.
	a.update.MemoryMB.Set("-5")
	a.updateContainerLimits()
	if !strings.Contains(a.update.Err.Get(), "positive integer") || gotID != "" {
		t.Fatalf("expected validation error, err=%q gotID=%q", a.update.Err.Get(), gotID)
	}

	// Valid limits submitted to engine.
	a.update.MemoryMB.Set("512")
	a.update.CPUs.Set("1.5")
	a.update.RestartPolicy.Set("unless-stopped")
	a.updateContainerLimits()
	if gotID != ins.ID || gotSpec.MemoryBytes != 512*1024*1024 || gotSpec.NanoCPUs != 1_500_000_000 || gotSpec.RestartPolicy != "unless-stopped" {
		t.Fatalf("update = (%q, %+v)", gotID, gotSpec)
	}
	if a.update.Open.Get() || a.notice.Get().text != "Updated container limits." {
		t.Fatalf("after update: open=%v notice=%+v", a.update.Open.Get(), a.notice.Get())
	}
}

func TestTableSortingAcrossResources(t *testing.T) {
	a := New(syncOpts(&fakeEngine{}))

	// Containers sort by name asc/desc.
	ctrs := viewTestContainers() // web, db
	a.containerSort.Set(ui.SortOrder{Column: "name", Descending: false})
	asc := a.sortedContainers(ctrs)
	if displayContainerName(asc[0]) != "db" || displayContainerName(asc[1]) != "web" {
		t.Fatalf("containers asc = %v, %v", displayContainerName(asc[0]), displayContainerName(asc[1]))
	}
	a.containerSort.Set(ui.SortOrder{Column: "name", Descending: true})
	desc := a.sortedContainers(ctrs)
	if displayContainerName(desc[0]) != "web" {
		t.Fatalf("containers desc = %v", displayContainerName(desc[0]))
	}

	// Images sort by size asc/desc.
	imgs := imageRowsOf(sampleImages())
	a.imageSort.Set(ui.SortOrder{Column: "size", Descending: false})
	imgAsc := a.sortedImageRows(imgs)
	if imgAsc[0].img.Size != 1024 {
		t.Fatalf("images asc first size = %d, want 1024", imgAsc[0].img.Size)
	}
	a.imageSort.Set(ui.SortOrder{Column: "size", Descending: true})
	imgDesc := a.sortedImageRows(imgs)
	if imgDesc[0].img.Size != 2048 {
		t.Fatalf("images desc first size = %d, want 2048", imgDesc[0].img.Size)
	}

	// Volumes sort by name asc/desc.
	vols := sampleVolumes() // pgdata, cache
	a.volumeSort.Set(ui.SortOrder{Column: "name", Descending: false})
	volAsc := a.sortedVolumes(vols)
	if volAsc[0].Name != "cache" {
		t.Fatalf("volumes asc first = %q, want cache", volAsc[0].Name)
	}

	// Networks sort by name desc.
	nets := sampleNetworks() // bridge, host
	a.networkSort.Set(ui.SortOrder{Column: "name", Descending: true})
	netDesc := a.sortedNetworks(nets)
	if netDesc[0].Name != "host" {
		t.Fatalf("networks desc first = %q, want host", netDesc[0].Name)
	}
}

func TestBulkRemoveImagesVolumesAndNetworks(t *testing.T) {
	var rmImgs, rmVols, rmNets []string
	engine := &fakeEngine{
		host:       "unix:///var/run/docker.sock",
		listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil },
		removeImage: func(_ context.Context, id string, _ docker.ImageRemoveOptions) error {
			rmImgs = append(rmImgs, id)
			return nil
		},
		listVolumes: func(context.Context) ([]volume.Volume, error) { return sampleVolumes(), nil },
		removeVolume: func(_ context.Context, name string, _ bool) error {
			rmVols = append(rmVols, name)
			return nil
		},
		listNetworks: func(context.Context) ([]network.Summary, error) {
			nets := sampleNetworks()
			nets = append(nets,
				network.Summary{Network: network.Network{Name: "custom1", ID: "n3", Driver: "bridge", Scope: "local"}},
				network.Summary{Network: network.Network{Name: "custom2", ID: "n4", Driver: "bridge", Scope: "local"}},
			)
			return nets, nil
		},
		removeNet: func(_ context.Context, id string) error {
			rmNets = append(rmNets, id)
			return nil
		},
	}

	a := New(syncOpts(engine))
	a.RefreshImages()
	a.RefreshVolumes()
	a.RefreshNetworks()

	// Bulk remove images.
	a.toggleImageSelected("nginx:latest")
	a.toggleImageSelected("nginx:stable")
	a.bulkRemoveImages()
	if len(rmImgs) != 2 {
		t.Fatalf("rmImgs = %v, want 2", rmImgs)
	}

	// Bulk remove volumes.
	a.toggleVolumeSelected("pgdata")
	a.toggleVolumeSelected("cache")
	a.bulkRemoveVolumes()
	if len(rmVols) != 2 {
		t.Fatalf("rmVols = %v, want 2", rmVols)
	}

	// Bulk remove networks skips built-in bridge even if toggled.
	a.toggleNetworkSelected(sampleNetworks()[0].ID) // bridge (built-in)
	a.toggleNetworkSelected("n3")
	a.toggleNetworkSelected("n4")
	a.bulkRemoveNetworks()
	if len(rmNets) != 2 || rmNets[0] != "n3" || rmNets[1] != "n4" {
		t.Fatalf("rmNets = %v, want [n3 n4]", rmNets)
	}
}

func TestSettingsPersistenceAndLanguageToggle(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "dockhand", "settings.json")
	eng := &fakeEngine{host: "unix:///Users/ada/.kiri/run/docker.sock"}

	opts := syncOpts(eng)
	opts.SettingsPath = settingsPath
	a := New(opts)
	tt := ui.NewTester(a.view, 1040, 720)
	tt.Frame()

	// Default English.
	if !tt.HasText("Containers") || !tt.HasText("System") {
		t.Fatalf("expected English sidebar: %v", tt.Texts())
	}

	// Switch to Chinese & Dark theme & autoRefresh off.
	a.toggleLang()
	a.cycleTheme() // light
	a.cycleTheme() // dark
	a.autoRefresh.Set(false)
	a.persistSettings()
	tt.Frame()
	if !tt.HasText("容器") || !tt.HasText("Compose") || !tt.HasText("存储卷") || !tt.HasText("系统") {
		t.Fatalf("expected Chinese sidebar after toggleLang: %v", tt.Texts())
	}

	// Reload a fresh App from the same settings file and verify all preferences restored.
	opts2 := syncOpts(eng)
	opts2.SettingsPath = settingsPath
	a2 := New(opts2)
	if a2.lang.Get() != langZH {
		t.Fatalf("restored lang = %q, want zh", a2.lang.Get())
	}
	if a2.themeSource.Get() != mygo.ThemeDark {
		t.Fatalf("restored theme = %q, want dark", a2.themeSource.Get())
	}
	if a2.autoRefresh.Get() {
		t.Fatal("restored autoRefresh = true, want false")
	}
	saved := LoadSettings(settingsPath)
	if saved.Host != eng.host {
		t.Fatalf("saved host = %q, want %q", saved.Host, eng.host)
	}
}
