package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/navigation"
	"github.com/ELY-Open-Source/CrychicUI/overlay"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"

	"dockhand/internal/docker"
)

// imageRow is one line of the image table: one per repository tag, or one
// untagged row for a dangling image.
type imageRow struct {
	img  image.Summary
	repo string
	tag  string
	ref  string // reference passed to RemoveImage: repo:tag, or the image ID
}

// imageRowsOf expands images into table rows.
func imageRowsOf(imgs []image.Summary) []imageRow {
	var rows []imageRow
	seen := make(map[string]bool, len(imgs)) // removal references double as table keys
	for _, im := range imgs {
		tagged := false
		for _, rt := range im.RepoTags {
			if rt == "<none>:<none>" { // Docker API 1.42 and earlier
				continue
			}
			tagged = true
			if seen[rt] {
				continue
			}
			seen[rt] = true
			repo, tag := splitRepoTag(rt)
			rows = append(rows, imageRow{img: im, repo: repo, tag: tag, ref: rt})
		}
		if !tagged && !seen[im.ID] {
			seen[im.ID] = true
			rows = append(rows, imageRow{img: im, repo: "<none>", tag: "<none>", ref: im.ID})
		}
	}
	return rows
}

// splitRepoTag splits "repo:tag" into its parts. A registry port such as
// "localhost:5000/app:latest" keeps its host in the repository.
func splitRepoTag(rt string) (repo, tag string) {
	colon := strings.LastIndex(rt, ":")
	if colon > strings.LastIndex(rt, "/") {
		return rt[:colon], rt[colon+1:]
	}
	return rt, "<none>"
}

// filteredImageRows returns the image rows matching the filter box.
func (a *App) filteredImageRows() []imageRow {
	rows := imageRowsOf(a.images.Get())
	q := strings.ToLower(strings.TrimSpace(a.imageFilter.Get()))
	if q == "" {
		return rows
	}
	out := make([]imageRow, 0, len(rows))
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.repo), q) ||
			strings.Contains(strings.ToLower(r.tag), q) ||
			strings.Contains(strings.ToLower(r.img.ID), q) {
			out = append(out, r)
		}
	}
	return out
}

// imagesView draws the image list with its filter, load, prune and remove actions.
func (a *App) imagesView() {
	listToolbar("Images", a.imageFilter, a.imagesState, a.RefreshImages, func() {
		button.LoadingButton("Load .tar", a.imgTransferBusy, a.loadImageTar).Key("images-load").Disabled(a.imgTransferBusy)
		button.LoadingButton("Prune", a.pruning, a.askPruneImages).Disabled(func() bool { return a.pruning.Get() || a.imagesState.Get() != LoadLoaded })
	})
	a.pullBar()

	compact := compactWindow()
	ui.Dynamic(func() {
		switch a.imagesState.Get() {
		case LoadIdle:
			ui.Text("Images have not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Loading images…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load images", a.imagesErr.Get(), a.imagesErrKind.Get() == docker.KindUnavailable, a.retry(pageImages))
		case LoadLoaded:
			a.imageTable(compact.Get())
		}
	})
}

