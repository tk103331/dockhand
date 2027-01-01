package app

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/overlay"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

const (
	volFilterAll    = "All"
	volFilterInUse  = "In Use"
	volFilterUnused = "Unused"

	volTabInfo  = "Info"
	volTabFiles = "Files"
)

var volumeUsageFilterOptions = []string{volFilterAll, volFilterInUse, volFilterUnused}

func volumeInUse(containers []container.Summary, v volume.Volume) bool {
	if v.UsageData != nil && v.UsageData.RefCount > 0 {
		return true
	}
	return len(volumeUsers(containers, v.Name)) > 0
}

// mergeVolumeUsage fills missing UsageData from DiskUsage's verbose volume list.
func mergeVolumeUsage(items, usageItems []volume.Volume) []volume.Volume {
	if len(items) == 0 || len(usageItems) == 0 {
		return items
	}
	byName := make(map[string]*volume.UsageData, len(usageItems))
	for _, u := range usageItems {
		if u.UsageData != nil {
			byName[u.Name] = u.UsageData
		}
	}
	if len(byName) == 0 {
		return items
	}
	out := append([]volume.Volume(nil), items...)
	for i := range out {
		if out[i].UsageData == nil || out[i].UsageData.Size < 0 {
			if ud, ok := byName[out[i].Name]; ok {
				out[i].UsageData = ud
			}
		}
	}
	return out
}

// filteredVolumes returns the volumes matching the search and usage filters.
func (a *App) filteredVolumes() []volume.Volume {
	q := strings.ToLower(strings.TrimSpace(a.volumeFilter.Get()))
	st := a.volumeUsageFilter.Get()
	all := a.volumes.Get()
	if q == "" && (st == "" || st == volFilterAll) {
		return all
	}
	ctrs := a.containers.Get()
	out := make([]volume.Volume, 0, len(all))
	for _, v := range all {
		switch st {
		case volFilterInUse:
			if !volumeInUse(ctrs, v) {
				continue
			}
		case volFilterUnused:
			if volumeInUse(ctrs, v) {
				continue
			}
		}
		if q == "" || strings.Contains(strings.ToLower(v.Name), q) || strings.Contains(strings.ToLower(v.Driver), q) ||
			strings.Contains(strings.ToLower(v.Mountpoint), q) || strings.Contains(strings.ToLower(v.Labels[labelComposeProject]), q) {
			out = append(out, v)
		}
	}
	return out
}

// Docker-generated volume names are 64 hexadecimal characters. Keep both
// ends visible while retaining the complete name for search and actions.
func volumeRowName(name string) string {
	if len(name) == 64 && strings.Trim(name, "0123456789abcdef") == "" {
		return name[:12] + "…" + name[56:]
	}
	return name
}

// volumeSizeLabel renders the size the API reports in UsageData, or an em
// dash when the daemon does not provide it.
func volumeSizeLabel(v volume.Volume) string {
	if v.UsageData == nil || v.UsageData.Size < 0 {
		return "—"
	}
	return formatBytes(v.UsageData.Size)
}

// volumesView draws the volume list with filter, create, prune and removal.
func (a *App) volumesView() {
	lang := a.lang.Peek()
	a.listToolbar("Volumes", "database", a.volumeFilter, a.volumesState, a.RefreshVolumes, func() {
		translatedDropdown("Volume usage", volumeUsageFilterOptions, a.volumeUsageFilter, lang, nil).
			Key("volumes-usage-filter").
			Style(s.Width(96), s.MinWidth(84), s.Height(30), s.Padding(2, 6))
	}, func() {
		button.LoadingButton(tr(lang, "Prune"), a.pruningVolumes, a.askPruneVolumes).
			Key("volumes-prune").
			Disabled(func() bool {
				return a.pruningVolumes.Get() || a.volumesState.Get() != LoadLoaded || len(a.volumes.Get()) == 0
			})
		button.Solid(tr(lang, "Create volume"), a.openVolumeCreateForm).Key("volumes-create")
	})

	ui.Dynamic(func() {
		switch a.volumesState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Volumes have not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text(tr(lang, "Loading volumes…")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load volumes", a.volumesErr.Get(), a.volumesErrKind.Get() == docker.KindUnavailable, a.retry(pageVolumes))
		case LoadLoaded:
			a.volumeTable()
		}
	})
}

