package app

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

func TestResourceActionsStayInsideWindow(t *testing.T) {
	for _, lang := range []string{langEN, langZH} {
		t.Run(lang, func(t *testing.T) {
			a := New(syncOpts(&fakeEngine{}))
			t.Cleanup(a.markClosed)
			a.lang.Set(lang)
			a.containers.Set(append(viewTestContainers(), composeTestContainers()...))
			a.containersState.Set(LoadLoaded)
			a.selectedContainers.Set(map[string]bool{execContainerID: true})
			a.images.Set(sampleImages())
			a.imagesState.Set(LoadLoaded)
			a.volumes.Set(sampleVolumes())
			a.volumesState.Set(LoadLoaded)
			a.networks.Set([]network.Summary{{Network: network.Network{ID: "n1", Name: "app-net"}}})
			a.networksState.Set(LoadLoaded)
			a.netDetail.Name.Set("frontend-production")
			a.netDetail.State.Set(LoadLoaded)
			a.netDetail.Inspect.Set(network.Inspect{Driver: "bridge", Scope: "local", Labels: map[string]string{labelComposeProject: strings.Repeat("app", 34)}})
			a.composeDetail.Project.Set("myapp")
			tt := ui.NewTesterWith(a.view, 760, 520, ui.TesterOptions{Dark: lang == langZH})
			for _, width := range []float32{760, 949, 950, 1000, 1050, 1160} {
				tt.Resize(width, 520)
				for _, tc := range []struct {
					page    Page
					buttons []string
				}{
					{pageContainers, []string{"Run container", "Remove selected", "Remove", "Refresh"}},
					{pageImages, []string{"Load .tar", "Pull image", "Refresh", "Remove"}},
					{pageNetworks, []string{"Create network", "Refresh", "Remove"}},
					{pageVolumes, []string{"Create volume", "Refresh", "Remove"}},
					{pageNetworkDetail, []string{"Back", "Refresh", "Remove"}},
					{pageComposeDetail, []string{"Back", "Refresh", tr(lang, "Logs") + " api"}},
				} {
					a.page.Set(tc.page)
					tt.Frame()
					tt.Frame()
					for _, key := range tc.buttons {
						node, ok := tt.AccessByRole(ui.RoleButton, tr(lang, key))
						r := node.Bounds
						if !ok || node.Offscreen || r.W < 20 || r.X < 0 || r.X+r.W > width || r.Y+r.H > 484 {
							t.Errorf("%s width %.0f: %q missing or clipped: %+v", tc.page, width, key, r)
						}
					}
				}
			}
		})
	}
}

func TestBulkActionsRespectVisibleRowsAndConfirmedTargets(t *testing.T) {
	var removed []string
	a := New(syncOpts(&fakeEngine{remove: func(_ context.Context, id string, _ docker.RemoveOptions) error {
		removed = append(removed, id)
		return nil
	}}))
	t.Cleanup(a.markClosed)
	rows := viewTestContainers()
	a.containers.Set(rows)
	a.selectedContainers.Set(map[string]bool{rows[0].ID: true, rows[1].ID: true})
	a.containerFilter.Set("web")
	a.askBulkRemoveContainers()
	cf := a.confirm.Get()
	if cf == nil || cf.Title != "Remove 1 container?" {
		t.Fatalf("unexpected prompt: %+v", cf)
	}
	a.containerFilter.Set("db")
	cf.OnConfirm()
	if !slices.Equal(removed, []string{rows[0].ID}) {
		t.Fatalf("wrong removal targets: %v", removed)
	}
	a.images.Set(sampleImages())
	a.selectedImages.Set(map[string]bool{"nginx:latest": true, "nginx:stable": true})
	a.imageFilter.Set("stable")
	if !slices.Equal(a.selectedImageRefs(), []string{"nginx:stable"}) {
		t.Fatal("hidden image selected")
	}
	a.volumes.Set(sampleVolumes())
	a.selectedVolumes.Set(map[string]bool{"pgdata": true, "cache": true})
	a.volumeFilter.Set("cache")
	if !slices.Equal(a.selectedVolumeNames(), []string{"cache"}) {
		t.Fatal("hidden volume selected")
	}
	a.networks.Set([]network.Summary{{Network: network.Network{ID: "n1", Name: "one"}}, {Network: network.Network{ID: "n2", Name: "two"}}})
	a.selectedNetworks.Set(map[string]bool{"n1": true, "n2": true})
	a.networkFilter.Set("one")
	if !slices.Equal(a.selectedNetworkIDs(), []string{"n1"}) {
		t.Fatal("hidden network selected")
	}
}