// imageTable renders the loaded images as a table.
func (a *App) imageTable(compact bool) {
	total := len(imageRowsOf(a.images.Get()))
	rows := a.sortedImageRows(a.filteredImageRows())
	label := plural(len(rows), "image", "images")
	if a.imageFilter.Get() != "" && total > 0 {
		label = fmt.Sprintf("%d of %s", len(rows), plural(total, "image", "images"))
	}
	typography.Caption(label).Style(s.NoShrink(true))

	if total == 0 {
		feedback.EmptyState("layers", "No images", "Enter an image reference above and choose Pull.", "", nil)
		return
	}

	if len(rows) == 0 {
		feedback.EmptyState("search", "No images match the filter.", "", "Clear filter", func() { a.imageFilter.Set("") })
		return
	}

	a.bulkImagesBar()

	tagWidth, createdWidth, actionsWidth := float32(110), float32(160), float32(142)
	if compact {
		tagWidth, createdWidth, actionsWidth = 74, 92, 86
	}
	cols := []ui.TableColumn{
		{Title: "Repository", ID: "repo", MinWidth: 120, Sortable: true},
		{Title: "Tag", ID: "tag", Width: tagWidth, Sortable: true},
		{Title: "ID", ID: "id", Width: 104},
		{Title: "Size", ID: "size", Width: 86, Align: s.End, Sortable: true},
		{Title: "Created", ID: "created", Width: createdWidth, Sortable: true},
		{Title: "Actions", ID: "actions", Width: actionsWidth, Fixed: true},
	}
	data.DataTable("Images", rows, func(r imageRow) string { return r.ref }, cols, func(r imageRow, col int) {
		switch col {
		case 0:
			row := r
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.MaxWidth(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					sel := a.selectedImages.Get()[row.ref]
					glyph := "square"
					if sel {
						glyph = "square-check"
					}
					button.IconButton("Select "+row.ref, glyph, func() { a.toggleImageSelected(row.ref) }).
						Key("img-sel:"+row.ref).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent))
				})
				button.Ghost(row.repo, func() { a.openImage(row) }).
					Key("img-open:"+row.ref).Label("Inspect "+row.ref).
					Style(s.Height(24), s.Padding(1, 3), s.NoShrink(false), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.Overflow(s.ClipX)).
					Tooltip("Inspect " + row.ref)
			})
		case 1:
			ui.Text(r.tag).Style(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…")).Tooltip(r.tag)
		case 2:
			id := shortImageID(r.img.ID)
			ui.Text(id).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(r.img.ID)
		case 3:
			ui.Text(formatBytes(r.img.Size)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 4:
			created := formatUnix(r.img.Created)
			ui.Text(created).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(created)
		case 5:
			ui.Dynamic(func() {
				if pending := a.pendingImg.Get()[r.ref]; pending != "" {
					ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					return
				}
				ref := r.ref
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					actionButton(compact, "Run", "img-run:"+ref, func() { a.openCreateFormWithImage(ref) })
					actionButton(compact, actionRemove, "img-remove:"+ref, func() { a.askRemoveImage(ref) })
				})
			})
		}
	}, data.DataTableOptions[string]{Sort: a.imageSort}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (a *App) sortedImageRows(rows []imageRow) []imageRow {
	ord := a.imageSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]imageRow(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		var less bool
		switch ord.Column {
		case "repo":
			less = strings.ToLower(out[i].repo) < strings.ToLower(out[j].repo)
		case "tag":
			less = strings.ToLower(out[i].tag) < strings.ToLower(out[j].tag)
		case "size":
			less = out[i].img.Size < out[j].img.Size
		case "created":
			less = out[i].img.Created < out[j].img.Created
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

func (a *App) toggleImageSelected(ref string) {
	updateMap(a.selectedImages, func(m map[string]bool) {
		if m[ref] {
			delete(m, ref)
		} else {
			m[ref] = true
		}
	})
}

func (a *App) selectedImageRefs() []string {
	sel := a.selectedImages.Get()
	if len(sel) == 0 {
		return nil
	}
	var out []string
	for _, r := range imageRowsOf(a.images.Get()) {
		if sel[r.ref] {
			out = append(out, r.ref)
		}
	}
	return out
}

func (a *App) bulkImagesBar() {
	ui.Dynamic(func() {
		refs := a.selectedImageRefs()
		if len(refs) == 0 {
			return
		}
		busy := a.bulkImgBusy.Get()
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 10), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Accent.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.3))).Children(func() {
			display.Badge(fmt.Sprintf("%d selected", len(refs)), display.BadgeOptions{Variant: display.BadgeNeutral})
			ui.Spacer()
			if busy {
				typography.Caption("Removing selected images…")
				return
			}
			button.Destructive("Remove selected", a.askBulkRemoveImages).Key("bulk-img-remove").Style(s.Height(26), s.Padding(2, 8))
			button.Ghost("Clear", func() { a.selectedImages.Set(map[string]bool{}) }).Key("bulk-img-clear").Style(s.Height(26), s.Padding(2, 8))
		})
	})
}

func (a *App) askBulkRemoveImages() {
	refs := a.selectedImageRefs()
	if len(refs) == 0 {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove %s?", plural(len(refs), "image", "images")),
		Body:        "Selected images will be untagged and deleted unless used by a container.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   a.bulkRemoveImages,
	})
}