// volumeTable renders the loaded volumes as a table.
func (a *App) volumeTable() {
	lang := a.lang.Peek()
	all := a.volumes.Get()
	rows := a.sortedVolumes(a.filteredVolumes())
	ctrs := a.containers.Get()
	filtered := a.volumeFilter.Get() != "" || (a.volumeUsageFilter.Get() != "" && a.volumeUsageFilter.Get() != volFilterAll)
	label := trPlural(lang, len(rows), "volume", "volumes", "个存储卷")
	if filtered && len(all) > 0 {
		if lang == langZH {
			label = fmt.Sprintf("%d / %d 个存储卷", len(rows), len(all))
		} else {
			label = fmt.Sprintf("%d of %s", len(rows), plural(len(all), "volume", "volumes"))
		}
	}
	var totalBytes int64
	known := 0
	for _, v := range rows {
		if v.UsageData != nil && v.UsageData.Size >= 0 {
			totalBytes += v.UsageData.Size
			known++
		}
	}
	visibleNames := make([]string, len(rows))
	for i, v := range rows {
		visibleNames[i] = v.Name
	}
	extraMeta := ""
	if known > 0 && known == len(rows) {
		extraMeta = trTotalSize(lang, totalBytes)
	} else if known > 0 {
		extraMeta = fmt.Sprintf(tr(lang, "· %s known"), formatBytes(totalBytes))
	}
	a.tableControlBar(
		"vols-select-all",
		visibleNames,
		a.selectedVolumes,
		label,
		extraMeta,
		a.bulkVolBusy,
		"Removing selected volumes…",
		func() {
			bulkAction(tr(lang, "Remove selected"), "trash-2", "bulk-vol-remove", true, a.askBulkRemoveVolumes)
			bulkAction(tr(lang, "Clear selection"), "x", "bulk-vol-clear", false, func() { a.selectedVolumes.Set(map[string]bool{}) })
		},
	)

	if len(all) == 0 {
		listEmpty("database", tr(lang, "No volumes"), tr(lang, "There are no volumes on this Docker daemon."), "", nil)
		return
	}

	if len(rows) == 0 {
		listEmpty("search", tr(lang, "No volumes match the filter."), "", tr(lang, "Clear filter"), func() {
			a.volumeFilter.Set("")
			a.volumeUsageFilter.Set(volFilterAll)
		})
		return
	}

	cols := []ui.TableColumn{
		{Title: tr(lang, "Name"), ID: "name", MinWidth: 150, Sortable: true},
		{Title: tr(lang, "Status"), ID: "status", Width: 82},
		{Title: tr(lang, "Driver"), ID: "driver", Width: 78, Sortable: true},
		{Title: tr(lang, "Size"), ID: "size", Width: 84, Align: s.End, Sortable: true},
		{Title: tr(lang, "Created"), ID: "created", Width: tableTimeWidth, Sortable: true},
		{Title: tr(lang, "Actions"), ID: "actions", Width: 78, Fixed: true},
	}
	appTable("Volumes", a.listScroll[pageVolumes], rows, func(v volume.Volume) string { return v.Name }, cols, func(v volume.Volume, col int) {
		switch col {
		case 0:
			vol := v
			tip := v.Name
			if v.Mountpoint != "" {
				tip = v.Name + "\n" + v.Mountpoint
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.MaxWidth(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					sel := a.selectedVolumes.Get()[vol.Name]
					glyph := "square"
					col := s.Palette.TextMuted
					if sel {
						glyph = "square-check"
						col = s.Palette.Accent
					}
					button.IconButton(fmt.Sprintf(tr(lang, "Select %s"), vol.Name), glyph, func() { a.toggleVolumeSelected(vol.Name) }).
						Key("vol-sel:"+vol.Name).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(col))
				})
				button.Ghost(volumeRowName(vol.Name), func() { a.openVolume(vol) }).
					Key("vol-open:"+vol.Name).Label(fmt.Sprintf(tr(lang, "Inspect %s"), vol.Name)).
					Style(s.Height(24), s.Padding(1, 3), s.Justify(s.Start), s.NoShrink(false), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.Overflow(s.ClipX)).
					Tooltip(tip)
			})
		case 1:
			if volumeInUse(ctrs, v) {
				statusTag(tr(lang, "In Use"), display.BadgeSuccess)
			} else {
				statusTag(tr(lang, "Unused"), display.BadgeNeutral)
			}
		case 2:
			ui.Text(v.Driver).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 3:
			size := volumeSizeLabel(v)
			el := ui.Text(size).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			if size == "—" {
				el.Tooltip(tr(lang, "The daemon did not report a size for this volume"))
			}
		case 4:
			tableTimestamp(formatTimeRFC3339(v.CreatedAt))
		case 5:
			ui.Dynamic(func() {
				if pending := a.pendingVolumes.Get()[v.Name]; pending != "" {
					ui.Text(tr(a.lang.Peek(), pending)+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					return
				}
				name := v.Name
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					copyNameAction(lang, "vol-copy:"+name, name)
					a.actionButton(actionRemove, "vol-remove:"+name, func() { a.askRemoveVolume(name) })
				})
			})
		}
	}, a.volumeSort, a.activeVolumeRow, a.openVolume, "created").Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (a *App) sortedVolumes(rows []volume.Volume) []volume.Volume {
	ord := a.volumeSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]volume.Volume(nil), rows...)
	sizeOf := func(v volume.Volume) int64 {
		if v.UsageData == nil {
			return -1
		}
		return v.UsageData.Size
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ord.Descending {
			i, j = j, i
		}
		var less bool
		switch ord.Column {
		case "name":
			less = strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
		case "driver":
			less = strings.ToLower(out[i].Driver) < strings.ToLower(out[j].Driver)
		case "size":
			less = sizeOf(out[i]) < sizeOf(out[j])
		case "created":
			less = out[i].CreatedAt < out[j].CreatedAt
		default:
			return false
		}
		return less
	})
	return out
}