func TestEventSearchKeepsStreamAndFocus(t *testing.T) {
	a := New(syncOpts(nil))
	t.Cleanup(a.markClosed)
	a.page.Set(pageEvents)
	a.eventsState.Set(LoadLoaded)
	a.eventsStreaming.Set(true)
	a.prependEvent(docker.Event{ActorName: "frontend", ActorID: "aabb", Action: "start", Type: "container"})
	a.prependEvent(docker.Event{ActorName: "storage", Action: "mount", Type: "volume"})
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	click(t, tt, "Filter events")
	tt.Type("AAB")
	tt.Frame()
	if !tt.HasText("frontend") || tt.HasExactText("storage") {
		t.Fatalf("unexpected matches: %v", tt.Texts())
	}
	a.prependEvent(docker.Event{ActorName: "more", ActorID: "aabc"})
	tt.Frame()
	tt.Type("c")
	tt.Frame()
	if !tt.HasExactText("more") || tt.HasText("frontend") || !a.eventsStreaming.Get() {
		t.Fatal("filter lost focus or stream stopped")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasExactText("storage") || len(a.events.Get()) != 3 {
		t.Fatal("clearing query must restore all events")
	}
}

func TestLogCopyAndExportUseVisibleLines(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "filtered.log")
	opts := syncOpts(nil)
	opts.SaveDialog = func(mygo.SaveDialogOptions) (string, error) { return dst, nil }
	a := New(opts)
	t.Cleanup(a.markClosed)
	d := &a.detail
	d.Logs.Set([]string{"info api", "error api", "error db", "fatal api"})
	d.LogsState.Set(LoadLoaded)
	d.LogsLevel.Set(logLevelError)
	d.LogsFilter.Set("API")
	tt := ui.NewTester(a.logsSection, 560, 300)
	tt.Frame()
	click(t, tt, "Copy")
	if got := tt.Clipboard(); got != "error api\nfatal api" {
		t.Fatalf("clipboard: %q", got)
	}
	click(t, tt, "Export")
	if data, err := os.ReadFile(dst); err != nil || string(data) != "error api\nfatal api\n" {
		t.Fatalf("export: %q, %v", data, err)
	}
}

func TestVolumeRefreshAndFailedDeleteKeepDetail(t *testing.T) {
	vols := sampleVolumes()
	a := New(syncOpts(&fakeEngine{listVolumes: func(context.Context) ([]volume.Volume, error) { return vols, nil }, removeVolume: func(context.Context, string, bool) error { return errors.New("in use") }}))
	t.Cleanup(a.markClosed)
	a.openVolume(vols[0])
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	vols[0].Driver = "another-driver"
	tt.Key(ui.Cmd, ui.KeyR)
	tt.Frame()
	if !tt.HasExactText("another-driver") {
		t.Fatal("detail did not refresh")
	}
	click(t, tt, "Remove")
	click(t, tt, "Remove")
	if a.page.Get() != pageVolumeDetail || !a.notice.Get().err {
		t.Fatal("failed deletion lost the detail or error")
	}
	vols = nil
	click(t, tt, "Refresh")
	if a.page.Get() != pageVolumes || !tt.HasText("The volume no longer exists.") {
		t.Fatal("stale volume after refresh")
	}
}