func (a *App) bulkRemoveImages() {
	if a.bulkImgBusy.Get() || a.engine == nil {
		return
	}
	refs := a.selectedImageRefs()
	if len(refs) == 0 {
		return
	}
	a.bulkImgBusy.Set(true)
	a.notice.Set(notice{})
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		var failed int
		var lastErr error
		for _, ref := range refs {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			err := engine.RemoveImage(ctx, ref, docker.ImageRemoveOptions{})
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
			a.bulkImgBusy.Set(false)
			a.selectedImages.Set(map[string]bool{})
			if failed > 0 {
				a.noteDaemonError(lastErr)
				a.notice.Set(notice{text: fmt.Sprintf("Could not remove %d of %s: %s", failed, plural(len(refs), "image", "images"), docker.UserMessage(lastErr)), err: true})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Removed %s.", plural(len(refs), "image", "images"))})
			}
			a.RefreshImages()
		})
	})
}

// askRemoveImage opens a confirmation before removing an image.
func (a *App) askRemoveImage(ref string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove image %q?", ref),
		Body:        "The image is untagged and its layers are deleted unless another tag or container uses them.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeImage(ref) },
	})
}

// removeImage deletes an image off the UI thread and refreshes the list.
func (a *App) removeImage(ref string) {
	if _, busy := a.pendingImg.Get()[ref]; busy {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	updateMap(a.pendingImg, func(m map[string]string) { m[ref] = "Removing" })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.RemoveImage(ctx, ref, docker.ImageRemoveOptions{})
		a.post(func() {
			if a.closed {
				return
			}
			updateMap(a.pendingImg, func(m map[string]string) { delete(m, ref) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: fmt.Sprintf("Could not remove image %s: %s", ref, docker.UserMessage(err)), err: true})
			} else {
				a.notice.Set(notice{text: "Removed image " + ref + "."})
			}
			a.RefreshImages()
		})
	})
}

// askPruneImages opens a confirmation before pruning dangling images.
func (a *App) askPruneImages() {
	if a.pruning.Get() {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       "Prune unused images?",
		Body:        "Removes dangling images that no container uses. This cannot be undone.",
		Buttons:     []string{"Cancel", "Prune"},
		Destructive: true,
		OnConfirm:   a.pruneImages,
	})
}

// pruneImages prunes dangling images off the UI thread and refreshes the list.
func (a *App) pruneImages() {
	if a.pruning.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	a.pruning.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := engine.PruneImages(ctx)
		a.post(func() {
			if a.closed {
				return
			}
			a.pruning.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: "Could not prune images: " + docker.UserMessage(err), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: "No unused images to prune."})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Pruned %s, reclaimed %s.", plural(res.Deleted, "image", "images"), formatBytes(int64(res.Reclaimed)))})
			}
			a.RefreshImages()
		})
	})
}

const (
	imgTabInfo   = "Info"
	imgTabLayers = "Layers"
)

// openImage opens the Image Detail view and loads its inspect metadata and layer history.
func (a *App) openImage(r imageRow) {
	a.stopPull()
	d := &a.imgDetail
	d.Tab.Set(imgTabInfo)
	d.Ref.Set(r.ref)
	d.ID.Set(r.img.ID)
	d.Inspect.Set(image.InspectResponse{})
	d.History.Set(nil)
	d.Err.Set("")
	d.ErrKind.Set(docker.Kind(""))
	a.page.Set(pageImageDetail)
	a.sidebarSel.Set(string(pageImageDetail))
	a.notice.Set(notice{})
	a.refreshImageDetail()
}

func (a *App) backToImages() {
	a.imgDetail.Seq++
	a.page.Set(pageImages)
	a.sidebarSel.Set(string(pageImages))
	a.notice.Set(notice{})
	a.RefreshImages()
}

func (a *App) refreshImageDetail() {
	d := &a.imgDetail
	target := d.ID.Get()
	if target == "" {
		target = d.Ref.Get()
	}
	if target == "" {
		return
	}
	d.Seq++
	seq := d.Seq
	if a.engine == nil {
		d.State.Set(LoadError)
		d.Err.Set("Docker is not configured: no engine is available.")
		d.ErrKind.Set(docker.KindUnavailable)
		return
	}
	d.State.Set(LoadLoading)
	d.Err.Set("")
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		ins, err := engine.ImageInspect(ctx, target)
		var hist []image.HistoryResponseItem
		if err == nil {
			hist, _ = engine.ImageHistory(ctx, target)
		}
		a.post(func() {
			if a.closed || seq != a.imgDetail.Seq {
				return
			}
			if err != nil {
				a.imgDetail.State.Set(LoadError)
				a.imgDetail.Err.Set(docker.UserMessage(err))
				a.imgDetail.ErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.imgDetail.Inspect.Set(ins)
			a.imgDetail.History.Set(hist)
			a.imgDetail.State.Set(LoadLoaded)
			a.imgDetail.Err.Set("")
		})
	})
}