func (a *App) toggleVolumeSelected(name string) {
	updateMap(a.selectedVolumes, func(m map[string]bool) {
		if m[name] {
			delete(m, name)
		} else {
			m[name] = true
		}
	})
}

func (a *App) selectedVolumeNames() []string {
	sel := a.selectedVolumes.Get()
	if len(sel) == 0 {
		return nil
	}
	var out []string
	for _, v := range a.filteredVolumes() {
		if sel[v.Name] {
			out = append(out, v.Name)
		}
	}
	return out
}

func (a *App) askBulkRemoveVolumes() {
	names := a.selectedVolumeNames()
	if len(names) == 0 {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf(a.tr("Remove %s?"), trPlural(a.lang.Peek(), len(names), "volume", "volumes", "个存储卷")),
		Body:        "This permanently deletes the selected volumes and their data. Volumes in use cannot be removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeSelectedVolumes(names) },
	})
}

func (a *App) bulkRemoveVolumes() {
	a.removeSelectedVolumes(a.selectedVolumeNames())
}

func (a *App) removeSelectedVolumes(names []string) {
	a.runBatch(pageVolumes, actionRemove, names)
}

// askRemoveVolume opens a confirmation before removing a volume.
func (a *App) askRemoveVolume(name string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf(a.tr("Remove volume %q?"), name),
		Body:        "This permanently deletes the volume and the data it holds. Volumes in use by a container cannot be removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeVolume(name) },
	})
}

// removeVolume deletes a volume off the UI thread and refreshes the list.
func (a *App) removeVolume(name string) {
	if _, busy := a.pendingVolumes.Get()[name]; busy {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	updateMap(a.pendingVolumes, func(m map[string]string) { m[name] = "Removing" })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.RemoveVolume(ctx, name, false)
		task.post(func() {
			updateMap(a.pendingVolumes, func(m map[string]string) { delete(m, name) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not remove volume %s: %s", name, docker.UserMessage(err)), err: true})
				if a.page.Peek() == pageVolumeDetail {
					return
				}
			} else {
				if a.page.Peek() == pageVolumeDetail && a.volDetail.Name.Peek() == name {
					a.leavePage()
					a.page.Set(pageVolumes)
					a.sidebarSel.Set(string(pageVolumes))
				}
				a.notice.Set(notice{text: a.trf("Removed volume %s.", name)})
			}
			a.RefreshVolumes()
		})
	})
}

func (a *App) askPruneVolumes() {
	if a.pruningVolumes.Get() {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       "Prune unused volumes?",
		Body:        "Permanently deletes all local volumes not used by any container. This cannot be undone.",
		Buttons:     []string{"Cancel", "Prune"},
		DaemonWide:  true,
		Destructive: true,
		OnConfirm:   a.pruneVolumes,
	})
}