func TestVolumeMountFollowsLateContainerRefresh(t *testing.T) {
	sched := &manualScheduler{}
	v := volume.Volume{Name: "myapp_data"}
	engine := &fakeEngine{
		list:        func(context.Context, bool) ([]container.Summary, error) { return composeTestContainers(), nil },
		listVolumes: func(context.Context) ([]volume.Volume, error) { return []volume.Volume{v}, nil },
	}
	opts := syncOpts(engine)
	opts.Async, opts.Post = sched.async, sched.post
	a := New(opts)
	t.Cleanup(a.markClosed)
	a.openVolume(v)
	f := &a.volDetail.files
	f.Filter.Set("config")
	a.refreshVolumeDetail()
	sched.runJob(1) // Volume metadata arrives before the running containers.
	sched.runPosts()
	sched.runJob(0)
	sched.runPosts()
	if f.ContainerID.Get() != "c-api" || f.RootPath.Get() != "/data" || f.Filter.Get() != "config" {
		t.Fatal("late refresh did not restore the correct mount and filter")
	}
	f.Selected.Set("/config")
	a.refreshContainers(true)
	sched.runJob(2)
	sched.runPosts()
	if f.Selected.Get() != "/config" {
		t.Fatal("unchanged container list interrupted the preview")
	}
}

func TestImageFileSourceTracksRunningContainers(t *testing.T) {
	var rows []container.Summary
	a := New(syncOpts(&fakeEngine{
		list: func(context.Context, bool) ([]container.Summary, error) { return rows, nil },
		exec: func(_ context.Context, id string, _ []string, _ bool) (docker.ExecResult, error) {
			return docker.ExecResult{Output: "-|regular file|10|1700000000|" + id + ".conf\n"}, nil
		},
	}))
	t.Cleanup(a.markClosed)
	r := imageRowsOf(sampleImages())[0]
	a.openImage(r)
	a.imgDetail.Tab.Set(imgTabFiles)
	f := &a.imgDetail.files
	rows = []container.Summary{
		{ID: "previous", Image: r.ref, ImageID: "old", State: container.StateRunning},
		{ID: "web", Image: r.ref, ImageID: r.img.ID, State: container.StateRunning},
	}
	a.refreshContainers(true)
	if files := f.Entries.Get(); len(files) != 1 || files[0].Name != "web.conf" {
		t.Fatalf("wrong live filesystem: %v", files)
	}
	f.Selected.Set("/web.conf")
	rows[0].ImageID = r.img.ID
	a.refreshContainers(true)
	if f.Selected.Get() != "/web.conf" || f.ContainerID.Get() != "web" {
		t.Fatal("polling switched away from the live preview")
	}
	rows = nil
	a.refreshContainers(true)
	if f.ContainerID.Get() != "" || len(f.Entries.Get()) > 0 || f.Selected.Get() != "" {
		t.Fatal("stopped container left stale file data")
	}
}

func TestResourceFileFilterAndPaneSize(t *testing.T) {
	a := New(syncOpts(nil))
	t.Cleanup(a.markClosed)
	f := &a.volDetail.files
	f.ContainerID.Set("c")
	f.State.Set(LoadLoaded)
	f.Entries.Set([]fileEntry{{Name: "app.conf"}, {Name: "archive"}})
	tt := ui.NewTester(func() { a.resourceFilesView("test", f, "", "", "", nil) }, 960, 400)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Date Modified") {
		t.Fatal("missing wide columns")
	}
	click(t, tt, "Filter files")
	tt.Type("a")
	tt.Frame()
	tt.Type("pp")
	tt.Frame()
	if f.Filter.Get() != "app" || tt.HasExactText("archive") {
		t.Fatalf("editing filter lost focus: %v", tt.Texts())
	}
	div, ok := tt.AccessByRole(ui.RoleSplitter, "Divider")
	if !ok {
		t.Fatal("missing split")
	}
	p := div.Bounds.Center()
	tt.Drag(p, ui.Point{X: p.X - 220, Y: p.Y})
	tt.Frame()
	tt.Frame()
	if tt.HasText("Date Modified") || !tt.HasExactText("app.conf") {
		t.Fatalf("columns did not adapt: %v", tt.Texts())
	}
}

func TestDetailJumpRebindsAndStopsPriorActivity(t *testing.T) {
	a := New(syncOpts(quietLogsEngine()))
	t.Cleanup(a.markClosed)
	a.page.Set(pageEvents)
	a.eventsStreaming.Set(true)
	a.openContainer("one", "first")
	tt := ui.NewTester(a.view, 1000, 700)
	tt.Frame()
	if a.eventsStreaming.Get() || !tt.HasExactText("first") {
		t.Fatal("direct link did not leave event stream")
	}
	a.openContainer("two", "second")
	tt.Frame()
	if !tt.HasExactText("second") || tt.HasExactText("first") {
		t.Fatal("stale detail after Quick Jump")
	}
	a.openRenameForm("two", "second")
	tt.Frame()
	a.openCommandPalette()
	if a.palette.Open.Get() {
		t.Fatal("palette covered edit dialog")
	}
}