// imageUsers returns the containers whose ImageID or Image matches imgID/ref.
func imageUsers(containers []container.Summary, imgID, ref string) []container.Summary {
	var out []container.Summary
	for _, ct := range containers {
		if (imgID != "" && ct.ImageID == imgID) || (ref != "" && ct.Image == ref) {
			out = append(out, ct)
		}
	}
	return out
}

// cleanLayerCmd trims Docker's legacy "/bin/sh -c #(nop) " prefix from a layer command.
func cleanLayerCmd(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	cmd = strings.TrimPrefix(cmd, "/bin/sh -c #(nop) ")
	cmd = strings.TrimPrefix(cmd, "/bin/sh -c ")
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return "—"
	}
	return cmd
}

func (a *App) imageDetailView() {
	d := &a.imgDetail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		button.IconLabel("Back", "arrow-left", a.backToImages)
		typography.Heading(d.Ref, 3).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.Ref)
		ui.Spacer()
		button.Solid("Run", func() { a.openCreateFormWithImage(d.Ref.Get()) }).Key("img-detail-run")
		button.IconLabel("Tag", "tag", func() { a.openImageTagForm(d.Ref.Get()) }).Key("img-detail-tag")
		button.IconLabel("Save .tar", "save", func() { a.saveImageTar(d.Ref.Get()) }).Key("img-detail-save").Disabled(a.imgTransferBusy)
		button.RefreshButton("Refresh", func() bool { return d.State.Get() == LoadLoading }, a.refreshImageDetail)
	})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		typography.Caption(func() string { return "Image " + shortImageID(d.ID.Get()) }).Style(s.SingleLine(true))
		ui.Spacer()
		button.CopyButton("Copy ID", d.ID, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
		actionButton(false, actionRemove, "img-detail-remove", func() {
			ref := d.Ref.Get()
			a.confirm.Set(&Confirm{
				Title:       fmt.Sprintf("Remove image %q?", ref),
				Body:        "The image is untagged and its layers are deleted unless another tag or container uses them.",
				Buttons:     []string{"Cancel", "Remove"},
				Destructive: true,
				OnConfirm: func() {
					a.removeImage(ref)
					a.backToImages()
				},
			})
		})
	})

	ui.Dynamic(func() {
		switch d.State.Get() {
		case LoadIdle, LoadLoading:
			ui.Text("Loading image details…").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			a.errorState("Could not inspect image", d.Err.Get(), d.ErrKind.Get() == docker.KindUnavailable, func() {
				a.RefreshStatus()
				a.refreshImageDetail()
			})
			return
		}
		navigation.UnderlineTabs("Image sections", []string{imgTabInfo, imgTabLayers}, d.Tab).Style(s.NoShrink(true))
		ui.DynamicOn(d.Tab.Get, func(tab string) {
			if tab == imgTabLayers {
				a.imageLayersSection()
			} else {
				a.imageInfoSection()
			}
		})
	})
}

