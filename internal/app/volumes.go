package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/overlay"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"

	"dockhand/internal/docker"
)

// filteredVolumes returns the volumes matching the filter box.
func (a *App) filteredVolumes() []volume.Volume {
	q := strings.ToLower(strings.TrimSpace(a.volumeFilter.Get()))
	if q == "" {
		return a.volumes.Get()
	}
	out := make([]volume.Volume, 0, len(a.volumes.Get()))
	for _, v := range a.volumes.Get() {
		if strings.Contains(strings.ToLower(v.Name), q) || strings.Contains(strings.ToLower(v.Driver), q) {
			out = append(out, v)
		}
	}
	return out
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
	listToolbar("Volumes", a.volumeFilter, a.volumesState, a.RefreshVolumes, func() {
		button.LoadingButton("Prune", a.pruningVolumes, a.askPruneVolumes).
			Key("volumes-prune").
			Disabled(func() bool { return a.pruningVolumes.Get() || a.volumesState.Get() != LoadLoaded })
		button.Solid("Create volume", a.openVolumeCreateForm).Key("volumes-create")
	})

	ui.Dynamic(func() {
		switch a.volumesState.Get() {
		case LoadIdle:
			ui.Text("Volumes have not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Loading volumes…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load volumes", a.volumesErr.Get(), a.volumesErrKind.Get() == docker.KindUnavailable, a.retry(pageVolumes))
		case LoadLoaded:
			a.volumeTable()
		}
	})
}

// volumeTable renders the loaded volumes as a table.
func (a *App) volumeTable() {
	rows := a.sortedVolumes(a.filteredVolumes())
	label := plural(len(rows), "volume", "volumes")
	if a.volumeFilter.Get() != "" && len(a.volumes.Get()) > 0 {
		label = fmt.Sprintf("%d of %s", len(rows), plural(len(a.volumes.Get()), "volume", "volumes"))
	}
	typography.Caption(label).Style(s.NoShrink(true))

	if len(a.volumes.Get()) == 0 {
		feedback.EmptyState("database", "No volumes", "There are no volumes on this Docker daemon.", "", nil)
		return
	}

	if len(rows) == 0 {
		feedback.EmptyState("search", "No volumes match the filter.", "", "Clear filter", func() { a.volumeFilter.Set("") })
		return
	}

	a.bulkVolumesBar()

	cols := []ui.TableColumn{
		{Title: "Name", ID: "name", MinWidth: 110, Sortable: true},
		{Title: "Driver", ID: "driver", Width: 88, Sortable: true},
		{Title: "Size", ID: "size", Width: 90, Align: s.End, Sortable: true},
		{Title: "Created", ID: "created", Width: 172, Sortable: true},
		{Title: "Actions", ID: "actions", Width: 88, Fixed: true},
	}
	data.DataTable("Volumes", rows, func(v volume.Volume) string { return v.Name }, cols, func(v volume.Volume, col int) {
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
					if sel {
						glyph = "square-check"
					}
					button.IconButton("Select "+vol.Name, glyph, func() { a.toggleVolumeSelected(vol.Name) }).
						Key("vol-sel:"+vol.Name).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent))
				})
				button.Ghost(vol.Name, func() { a.openVolume(vol) }).
					Key("vol-open:"+vol.Name).Label("Inspect "+vol.Name).
					Style(s.Height(24), s.Padding(1, 3), s.NoShrink(false), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.Overflow(s.ClipX)).
					Tooltip(tip)
			})
		case 1:
			ui.Text(v.Driver).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 2:
			size := volumeSizeLabel(v)
			el := ui.Text(size).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			if size == "—" {
				el.Tooltip("The daemon did not report a size for this volume")
			}
		case 3:
			ui.Text(formatTimeRFC3339(v.CreatedAt)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 4:
			ui.Dynamic(func() {
				if pending := a.pendingVolumes.Get()[v.Name]; pending != "" {
					ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					return
				}
				name := v.Name
				actionButton(false, actionRemove, "vol-remove:"+name, func() { a.askRemoveVolume(name) })
			})
		}
	}, data.DataTableOptions[string]{Sort: a.volumeSort}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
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
		if ord.Descending {
			return !less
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
	for _, v := range a.volumes.Get() {
		if sel[v.Name] {
			out = append(out, v.Name)
		}
	}
	return out
}