func TestRowActivationAndStableDescendingOrder(t *testing.T) {
	a := New(syncOpts(quietLogsEngine()))
	t.Cleanup(a.markClosed)
	rows := composeTestContainers()
	a.containerSort.Set(ui.SortOrder{Column: "state", Descending: true})
	sorted := a.sortedContainers(rows)
	if sorted[0].ID != rows[0].ID || sorted[1].ID != rows[1].ID {
		t.Fatal("descending sort reordered equal states")
	}
	a.containers.Set(rows)
	a.containersState.Set(LoadLoaded)
	tt := ui.NewTester(a.view, 1160, 720)
	tt.Frame()
	click(t, tt, "myapp/api:latest")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.page.Get() != pageDetail || a.detail.ID.Get() != rows[0].ID {
		t.Fatal("Enter did not open the selected container")
	}
	a.page.Set(pageImages)
	a.images.Set(sampleImages())
	a.imagesState.Set(LoadLoaded)
	tt.Frame()
	tag, ok := tt.Find("stable")
	if !ok {
		t.Fatal("missing second tag")
	}
	tt.ClickCount(tag.Center(), 1)
	tt.ClickCount(tag.Center(), 2)
	tt.Frame()
	if a.page.Get() != pageImageDetail || a.imgDetail.Ref.Get() != "nginx:stable" {
		t.Fatalf("double click on stable opened page %v, ref %q", a.page.Get(), a.imgDetail.Ref.Get())
	}
}

func TestChangingDaemonClearsAllResourceSelections(t *testing.T) {
	opts := syncOpts(&fakeEngine{host: "unix:///old.sock"})
	opts.NewEngine = func(host string) docker.Engine { return &fakeEngine{host: host} }
	a := New(opts)
	t.Cleanup(a.markClosed)
	a.toggleContainerSelected("c1")
	a.toggleVolumeSelected("cache")
	a.toggleNetworkSelected("custom")
	a.toggleImageSelected("nginx:latest")
	a.activeVolumeRow.Set("cache")
	a.activeImageRow.Set("nginx:latest")
	a.switchHost("unix:///new.sock")
	if len(a.selectedContainers.Get())+len(a.selectedImages.Get())+len(a.selectedVolumes.Get())+len(a.selectedNetworks.Get()) != 0 || a.activeVolumeRow.Get() != "" || a.activeImageRow.Get() != "" {
		t.Fatal("selection leaked across Docker daemons")
	}
}

func TestComposeFilterFocusSurvivesContainerPolling(t *testing.T) {
	a := New(syncOpts(nil))
	t.Cleanup(a.markClosed)
	a.page.Set(pageComposeDetail)
	a.containers.Set(composeTestContainers())
	a.containersState.Set(LoadLoaded)
	a.composeDetail.Project.Set("myapp")
	a.composeDetail.Tab.Set(composeTabLogs)
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	click(t, tt, "Filter stack logs")
	tt.Type("err")
	tt.Frame()
	a.containers.Set(composeTestContainers())
	tt.Frame()
	tt.Type("or")
	tt.Frame()
	if a.composeLogs.Filter.Get() != "error" {
		t.Fatal("polling interrupted the log filter")
	}
}