func (a *App) pruneVolumes() {
	if a.pruningVolumes.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	a.pruningVolumes.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		res, err := engine.PruneVolumes(ctx)
		task.post(func() {
			a.pruningVolumes.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not prune volumes: %s", docker.UserMessage(err)), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: a.tr("No unused volumes to prune.")})
			} else {
				a.notice.Set(notice{text: a.trf("Pruned %s, reclaimed %s.", trPlural(a.lang.Peek(), res.Deleted, "volume", "volumes", "个存储卷"), formatBytes(int64(res.Reclaimed)))})
			}
			a.RefreshVolumes()
		})
	})
}

func (a *App) openVolumeCreateForm() {
	a.volCreateGen++
	f := &a.volCreate
	f.Name.Set("")
	f.Driver.Set("local")
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

func (a *App) closeVolumeCreateForm() {
	if a.volCreate.Running.Get() {
		return
	}
	a.volCreate.Open.Set(false)
	a.volCreate.Err.Set("")
	a.invalidate()
}

func (a *App) createVolume() {
	f := &a.volCreate
	if f.Running.Get() {
		return
	}
	if a.engine == nil {
		f.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	name := strings.TrimSpace(f.Name.Get())
	driver := strings.TrimSpace(f.Driver.Get())
	a.volCreateGen++
	gen := a.volCreateGen
	f.Running.Set(true)
	f.Err.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		vol, err := engine.CreateVolume(ctx, name, driver)
		task.post(func() {
			if gen != a.volCreateGen {
				return
			}
			f.Running.Set(false)
			if err != nil {
				f.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			f.Open.Set(false)
			f.Name.Set("")
			f.Err.Set("")
			created := vol.Name
			if created == "" {
				created = name
			}
			a.notice.Set(notice{text: a.trf("Created volume %s.", created)})
			a.RefreshVolumes()
		})
	})
}

func (a *App) volumeCreateDialog() {
	lang := a.lang.Peek()
	f := &a.volCreate
	overlay.Modal(tr(lang, "Create volume"), f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeVolumeCreateForm()
	}}, func() {
		singleLine := s.Of(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField(tr(lang, "Volume name (optional)"), func() {
				ui.TextInput(f.Name).Placeholder(tr(lang, "Leave empty for a generated name")).OnSubmit(a.createVolume).Key("vol-create-name").
					Label("Volume name").AutoFocus().Style(singleLine).Disabled(f.Running)
			})
			createField(tr(lang, "Driver"), func() {
				ui.TextInput(f.Driver).Placeholder("local").Key("vol-create-driver").
					Label("Driver").Style(singleLine).Disabled(f.Running)
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeVolumeCreateForm).Key("vol-create-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Create"), f.Running, a.createVolume).Key("vol-create-submit").Disabled(f.Running)
		})
	})
}

func (a *App) openVolume(v volume.Volume) {
	a.leavePage()
	a.detailRevision.Set(a.detailRevision.Peek() + 1)
	a.volDetail.Name.Set(v.Name)
	a.volDetail.Volume.Set(v)
	a.volDetail.Tab.Set(volTabInfo)
	a.prepareVolumeFiles(v, true)
	a.page.Set(pageVolumeDetail)
	a.sidebarSel.Set(string(pageVolumeDetail))
	a.notice.Set(notice{})
}

// Keep the current mount when several containers share the volume. A reordered
// list from sidebar polling should not interrupt a preview or a directory read.
func (a *App) prepareVolumeFiles(v volume.Volume, force bool) bool {
	f := &a.volDetail.files
	cid, root := "", ""
	for _, ct := range a.containers.Peek() {
		if ct.State != container.StateRunning {
			continue
		}
		for _, m := range ct.Mounts {
			if m.Name == v.Name && m.Destination != "" && (cid == "" || ct.ID == f.ContainerID.Peek()) {
				cid = ct.ID
				root = m.Destination
				break
			}
		}
		if cid != "" && cid == f.ContainerID.Peek() {
			break
		}
	}
	if !force && cid == f.ContainerID.Peek() && cleanContainerPath(root) == f.RootPath.Peek() {
		return false
	}
	localRoot := ""
	if cid == "" && v.Mountpoint != "" {
		if fi, err := os.Stat(v.Mountpoint); err == nil && fi.IsDir() {
			localRoot = v.Mountpoint
		}
	}
	f.reset(cid, root, localRoot)
	return true
}