func (a *App) imageInfoSection() {
	d := &a.imgDetail
	ui.Dynamic(func() {
		ins := d.Inspect.Get()
		users := imageUsers(a.containers.Get(), ins.ID, d.Ref.Get())
		layout.Panel(func() {
			sectionHeading("Image details", "layers")
			ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
					inspectRow("ID", ins.ID, true)
					if len(ins.RepoTags) > 0 {
						inspectRow("Tags", strings.Join(ins.RepoTags, ", "), false)
					}
					platform := strings.Trim(ins.Os+"/"+ins.Architecture, "/")
					if ins.Variant != "" {
						platform += "/" + ins.Variant
					}
					if platform != "" {
						inspectRow("Platform", platform, false)
					}
					inspectRow("Size", formatBytes(ins.Size), false)
					inspectRow("Created", formatTimeRFC3339(ins.Created), false)
					if ins.Config != nil {
						if len(ins.Config.Entrypoint) > 0 {
							inspectRow("Entrypoint", strings.Join(ins.Config.Entrypoint, " "), true)
						}
						if len(ins.Config.Cmd) > 0 {
							inspectRow("Command", strings.Join(ins.Config.Cmd, " "), true)
						}
						if ins.Config.WorkingDir != "" {
							inspectRow("Working dir", ins.Config.WorkingDir, true)
						}
						if len(ins.Config.ExposedPorts) > 0 {
							ports := make([]string, 0, len(ins.Config.ExposedPorts))
							for p := range ins.Config.ExposedPorts {
								ports = append(ports, p)
							}
							sort.Strings(ports)
							inspectRow("Exposed", strings.Join(ports, ", "), true)
						}
					}

					ui.Box().Style(s.Height(6))
					sectionHeading("Used by", "box")
					if len(users) == 0 {
						typography.Caption("No containers currently use this image.")
					} else {
						for _, ct := range users {
							c := ct
							name := displayContainerName(c)
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								button.Ghost(name, func() { a.openContainer(c.ID, name) }).
									Style(s.Height(22), s.Padding(1, 4), s.FontWeight(600), s.TextColor(s.Palette.Accent))
								a.stateText(c.State)
							})
						}
					}

					if ins.Config != nil && len(ins.Config.Env) > 0 {
						ui.Box().Style(s.Height(6))
						sectionHeading("Environment", "key")
						envs := append([]string(nil), ins.Config.Env...)
						sort.Strings(envs)
						for _, kv := range envs {
							k, v, ok := strings.Cut(kv, "=")
							if !ok {
								inspectRow(kv, "", true)
							} else {
								inspectRow(k, v, true)
							}
						}
					}

					if ins.Config != nil && len(ins.Config.Labels) > 0 {
						ui.Box().Style(s.Height(6))
						sectionHeading("Labels", "tag")
						keys := make([]string, 0, len(ins.Config.Labels))
						for k := range ins.Config.Labels {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							inspectRow(k, ins.Config.Labels[k], true)
						}
					}
				})
			})
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, 12), s.Gap(6))
	})
}