func TestFindTracksActivePageAndModal(t *testing.T) {
	a := New(syncOpts(&fakeEngine{listImages: func(context.Context, bool) ([]image.Summary, error) { return sampleImages(), nil }}))
	t.Cleanup(a.markClosed)
	a.containersState.Set(LoadLoaded)
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	click(t, tt, "Browse images")
	if a.page.Get() != pageImages || !tt.HasExactText("· 3.0 kB total") {
		t.Fatalf("image summary or destination: %v", tt.Texts())
	}
	find := func(q string) {
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Type(q)
		tt.Frame()
	}
	find("镜像")
	find("NGINX:stable")
	if a.imageFilter.Get() != "NGINX:stable" || !tt.HasExactText("1 of 3 images") || !tt.HasExactText("· 2.0 kB total") {
		t.Fatalf("find did not replace query or total: %v", tt.Texts())
	}
	a.openPullDialog()
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	if tt.Focused("Filter images") {
		t.Fatal("Find stole focus from the pull dialog")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.navigate(pageVolumes)
	tt.Frame()
	find("cache")
	if a.volumeFilter.Get() != "cache" || a.imageFilter.Get() != "NGINX:stable" {
		t.Fatal("Find targeted the previous page")
	}
}

func TestVolumeNameAndFilteredSize(t *testing.T) {
	a := New(syncOpts(&fakeEngine{}))
	t.Cleanup(a.markClosed)
	rows := sampleVolumes()
	name := strings.Repeat("a", 56) + "deadbeef"
	rows[0].Name = name
	a.page.Set(pageVolumes)
	a.volumesState.Set(LoadLoaded)
	a.volumes.Set(rows)
	tt := ui.NewTester(a.view, 1160, 740)
	tt.Frame()
	if !tt.HasExactText("aaaaaaaaaaaa…deadbeef") || !tt.HasExactText("· 4.0 kB known") {
		t.Fatalf("volume presentation: %v", tt.Texts())
	}
	click(t, tt, "Copy name")
	if tt.Clipboard() != name || a.page.Get() != pageVolumes {
		t.Fatal("copy did not use the full name")
	}
	a.volumeFilter.Set("volumes/pgdata")
	tt.Frame()
	if !tt.HasExactText("1 of 2 volumes") || !tt.HasExactText("· 4.0 kB total") {
		t.Fatalf("mountpoint search: %v", tt.Texts())
	}
	a.volumeFilter.Set("cache")
	tt.Frame()
	if tt.HasText("4.0 kB") {
		t.Fatal("hidden volume included in size")
	}
	tt.Advance(2 * time.Second)
	tt.Frame()
}

func TestNetworkSearchAndStableOrder(t *testing.T) {
	a := New(syncOpts(nil))
	t.Cleanup(a.markClosed)
	rows := sampleNetworks()
	rows[0].IPAM.Config = []network.IPAMConfig{{Subnet: netip.MustParsePrefix("192.168.215.0/24"), Gateway: netip.MustParseAddr("192.168.215.1")}, {Subnet: netip.MustParsePrefix("fd00:42::/64")}}
	slices.Reverse(rows)
	a.networks.Set(rows)
	if a.sortedNetworks(rows)[0].Name != "bridge" {
		t.Fatal("default list order depends on daemon order")
	}
	for _, q := range []string{"192.168.215.0/24", "192.168.215.1", "FD00:42"} {
		a.networkFilter.Set(q)
		if got := a.filteredNetworks(); len(got) != 1 || got[0].Name != "bridge" {
			t.Fatalf("address filter %s: %v", q, got)
		}
	}
}

func TestCleanupScopeAndEmptyList(t *testing.T) {
	a := New(syncOpts(&fakeEngine{host: "unix:///test.sock"}))
	t.Cleanup(a.markClosed)
	a.page.Set(pageNetworks)
	a.networksState.Set(LoadLoaded)
	rows := sampleNetworks()
	a.networks.Set(rows)
	tt := ui.NewTester(a.view, 760, 520)
	tt.Frame()
	click(t, tt, "Prune")
	if a.confirm.Get() != nil {
		t.Fatal("only predefined networks should not offer cleanup")
	}
	rows = append(rows, network.Summary{Network: network.Network{ID: "appnet", Name: "appnet"}})
	a.networks.Set(rows)
	a.networkFilter.Set("bridge")
	tt.Frame()
	click(t, tt, "Prune")
	if !tt.HasExactText("List filters and selections do not limit cleanup.") || !tt.HasExactText("unix:///test.sock") {
		t.Fatalf("missing daemon-wide scope: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.confirm.Get() != nil || a.networkFilter.Get() != "bridge" || len(a.networks.Get()) != 3 {
		t.Fatal("default cancellation should retain the query")
	}
}