func (a *App) bulkVolumesBar() {
	ui.Dynamic(func() {
		names := a.selectedVolumeNames()
		if len(names) == 0 {
			return
		}
		busy := a.bulkVolBusy.Get()
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 10), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Accent.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.3))).Children(func() {
			display.Badge(fmt.Sprintf("%d selected", len(names)), display.BadgeOptions{Variant: display.BadgeNeutral})
			ui.Spacer()
			if busy {
				typography.Caption("Removing selected volumes…")
				return
			}
			button.Destructive("Remove selected", a.askBulkRemoveVolumes).Key("bulk-vol-remove").Style(s.Height(26), s.Padding(2, 8))
			button.Ghost("Clear", func() { a.selectedVolumes.Set(map[string]bool{}) }).Key("bulk-vol-clear").Style(s.Height(26), s.Padding(2, 8))
		})
	})
}

func (a *App) askBulkRemoveVolumes() {
	names := a.selectedVolumeNames()
	if len(names) == 0 {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove %s?", plural(len(names), "volume", "volumes")),
		Body:        "This permanently deletes the selected volumes and their data. Volumes in use cannot be removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   a.bulkRemoveVolumes,
	})
}

func (a *App) bulkRemoveVolumes() {
	if a.bulkVolBusy.Get() || a.engine == nil {
		return
	}
	names := a.selectedVolumeNames()
	if len(names) == 0 {
		return
	}
	a.bulkVolBusy.Set(true)
	a.notice.Set(notice{})
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		var failed int
		var lastErr error
		for _, name := range names {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			err := engine.RemoveVolume(ctx, name, false)
			cancel()
			if err != nil {
				failed++
				lastErr = err
			}
		}
		a.post(func() {
			if a.closed {
				return
			}
			a.bulkVolBusy.Set(false)
			a.selectedVolumes.Set(map[string]bool{})
			if failed > 0 {
				a.noteDaemonError(lastErr)
				a.notice.Set(notice{text: fmt.Sprintf("Could not remove %d of %s: %s", failed, plural(len(names), "volume", "volumes"), docker.UserMessage(lastErr)), err: true})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Removed %s.", plural(len(names), "volume", "volumes"))})
			}
			a.RefreshVolumes()
		})
	})
}

// askRemoveVolume opens a confirmation before removing a volume.
func (a *App) askRemoveVolume(name string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove volume %q?", name),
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
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	updateMap(a.pendingVolumes, func(m map[string]string) { m[name] = "Removing" })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.RemoveVolume(ctx, name, false)
		a.post(func() {
			if a.closed {
				return
			}
			updateMap(a.pendingVolumes, func(m map[string]string) { delete(m, name) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: fmt.Sprintf("Could not remove volume %s: %s", name, docker.UserMessage(err)), err: true})
			} else {
				a.notice.Set(notice{text: "Removed volume " + name + "."})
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
		Destructive: true,
		OnConfirm:   a.pruneVolumes,
	})
}

func (a *App) pruneVolumes() {
	if a.pruningVolumes.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	a.pruningVolumes.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := engine.PruneVolumes(ctx)
		a.post(func() {
			if a.closed {
				return
			}
			a.pruningVolumes.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: "Could not prune volumes: " + docker.UserMessage(err), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: "No unused volumes to prune."})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Pruned %s, reclaimed %s.", plural(res.Deleted, "volume", "volumes"), formatBytes(int64(res.Reclaimed)))})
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
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		vol, err := engine.CreateVolume(ctx, name, driver)
		a.post(func() {
			if a.closed || gen != a.volCreateGen {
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
			a.notice.Set(notice{text: "Created volume " + created + "."})
			a.RefreshVolumes()
		})
	})
}