func (a *App) imageLayersSection() {
	ui.Dynamic(func() {
		hist := a.imgDetail.History.Get()
		if len(hist) == 0 {
			feedback.EmptyState("layers", "No layer history", "The daemon did not report history for this image.", "", nil)
			return
		}
		type layerRow struct {
			idx  int
			item image.HistoryResponseItem
		}
		rows := make([]layerRow, len(hist))
		for i, h := range hist {
			rows[i] = layerRow{idx: i, item: h}
		}
		cols := []ui.TableColumn{
			{Title: "#", Width: 44},
			{Title: "Instruction", MinWidth: 180},
			{Title: "Size", Width: 90, Align: s.End},
			{Title: "Created", Width: 164},
		}
		data.DataTable("Image layers", rows, func(r layerRow) int { return r.idx }, cols, func(r layerRow, col int) {
			switch col {
			case 0:
				ui.Text(fmt.Sprintf("%d", len(rows)-r.idx)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			case 1:
				cmd := cleanLayerCmd(r.item.CreatedBy)
				ui.Text(cmd).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(cmd)
			case 2:
				ui.Text(formatBytes(r.item.Size)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			case 3:
				ui.Text(formatUnix(r.item.Created)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		}, data.DataTableOptions[int]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
}

func (a *App) openImageTagForm(source string) {
	a.imgTagGen++
	f := &a.imgTag
	f.Source.Set(source)
	f.Target.Set(source)
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

func (a *App) closeImageTagForm() {
	if a.imgTag.Running.Get() {
		return
	}
	a.imgTag.Open.Set(false)
	a.imgTag.Err.Set("")
	a.invalidate()
}

func (a *App) tagImage() {
	f := &a.imgTag
	if f.Running.Get() {
		return
	}
	src := strings.TrimSpace(f.Source.Get())
	dst := strings.TrimSpace(f.Target.Get())
	if dst == "" {
		f.Err.Set("A target tag (e.g. repo:tag) is required.")
		a.invalidate()
		return
	}
	if a.engine == nil {
		f.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	a.imgTagGen++
	gen := a.imgTagGen
	f.Running.Set(true)
	f.Err.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.ImageTag(ctx, src, dst)
		a.post(func() {
			if a.closed || gen != a.imgTagGen {
				return
			}
			f.Running.Set(false)
			if err != nil {
				f.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			f.Open.Set(false)
			f.Err.Set("")
			a.notice.Set(notice{text: fmt.Sprintf("Tagged %s as %s.", src, dst)})
			a.RefreshImages()
			if a.page.Get() == pageImageDetail {
				a.refreshImageDetail()
			}
		})
	})
}

func (a *App) imageTagDialog() {
	f := &a.imgTag
	overlay.Modal("Tag image", f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeImageTagForm()
	}}, func() {
		singleLine := s.Of(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField("Target repository:tag", func() {
				ui.TextInput(f.Target).Placeholder("e.g. myrepo/app:v1").OnSubmit(a.tagImage).Key("img-tag-target").
					Label("Target tag").AutoFocus().Style(singleLine).Disabled(f.Running)
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(f.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost("Cancel", a.closeImageTagForm).Key("img-tag-cancel").Disabled(f.Running)
			button.LoadingButton("Tag", f.Running, a.tagImage).Key("img-tag-submit").Disabled(f.Running)
		})
	})
}

func (a *App) saveImageTar(ref string) {
	if a.imgTransferBusy.Get() || a.engine == nil || strings.TrimSpace(ref) == "" {
		return
	}
	safeName := strings.NewReplacer("/", "_", ":", "_").Replace(ref) + ".tar"
	a.imgTransferBusy.Set(true)
	engine := a.engine
	a.runAsync(func() {
		dst, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "Save image archive",
			DefaultPath: safeName,
		})
		if err != nil || strings.TrimSpace(dst) == "" {
			a.post(func() {
				if !a.closed {
					a.imgTransferBusy.Set(false)
					if err != nil {
						a.notice.Set(notice{text: "Could not open save dialog: " + err.Error(), err: true})
					}
				}
			})
			return
		}
		rc, err := engine.ImageSave(context.Background(), []string{ref})
		if err != nil {
			a.post(func() {
				if !a.closed {
					a.imgTransferBusy.Set(false)
					a.notice.Set(notice{text: "Could not export image: " + docker.UserMessage(err), err: true})
				}
			})
			return
		}
		defer func() { _ = rc.Close() }()
		f, createErr := os.Create(dst)
		var written int64
		var writeErr error
		if createErr != nil {
			writeErr = createErr
		} else {
			written, writeErr = io.Copy(f, rc)
			if cerr := f.Close(); writeErr == nil {
				writeErr = cerr
			}
			if writeErr != nil {
				_ = os.Remove(dst)
			}
		}
		a.post(func() {
			if a.closed {
				return
			}
			a.imgTransferBusy.Set(false)
			if writeErr != nil {
				a.notice.Set(notice{text: "Could not save image archive: " + writeErr.Error(), err: true})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Saved %s (%s) to %s.", ref, formatBytes(written), dst)})
			}
		})
	})
}

func (a *App) loadImageTar() {
	if a.imgTransferBusy.Get() || a.engine == nil {
		return
	}
	a.imgTransferBusy.Set(true)
	engine := a.engine
	a.runAsync(func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title: "Load image archive (.tar)",
		})
		if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			a.post(func() {
				if !a.closed {
					a.imgTransferBusy.Set(false)
					if err != nil {
						a.notice.Set(notice{text: "Could not open file dialog: " + err.Error(), err: true})
					}
				}
			})
			return
		}
		f, openErr := os.Open(paths[0])
		if openErr != nil {
			a.post(func() {
				if !a.closed {
					a.imgTransferBusy.Set(false)
					a.notice.Set(notice{text: "Could not open archive: " + openErr.Error(), err: true})
				}
			})
			return
		}
		msg, loadErr := engine.ImageLoad(context.Background(), f)
		_ = f.Close()
		a.post(func() {
			if a.closed {
				return
			}
			a.imgTransferBusy.Set(false)
			if loadErr != nil {
				a.noteDaemonError(loadErr)
				a.notice.Set(notice{text: "Could not load image archive: " + docker.UserMessage(loadErr), err: true})
				return
			}
			if msg == "" {
				msg = "Loaded image archive."
			}
			a.notice.Set(notice{text: msg})
			a.RefreshImages()
		})
	})
}