func (a *App) refreshVolumeFiles(force bool) {
	d := &a.volDetail
	dir, filter := d.files.RelPath.Peek(), d.files.Filter.Peek()
	if !a.prepareVolumeFiles(d.Volume.Peek(), force) {
		return
	}
	d.files.Filter.Set(filter)
	if d.Tab.Peek() == volTabFiles {
		a.loadResourceFiles(&d.files, dir)
	}
}

func (a *App) updateVolumeDetail(items []volume.Volume) {
	d := &a.volDetail
	for _, v := range items {
		if v.Name != d.Name.Peek() {
			continue
		}
		d.Volume.Set(v)
		a.refreshVolumeFiles(true)
		a.notice.Set(notice{})
		return
	}
	d.files.stop()
	a.page.Set(pageVolumes)
	a.sidebarSel.Set(string(pageVolumes))
	a.notice.Set(notice{text: a.tr("The volume no longer exists."), err: true})
}

func (a *App) refreshVolumeDetail() {
	a.refreshContainers(true)
	a.RefreshVolumes()
}

func (a *App) backToVolumes() {
	a.volDetail.files.stop()
	a.page.Set(pageVolumes)
	a.sidebarSel.Set(string(pageVolumes))
	a.notice.Set(notice{})
	a.RefreshVolumes()
}

func volumeUsers(containers []container.Summary, name string) []container.Summary {
	var out []container.Summary
	for _, ct := range containers {
		for _, m := range ct.Mounts {
			if m.Name == name {
				out = append(out, ct)
				break
			}
		}
	}
	return out
}