func (a *App) volumeCreateDialog() {
	f := &a.volCreate
	overlay.Modal("Create volume", f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeVolumeCreateForm()
	}}, func() {
		singleLine := s.Of(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField("Volume name (optional)", func() {
				ui.TextInput(f.Name).Placeholder("Leave empty for a generated name").OnSubmit(a.createVolume).Key("vol-create-name").
					Label("Volume name").AutoFocus().Style(singleLine).Disabled(f.Running)
			})
			createField("Driver", func() {
				ui.TextInput(f.Driver).Placeholder("local").Key("vol-create-driver").
					Label("Driver").Style(singleLine).Disabled(f.Running)
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(f.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost("Cancel", a.closeVolumeCreateForm).Key("vol-create-cancel").Disabled(f.Running)
			button.LoadingButton("Create", f.Running, a.createVolume).Key("vol-create-submit").Disabled(f.Running)
		})
	})
}

func (a *App) openVolume(v volume.Volume) {
	a.volDetail.Name.Set(v.Name)
	a.volDetail.Volume.Set(v)
	a.page.Set(pageVolumeDetail)
	a.sidebarSel.Set(string(pageVolumeDetail))
	a.notice.Set(notice{})
}

func (a *App) backToVolumes() {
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
	ui.Dynamic(func() {
		v := a.volDetail.Volume.Get()
		users := volumeUsers(a.containers.Get(), v.Name)
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
			button.IconLabel("Back", "arrow-left", a.backToVolumes)
			typography.Heading(v.Name, 3).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(v.Name)
			ui.Spacer()
			button.CopyButton("Copy name", v.Name, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
			actionButton(false, actionRemove, "vol-detail-remove", func() {
				name := v.Name
				a.confirm.Set(&Confirm{
					Title:       fmt.Sprintf("Remove volume %q?", name),
					Body:        "This permanently deletes the volume and the data it holds. Volumes in use by a container cannot be removed.",
					Buttons:     []string{"Cancel", "Remove"},
					Destructive: true,
					OnConfirm: func() {
						a.removeVolume(name)
						a.backToVolumes()
					},
				})
			})
		})

		layout.Panel(func() {
			sectionHeading("Volume details", "database")
			ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
					inspectRow("Name", v.Name, true)
					inspectRow("Driver", v.Driver, false)
					if v.Scope != "" {
						inspectRow("Scope", v.Scope, false)
					}
					inspectRow("Size", volumeSizeLabel(v), false)
					if v.Mountpoint != "" {
						inspectRow("Mountpoint", v.Mountpoint, true)
					}
					inspectRow("Created", formatTimeRFC3339(v.CreatedAt), false)

					ui.Box().Style(s.Height(6))
					sectionHeading("Used by", "box")
					if len(users) == 0 {
						typography.Caption("No loaded containers mount this volume.")
					} else {
						for _, ct := range users {
							c := ct
							name := displayContainerName(c)
							dest := ""
							for _, m := range c.Mounts {
								if m.Name == v.Name {
									dest = m.Destination
									break
								}
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								button.Ghost(name, func() { a.openContainer(c.ID, name) }).
									Style(s.Height(22), s.Padding(1, 4), s.FontWeight(600), s.TextColor(s.Palette.Accent))
								if dest != "" {
									ui.Text(dest).Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
								}
								a.stateText(c.State)
							})
						}
					}

					if len(v.Labels) > 0 {
						ui.Box().Style(s.Height(6))
						sectionHeading("Labels", "tag")
						keys := make([]string, 0, len(v.Labels))
						for k := range v.Labels {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							inspectRow(k, v.Labels[k], true)
						}
					}
				})
			})
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, 12), s.Gap(6))
	})
}