func (a *App) volumeDetailView() {
	lang := a.lang.Peek()
	d := &a.volDetail
	ui.Dynamic(func() {
		v := d.Volume.Get()
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
			button.IconLabel(tr(lang, "Back"), "arrow-left", a.backToVolumes)
			detailHeading(v.Name, "database")
			if v.Driver != "" {
				display.Badge(v.Driver, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.MaxWidth(80))
			}
			ui.DynamicOn(func() bool { return volumeInUse(a.containers.Get(), v) }, func(inUse bool) {
				if inUse {
					statusTag(tr(lang, "In Use"), display.BadgeSuccess)
				} else {
					statusTag(tr(lang, "Unused"), display.BadgeNeutral)
				}
			})
			if proj := strings.TrimSpace(v.Labels[labelComposeProject]); proj != "" {
				a.projectLink("vol-detail-compose:"+proj, proj)
			}
			button.CopyButton(tr(lang, "Copy name"), v.Name, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5), s.NoShrink(true))
			a.actionButton(actionRemove, "vol-detail-remove", func() { a.askRemoveVolume(v.Name) }).Disabled(func() bool { return a.pendingVolumes.Get()[v.Name] != "" })
			refreshButton(lang, func() bool { return a.volumesState.Get() == LoadLoading }, a.refreshVolumeDetail).Key("volume-detail-refresh")
		})
		translatedTabs("Volume sections", []string{volTabInfo, volTabFiles}, d.Tab, lang).Style(s.NoShrink(true))
		ui.Watch(d.Tab.Get, func(tab, prev string) {
			if tab == volTabFiles && d.files.State.Peek() == LoadIdle {
				a.loadResourceFiles(&d.files, "/")
			}
		})
		ui.DynamicOn(d.Tab.Get, func(tab string) {
			if tab == volTabFiles {
				a.resourceFilesView(
					"vol-files",
					&d.files,
					tr(lang, "Cannot browse volume files"),
					tr(lang, "Start a container mounting this volume to inspect and download its files."),
					"",
					nil,
				)
				return
			}
			ui.Dynamic(func() {
				users := volumeUsers(a.containers.Get(), v.Name)
				ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						// Card 1: Volume metadata.
						layout.Panel(func() {
							a.sectionHeading("Volume details", "database")
							inspectRow(tr(lang, "Name"), v.Name, true)
							inspectRow(tr(lang, "Driver"), v.Driver, false)
							if v.Scope != "" {
								inspectRow(tr(lang, "Scope"), v.Scope, false)
							}
							inspectRow(tr(lang, "Size"), volumeSizeLabel(v), false)
							if v.Mountpoint != "" {
								ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
									typography.Caption(tr(lang, "Mountpoint")).Style(s.Width(96), s.NoShrink(true), s.SingleLine(true))
									ui.Text(v.Mountpoint).Selectable().Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(v.Mountpoint)
									button.CopyButton(tr(lang, "Copy path"), v.Mountpoint, button.CopyButtonOptions{}).Key("vol-copy-mp").Style(s.Height(20), s.Padding(0, 6), s.FontSize(11), s.NoShrink(true))
								})
							}
							inspectRow(tr(lang, "Created"), formatTimeRFC3339(v.CreatedAt), false)
						}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(6))

						// Card 2: Containers mounting this volume.
						layout.Panel(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								a.sectionHeading("Used by", "box")
								display.Badge(fmt.Sprintf("%d", len(users)), display.BadgeOptions{Variant: display.BadgeNeutral})
							})
							if len(users) == 0 {
								typography.Caption(tr(lang, "No loaded containers mount this volume."))
							} else {
								ui.Column().Style(s.Width(s.Fill), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)), s.Overflow(s.Clip)).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(6, 10), s.Align(s.Center), s.BorderColor(s.Palette.Border.Alpha(0.6)), s.BorderWidth(0, 0, 1, 0)).Children(func() {
										typography.Caption(tr(lang, "Container")).Style(s.Grow(1), s.Basis(0), s.FontWeight(600))
										typography.Caption(tr(lang, "Mount")).Style(s.Width(220), s.NoShrink(true), s.FontWeight(600))
										typography.Caption(tr(lang, "Mode")).Style(s.Width(76), s.NoShrink(true), s.FontWeight(600))
										typography.Caption(tr(lang, "State")).Style(s.Width(80), s.NoShrink(true), s.FontWeight(600))
									})
									for i, ct := range users {
										c := ct
										name := displayContainerName(c)
										dest := "—"
										rw := true
										for _, m := range c.Mounts {
											if m.Name == v.Name {
												if m.Destination != "" {
													dest = m.Destination
												}
												rw = m.RW
												break
											}
										}
										mode := tr(lang, "Read-write")
										if !rw {
											mode = tr(lang, "Read-only")
										}
										rowStyle := s.Of(
											s.Width(s.Fill), s.Gap(12), s.Padding(5, 10), s.Align(s.Center),
											s.Hover(s.Background(s.Palette.SurfaceHover)),
										)
										if i > 0 {
											rowStyle = s.Of(rowStyle, s.BorderColor(s.Palette.Border.Alpha(0.45)), s.BorderWidth(1, 0, 0, 0))
										}
										ui.Row().Style(rowStyle).Children(func() {
											ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(func() {
												inlineLink("vol-ctr:"+c.ID, name, "Open "+name, func() { a.openContainer(c.ID, name) })
											})
											ui.Text(dest).Selectable().Style(s.Width(220), s.NoShrink(true), s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(dest)
											ui.Row().Style(s.Width(76), s.NoShrink(true), s.Align(s.Center)).Children(func() {
												display.Badge(mode, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.Padding(1, 6))
											})
											ui.Row().Style(s.Width(80), s.NoShrink(true), s.Align(s.Center)).Children(func() {
												a.stateText(c.State)
											})
										})
									}
								})
							}
						}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))

						// Card 3: Driver options (when present).
						if len(v.Options) > 0 {
							optKeys := make([]string, 0, len(v.Options))
							for k := range v.Options {
								optKeys = append(optKeys, k)
							}
							sort.Strings(optKeys)
							layout.Panel(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
									a.sectionHeading("Options", "sliders-horizontal")
									display.Badge(fmt.Sprintf("%d", len(optKeys)), display.BadgeOptions{Variant: display.BadgeNeutral})
								})
								ui.Column().Style(s.Width(s.Fill), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6))).Children(func() {
									for i, k := range optKeys {
										inspectKVRow(k, v.Options[k], i > 0)
									}
								})
							}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))
						}

						// Card 4: Labels (wide key column + selectable values).
						if len(v.Labels) > 0 {
							keys := make([]string, 0, len(v.Labels))
							for k := range v.Labels {
								keys = append(keys, k)
							}
							sort.Strings(keys)
							layout.Panel(func() {
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
									a.sectionHeading("Labels", "tag")
									display.Badge(fmt.Sprintf("%d", len(keys)), display.BadgeOptions{Variant: display.BadgeNeutral})
								})
								ui.Column().Style(s.Width(s.Fill), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6))).Children(func() {
									for i, k := range keys {
										inspectKVRow(k, v.Labels[k], i > 0)
									}
								})
							}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))
						}
					})
				})
			})
		})
	})
}
