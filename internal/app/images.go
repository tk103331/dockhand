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

const (
	imgFilterAll      = "All"
	imgFilterInUse    = "In Use"
	imgFilterUnused   = "Unused"
	imgFilterDangling = "Dangling"
)

var imageUsageFilterOptions = []string{imgFilterAll, imgFilterInUse, imgFilterUnused, imgFilterDangling}

func imageRowInUse(containers []container.Summary, r imageRow) bool {
	if r.img.Containers > 0 {
		return true
	}
	return len(imageUsers(containers, r.img.ID, r.ref)) > 0
}

// filteredImageRows returns the image rows matching the search and usage filters.
func (a *App) filteredImageRows() []imageRow {
	rows := imageRowsOf(a.images.Get())
	q := strings.ToLower(strings.TrimSpace(a.imageFilter.Get()))
	st := a.imageUsageFilter.Get()
	if q == "" && (st == "" || st == imgFilterAll) {
		return rows
	}
	ctrs := a.containers.Get()
	out := make([]imageRow, 0, len(rows))
	for _, r := range rows {
		switch st {
		case imgFilterInUse:
			if !imageRowInUse(ctrs, r) {
				continue
			}
		case imgFilterUnused:
			if imageRowInUse(ctrs, r) {
				continue
			}
		case imgFilterDangling:
			if r.repo != "<none>" {
				continue
			}
		}
		if q == "" ||
			strings.Contains(strings.ToLower(r.ref), q) ||
			strings.Contains(strings.ToLower(r.repo), q) ||
			strings.Contains(strings.ToLower(r.tag), q) ||
			strings.Contains(strings.ToLower(r.img.ID), q) {
			out = append(out, r)
		}
	}
	return out
}

// imagesView draws the image list with filter, usage filter, load, prune and pull dialog trigger.
func (a *App) imagesView() {
	lang := a.lang.Peek()
	a.listToolbar("Images", "layers", a.imageFilter, a.imagesState, a.RefreshImages, func() {
		translatedDropdown("Image usage", imageUsageFilterOptions, a.imageUsageFilter, lang, nil).
			Key("images-usage-filter").
			Style(s.Width(92), s.MinWidth(80), s.Height(30), s.Padding(2, 6))
	}, func() {
		button.LoadingButton(tr(lang, "Load .tar"), a.imgTransferBusy, a.loadImageTar).Key("images-load").Disabled(a.imgTransferBusy)
		button.LoadingButton(tr(lang, "Prune"), a.pruning, a.askPruneImages).Disabled(func() bool { return a.pruning.Get() || a.imagesState.Get() != LoadLoaded || len(a.images.Get()) == 0 })
		button.Solid(tr(lang, "Pull image"), a.openPullDialog).Key("images-open-pull")
	})
	a.pullStatusBanner()

	compact := compactTable()
	ui.Dynamic(func() {
		switch a.imagesState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Images have not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text(tr(lang, "Loading images…")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load images", a.imagesErr.Get(), a.imagesErrKind.Get() == docker.KindUnavailable, a.retry(pageImages))
		case LoadLoaded:
			a.imageTable(compact.Get())
		}
	})
}

// imageTable renders the loaded images as a table.
func (a *App) imageTable(compact bool) {
	lang := a.lang.Peek()
	allImgs := a.images.Get()
	total := len(imageRowsOf(allImgs))
	rows := a.sortedImageRows(a.filteredImageRows())
	ctrs := a.containers.Get()
	filtered := a.imageFilter.Get() != "" || (a.imageUsageFilter.Get() != "" && a.imageUsageFilter.Get() != imgFilterAll)
	label := trPlural(lang, len(rows), "image", "images", "个镜像")
	if filtered && total > 0 {
		if lang == langZH {
			label = fmt.Sprintf("%d / %d 个镜像", len(rows), total)
		} else {
			label = fmt.Sprintf("%d of %s", len(rows), plural(total, "image", "images"))
		}
	}
	var totalBytes int64
	// Several visible tags may point to the same image.
	seen := make(map[string]bool, len(rows))
	visibleRefs := make([]string, len(rows))
	for i, r := range rows {
		visibleRefs[i] = r.ref
		id := r.img.ID
		if id == "" {
			id = r.ref
		}
		if !seen[id] && r.img.Size > 0 {
			totalBytes += r.img.Size
			seen[id] = true
		}
	}
	extraMeta := ""
	if totalBytes > 0 {
		extraMeta = trTotalSize(lang, totalBytes)
	}
	a.tableControlBar(
		"imgs-select-all",
		visibleRefs,
		a.selectedImages,
		label,
		extraMeta,
		a.bulkImgBusy,
		"Removing selected images…",
		func() {
			bulkAction(tr(lang, "Remove selected"), "trash-2", "bulk-img-remove", true, a.askBulkRemoveImages)
			bulkAction(tr(lang, "Clear selection"), "x", "bulk-img-clear", false, func() { a.selectedImages.Set(map[string]bool{}) })
		},
	)

	if total == 0 {
		listEmpty("layers", tr(lang, "No images"), tr(lang, "Pull an image or load a local archive."), "", nil)
		return
	}

	if len(rows) == 0 {
		listEmpty("search", tr(lang, "No images match the filter."), "", tr(lang, "Clear filter"), func() {
			a.imageFilter.Set("")
			a.imageUsageFilter.Set(imgFilterAll)
		})
		return
	}

	repoMin := float32(140)
	tagWidth, statusWidth, idWidth, sizeWidth, createdWidth, actionsWidth := float32(94), float32(84), float32(112), float32(84), tableTimeWidth, float32(80)
	if compact {
		repoMin = 78
		tagWidth, statusWidth, idWidth, sizeWidth, createdWidth, actionsWidth = 70, 84, 112, 80, 72, 80
	}
	cols := []ui.TableColumn{
		{Title: tr(lang, "Repository"), ID: "repo", MinWidth: repoMin, Sortable: true},
		{Title: tr(lang, "Tag"), ID: "tag", Width: tagWidth, Sortable: true},
		{Title: tr(lang, "Status"), ID: "status", Width: statusWidth},
		{Title: "ID", ID: "id", Width: idWidth},
		{Title: tr(lang, "Size"), ID: "size", Width: sizeWidth, Align: s.End, Sortable: true},
		{Title: tr(lang, "Created"), ID: "created", Width: createdWidth, Sortable: true},
		{Title: tr(lang, "Actions"), ID: "actions", Width: actionsWidth, Fixed: true},
	}
	appTable("Images", a.listScroll[pageImages], rows, func(r imageRow) string { return r.ref }, cols, func(r imageRow, col int) {
		switch col {
		case 0:
			row := r
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.MaxWidth(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					sel := a.selectedImages.Get()[row.ref]
					glyph := "square"
					col := s.Palette.TextMuted
					if sel {
						glyph = "square-check"
						col = s.Palette.Accent
					}
					button.IconButton(fmt.Sprintf(tr(lang, "Select %s"), row.ref), glyph, func() { a.toggleImageSelected(row.ref) }).
						Key("img-sel:"+row.ref).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(col))
				})
				button.Ghost(row.repo, func() { a.openImage(row) }).
					Key("img-open:"+row.ref).Label(fmt.Sprintf(tr(lang, "Inspect %s"), row.ref)).
					Style(s.Height(24), s.Padding(1, 3), s.Justify(s.Start), s.NoShrink(false), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.Overflow(s.ClipX)).
					Tooltip(fmt.Sprintf(tr(lang, "Inspect %s"), row.ref))
			})
		case 1:
			ui.Text(r.tag).Style(s.FontSize(12), s.SingleLine(true), s.Ellipsis("…")).Tooltip(r.tag)
		case 2:
			if imageRowInUse(ctrs, r) {
				statusTag(tr(lang, "In Use"), display.BadgeSuccess)
			} else {
				statusTag(tr(lang, "Unused"), display.BadgeNeutral)
			}
		case 3:
			id := shortImageID(r.img.ID)
			ui.Text(id).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(r.img.ID)
		case 4:
			ui.Text(formatBytes(r.img.Size)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 5:
			tableTimestamp(formatUnix(r.img.Created))
		case 6:
			ui.Dynamic(func() {
				if pending := a.pendingImg.Get()[r.ref]; pending != "" {
					ui.Text(tr(a.lang.Peek(), pending)+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					return
				}
				ref := r.ref
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					a.actionButton("Run", "img-run:"+ref, func() { a.openCreateFormWithImage(ref) })
					a.actionButton(actionRemove, "img-remove:"+ref, func() { a.askRemoveImage(ref) })
				})
			})
		}
	}, a.imageSort, a.activeImageRow, a.openImage, "created").Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (a *App) sortedImageRows(rows []imageRow) []imageRow {
	ord := a.imageSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]imageRow(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		if ord.Descending {
			i, j = j, i
		}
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
	for _, r := range a.filteredImageRows() {
		if sel[r.ref] {
			out = append(out, r.ref)
		}
	}
	return out
}

func (a *App) askBulkRemoveImages() {
	refs := a.selectedImageRefs()
	if len(refs) == 0 {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf(a.tr("Remove %s?"), trPlural(a.lang.Peek(), len(refs), "image", "images", "个镜像")),
		Body:        "Selected images will be untagged and deleted unless used by a container.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeSelectedImages(refs) },
	})
}

func (a *App) bulkRemoveImages() {
	a.removeSelectedImages(a.selectedImageRefs())
}

func (a *App) removeSelectedImages(refs []string) {
	a.runBatch(pageImages, actionRemove, refs)
}

// askRemoveImage opens a confirmation before removing an image.
func (a *App) askRemoveImage(ref string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf(a.tr("Remove image %q?"), ref),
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
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	updateMap(a.pendingImg, func(m map[string]string) { m[ref] = "Removing" })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.RemoveImage(ctx, ref, docker.ImageRemoveOptions{})
		task.post(func() {
			updateMap(a.pendingImg, func(m map[string]string) { delete(m, ref) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not remove image %s: %s", ref, docker.UserMessage(err)), err: true})
			} else {
				if a.page.Peek() == pageImageDetail && a.imgDetail.Ref.Peek() == ref {
					a.leavePage()
					a.page.Set(pageImages)
					a.sidebarSel.Set(string(pageImages))
				}
				a.notice.Set(notice{text: a.trf("Removed image %s.", ref)})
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
		DaemonWide:  true,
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
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	a.pruning.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		res, err := engine.PruneImages(ctx)
		task.post(func() {
			a.pruning.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not prune images: %s", docker.UserMessage(err)), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: a.tr("No unused images to prune.")})
			} else {
				a.notice.Set(notice{text: a.trf("Pruned %s, reclaimed %s.", trPlural(a.lang.Peek(), res.Deleted, "image", "images", "个镜像"), formatBytes(int64(res.Reclaimed)))})
			}
			a.RefreshImages()
		})
	})
}

const (
	imgTabInfo   = "Info"
	imgTabLayers = "Layers"
	imgTabFiles  = "Files"
)

// openImage opens the Image Detail view and loads its inspect metadata and layer history.
func (a *App) openImage(r imageRow) {
	a.leavePage()
	a.detailRevision.Set(a.detailRevision.Peek() + 1)
	d := &a.imgDetail
	d.Tab.Set(imgTabInfo)
	d.Ref.Set(r.ref)
	d.ID.Set(r.img.ID)
	d.Inspect.Set(image.InspectResponse{})
	d.History.Set(nil)
	d.Err.Set("")
	d.ErrKind.Set(docker.Kind(""))
	a.syncImageFiles(true)
	a.page.Set(pageImageDetail)
	a.sidebarSel.Set(string(pageImageDetail))
	a.notice.Set(notice{})
	a.refreshImageDetail()
}

// Image files come from a live container. Keep using it across list refreshes
// until it stops, even if a newer container uses the same image.
func (a *App) syncImageFiles(opening bool) {
	d := &a.imgDetail
	f := &d.files
	cid := ""
	for _, ct := range imageUsers(a.containers.Peek(), d.ID.Peek(), d.Ref.Peek()) {
		if ct.State != container.StateRunning {
			continue
		}
		if !opening && ct.ID == f.ContainerID.Peek() {
			return
		}
		if cid == "" {
			cid = ct.ID
		}
	}
	if !opening && cid == f.ContainerID.Peek() {
		return
	}
	filter := f.Filter.Peek()
	f.reset(cid, "/", "")
	if !opening {
		f.Filter.Set(filter)
		if d.Tab.Peek() == imgTabFiles {
			a.loadResourceFiles(f, "/")
		}
	}
}

func (a *App) backToImages() {
	a.imgDetail.Seq++
	a.imgDetail.files.stop()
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

// Prefer immutable IDs when available. A tag can move to another image.
func imageUsers(containers []container.Summary, imgID, ref string) []container.Summary {
	var out []container.Summary
	for _, ct := range containers {
		matches := ref != "" && ct.Image == ref
		if imgID != "" && ct.ImageID != "" {
			matches = ct.ImageID == imgID
		}
		if matches {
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
	lang := a.lang.Peek()
	d := &a.imgDetail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		button.IconLabel(tr(lang, "Back"), "arrow-left", a.backToImages)
		detailHeading(d.Ref, "layers")
		button.Solid(tr(lang, "Run"), func() { a.openCreateFormWithImage(d.Ref.Get()) }).Key("img-detail-run")
		ui.Show(func() bool {
			r := d.Ref.Get()
			return r != "" && !strings.HasPrefix(r, "sha256:") && !strings.HasPrefix(r, "<none>")
		}, func() {
			secondaryAction(tr(lang, "Pull update"), "download", "img-detail-pull", func() {
				ref := d.Ref.Get()
				a.backToImages()
				a.pullRef.Set(ref)
				a.pullImage()
			})
		})
		secondaryAction(tr(lang, "Add tag"), "tag", "img-detail-tag", func() { a.openImageTagForm(d.Ref.Get()) })
		button.IconButton(tr(lang, "Save .tar"), "save", func() { a.saveImageTar(d.Ref.Get()) }).Key("img-detail-save").Tooltip(tr(lang, "Save .tar")).Style(s.Size(29)).Disabled(a.imgTransferBusy)
		refreshButton(lang, func() bool { return d.State.Get() == LoadLoading }, a.refreshImageDetail)
	})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(func() {
		typography.Caption(func() string { return tr(lang, "Image") + " " + shortImageID(d.ID.Get()) }).Style(s.SingleLine(true))
		ui.Spacer()
		button.CopyButton(tr(lang, "Copy ID"), d.ID, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
		a.actionButton(actionRemove, "img-detail-remove", func() { a.askRemoveImage(d.Ref.Get()) }).Disabled(func() bool { return a.pendingImg.Get()[d.Ref.Get()] != "" })
	})

	ui.Dynamic(func() {
		switch d.State.Get() {
		case LoadIdle, LoadLoading:
			ui.Text(tr(lang, "Loading image details…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			a.errorState("Could not inspect image", d.Err.Get(), d.ErrKind.Get() == docker.KindUnavailable, func() {
				a.RefreshStatus()
				a.refreshImageDetail()
			})
			return
		}
		translatedTabs("Image sections", []string{imgTabInfo, imgTabLayers, imgTabFiles}, d.Tab, lang).Style(s.NoShrink(true))
		ui.Watch(d.Tab.Get, func(tab, prev string) {
			if tab == imgTabFiles && d.files.State.Peek() == LoadIdle {
				a.loadResourceFiles(&d.files, "/")
			}
		})
		ui.DynamicOn(d.Tab.Get, func(tab string) {
			switch tab {
			case imgTabLayers:
				a.imageLayersSection()
			case imgTabFiles:
				a.resourceFilesView(
					"img-files",
					&d.files,
					tr(lang, "No running container for this image"),
					tr(lang, "Start a container using this image to browse its live filesystem."),
					tr(lang, "Run container"),
					func() { a.openCreateFormWithImage(d.Ref.Peek()) },
				)
			default:
				a.imageInfoSection()
			}
		})
	})
}

func (a *App) imageInfoSection() {
	lang := a.lang.Peek()
	d := &a.imgDetail
	ui.Dynamic(func() {
		ins := d.Inspect.Get()
		users := imageUsers(a.containers.Get(), ins.ID, d.Ref.Get())
		layout.Panel(func() {
			a.sectionHeading("Image details", "layers")
			ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
					inspectRow("ID", ins.ID, true)
					if len(ins.RepoTags) > 0 {
						inspectRow(tr(lang, "Tags"), strings.Join(ins.RepoTags, ", "), false)
					}
					platform := strings.Trim(ins.Os+"/"+ins.Architecture, "/")
					if ins.Variant != "" {
						platform += "/" + ins.Variant
					}
					if platform != "" {
						inspectRow(tr(lang, "Platform"), platform, false)
					}
					inspectRow(tr(lang, "Size"), formatBytes(ins.Size), false)
					inspectRow(tr(lang, "Created"), formatTimeRFC3339(ins.Created), false)
					if ins.Config != nil {
						if len(ins.Config.Entrypoint) > 0 {
							inspectRow(tr(lang, "Entrypoint"), strings.Join(ins.Config.Entrypoint, " "), true)
						}
						if len(ins.Config.Cmd) > 0 {
							inspectRow(tr(lang, "Command"), strings.Join(ins.Config.Cmd, " "), true)
						}
						if ins.Config.WorkingDir != "" {
							inspectRow(tr(lang, "Working dir"), ins.Config.WorkingDir, true)
						}
						user := strings.TrimSpace(ins.Config.User)
						if user == "" {
							user = "root"
						}
						inspectRow(tr(lang, "User"), user, false)
						if len(ins.Config.ExposedPorts) > 0 {
							ports := make([]string, 0, len(ins.Config.ExposedPorts))
							for p := range ins.Config.ExposedPorts {
								ports = append(ports, p)
							}
							sort.Strings(ports)
							inspectRow(tr(lang, "Exposed"), strings.Join(ports, ", "), true)
						}
					}

					ui.Box().Style(s.Height(6))
					a.sectionHeading("Used by", "box")
					if len(users) == 0 {
						typography.Caption(tr(lang, "No containers currently use this image."))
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
						a.sectionHeading("Environment", "key")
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
						a.sectionHeading("Labels", "tag")
						keys := make([]string, 0, len(ins.Config.Labels))
						for k := range ins.Config.Labels {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							inspectRow(k, ins.Config.Labels[k], true)
						}
					}
					if ins.Config != nil && len(ins.Config.Volumes) > 0 {
						ui.Box().Style(s.Height(6))
						a.sectionHeading("Volumes", "database")
						vols := make([]string, 0, len(ins.Config.Volumes))
						for vp := range ins.Config.Volumes {
							vols = append(vols, vp)
						}
						sort.Strings(vols)
						for _, vp := range vols {
							inspectRow(tr(lang, "Mount"), vp, true)
						}
					}
				})
			})
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, 12), s.Gap(6))
	})
}

// imageLayerStep is one chronological step (1..N, oldest first) in an image's
// build history.
type imageLayerStep struct {
	Num       int
	Command   string
	Size      int64
	Created   int64
	Comment   string
	Tags      []string
	IsBase    bool
	SizeRatio float32 // 0..1 relative to the largest layer in the image
}

type imageLayerSplit struct {
	Added      []imageLayerStep
	Base       []imageLayerStep
	AddedFS    int
	BaseFS     int
	TotalFS    int
	AddedSize  int64
	BaseSize   int64
	TotalSize  int64
	MaxLayerSz int64
}

// splitImageLayers converts Docker's newest-first ImageHistory slice into
// chronological steps and partitions earlier base-image layers from layers
// added in the target image.
func splitImageLayers(hist []image.HistoryResponseItem) imageLayerSplit {
	n := len(hist)
	if n == 0 {
		return imageLayerSplit{}
	}
	// Reverse into chronological order (1 = oldest base layer, N = newest).
	steps := make([]imageLayerStep, n)
	var maxSz int64
	for i := 0; i < n; i++ {
		h := hist[n-1-i]
		steps[i] = imageLayerStep{
			Num:     i + 1,
			Command: cleanLayerCmd(h.CreatedBy),
			Size:    h.Size,
			Created: h.Created,
			Comment: h.Comment,
			Tags:    h.Tags,
		}
		if h.Size > maxSz {
			maxSz = h.Size
		}
	}

	// Detect boundary between base image layers and layers added in this image:
	// 1. If a layer earlier than the final layer carries its own RepoTags (a
	//    tagged base image), everything up to and including it is base.
	// 2. Otherwise, if there is a significant timestamp jump (> 1 hour) between
	//    an earlier group of layers and the final build, treat the earlier
	//    layers as the base image.
	baseEnd := 0 // exclusive index into steps
	for i := 0; i < n-1; i++ {
		if len(steps[i].Tags) > 0 {
			baseEnd = i + 1
		}
	}
	if baseEnd == 0 && n >= 2 {
		// Look for the last timestamp gap > 1 hour before newer layers.
		for i := 1; i < n; i++ {
			if steps[i-1].Created > 0 && steps[i].Created > 0 && steps[i].Created-steps[i-1].Created >= 3600 {
				baseEnd = i
			}
		}
	}
	// Don't mark everything as base.
	if baseEnd >= n {
		baseEnd = 0
	}

	var res imageLayerSplit
	res.MaxLayerSz = maxSz
	for i := range steps {
		if maxSz > 0 && steps[i].Size > 0 {
			ratio := float32(steps[i].Size) / float32(maxSz)
			if ratio < 0.04 {
				ratio = 0.04
			}
			steps[i].SizeRatio = ratio
		}
		if i < baseEnd {
			steps[i].IsBase = true
			res.Base = append(res.Base, steps[i])
			res.BaseSize += steps[i].Size
			if steps[i].Size > 0 {
				res.BaseFS++
			}
		} else {
			res.Added = append(res.Added, steps[i])
			res.AddedSize += steps[i].Size
			if steps[i].Size > 0 {
				res.AddedFS++
			}
		}
		res.TotalSize += steps[i].Size
		if steps[i].Size > 0 {
			res.TotalFS++
		}
	}
	return res
}

func (a *App) imageLayersSection() {
	d := &a.imgDetail
	ui.Dynamic(func() {
		hist := d.History.Get()
		ins := d.Inspect.Get()
		lang := a.lang.Get()
		if len(hist) == 0 {
			listEmpty("layers", tr(lang, "No layer history"), tr(lang, "The daemon did not report history for this image."), "", nil)
			return
		}
		sp := splitImageLayers(hist)
		totalSz := ins.Size
		if totalSz <= 0 {
			totalSz = sp.TotalSize
		}
		platform := strings.Trim(ins.Os+"/"+ins.Architecture, "/")
		if ins.Variant != "" {
			platform += "/" + ins.Variant
		}

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				// Top summary strip: total size, layer count, added size, platform.
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(2, 4), s.NoShrink(true)).Children(func() {
					ui.Text(formatBytes(totalSz)).Style(s.FontSize(12.5), s.FontWeight(650), s.FontFeatures("tnum"), s.SingleLine(true))
					ui.Text(fmt.Sprintf("%d %s", sp.TotalFS, tr(lang, "layers"))).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
					if len(sp.Base) > 0 && sp.AddedSize > 0 {
						ui.Text(fmt.Sprintf("%s %s", formatBytes(sp.AddedSize), tr(lang, "added in this image"))).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
					}
					ui.Spacer()
					if platform != "" {
						display.Badge(platform, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.Padding(1, 7))
					}
				})

				// Added in this image panel.
				if len(sp.Added) > 0 {
					a.imageLayerGroupPanel(
						tr(lang, "Added in this image"),
						fmt.Sprintf("%d %s · %s", sp.AddedFS, tr(lang, "layers"), formatBytes(sp.AddedSize)),
						sp.Added,
						s.Palette.Accent,
						lang,
					)
				}

				// From base image panel.
				if len(sp.Base) > 0 {
					a.imageLayerGroupPanel(
						tr(lang, "From base image"),
						fmt.Sprintf("%d %s · %s", sp.BaseFS, tr(lang, "layers"), formatBytes(sp.BaseSize)),
						sp.Base,
						s.Palette.TextMuted,
						lang,
					)
				}

				// Bottom "How it runs" runtime configuration panel.
				a.imageRuntimePanel(ins, lang)
			})
		})
	})
}

func (a *App) imageLayerGroupPanel(title, meta string, steps []imageLayerStep, barColor s.Color, lang string) {
	layout.Panel(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 0, 4, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			typography.Heading(title, 5).Style(s.SingleLine(true), s.FontWeight(600))
			ui.Spacer()
			typography.Caption(meta).Style(s.FontFeatures("tnum"), s.SingleLine(true))
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			for i, step := range steps {
				st := step
				rowBg := s.Transparent
				if i%2 == 1 {
					rowBg = s.Palette.Background.Alpha(0.45)
				}
				tip := st.Command
				if st.Created > 0 {
					tip += "\n" + formatUnix(st.Created)
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(5, 6), s.Radius(5), s.Background(rowBg)).Children(func() {
					ui.Text(fmt.Sprintf("%d", st.Num)).Style(s.Width(24), s.NoShrink(true), s.Font("monospace"), s.FontSize(11.5), s.TextAlign(s.End), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
					cmdColor := s.Palette.Text
					if st.Size <= 0 {
						cmdColor = s.Palette.TextMuted
					}
					ui.Text(st.Command).Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(cmdColor), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(tip)

					// Right column: size + proportional bar, or "Config" for 0-byte metadata steps.
					ui.Column().Style(s.Width(104), s.NoShrink(true), s.Align(s.End), s.Gap(3)).Children(func() {
						if st.Size > 0 {
							ui.Text(formatBytes(st.Size)).Style(s.FontSize(11.5), s.FontWeight(550), s.FontFeatures("tnum"), s.SingleLine(true))
							// Proportional size bar.
							ui.Row().Style(s.Width(104), s.Height(3), s.Radius(2), s.Background(s.Palette.Border.Alpha(0.5))).Children(func() {
								barW := float32(104) * st.SizeRatio
								if barW < 4 {
									barW = 4
								}
								ui.Box().Style(s.Width(barW), s.Height(3), s.Radius(2), s.Background(barColor))
							})
						} else {
							ui.Text(tr(lang, "Config")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						}
					})
				})
			}
		})
	}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(4))
}

func (a *App) imageRuntimePanel(ins image.InspectResponse, lang string) {
	layout.Panel(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(0, 0, 4, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			typography.Heading(tr(lang, "How it runs"), 5).Style(s.SingleLine(true), s.FontWeight(600))
			ui.Spacer()
			typography.Caption(tr(lang, "Image settings")).Style(s.SingleLine(true))
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			if ins.ID != "" {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					typography.Caption("ID").Style(s.Width(92), s.NoShrink(true), s.SingleLine(true))
					ui.Text(ins.ID).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.Basis(0)).Tooltip(ins.ID)
					button.CopyButton(tr(lang, "Copy"), ins.ID, button.CopyButtonOptions{}).Key("img-rt-copy-id").Style(s.Height(20), s.Padding(0, 6), s.FontSize(11))
				})
			}
			if ins.Config != nil {
				runParts := append([]string(nil), ins.Config.Entrypoint...)
				runParts = append(runParts, ins.Config.Cmd...)
				if len(runParts) > 0 {
					inspectRow(tr(lang, "Run"), strings.Join(runParts, " "), true)
				}
				if ins.Config.WorkingDir != "" {
					inspectRow(tr(lang, "Working dir"), ins.Config.WorkingDir, true)
				}
				user := strings.TrimSpace(ins.Config.User)
				if user == "" {
					user = "root"
				}
				inspectRow(tr(lang, "User"), user, false)
				if len(ins.Config.Env) > 0 {
					envs := append([]string(nil), ins.Config.Env...)
					sort.Strings(envs)
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
						typography.Caption(tr(lang, "Environment")).Style(s.Width(92), s.NoShrink(true), s.SingleLine(true))
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
							for _, kv := range envs {
								ui.Text(kv).Style(s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(kv)
							}
						})
					})
				}
			}
		})
	}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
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
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.ImageTag(ctx, src, dst)
		task.post(func() {
			if gen != a.imgTagGen {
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
			a.notice.Set(notice{text: a.trf("Tagged %s as %s.", src, dst)})
			a.RefreshImages()
			if a.page.Get() == pageImageDetail {
				a.refreshImageDetail()
			}
		})
	})
}

func (a *App) imageTagDialog() {
	lang := a.lang.Peek()
	f := &a.imgTag
	overlay.Modal(tr(lang, "Tag image"), f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeImageTagForm()
	}}, func() {
		singleLine := s.Of(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField(tr(lang, "Target repository:tag"), func() {
				ui.TextInput(f.Target).Placeholder("e.g. myrepo/app:v1").OnSubmit(a.tagImage).Key("img-tag-target").
					Label("Target tag").AutoFocus().Style(singleLine).Disabled(f.Running)
			})
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeImageTagForm).Key("img-tag-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Add tag"), f.Running, a.tagImage).Key("img-tag-submit").Disabled(f.Running)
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
	a.runDaemonTask(func(task daemonTask) {
		dst, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       a.tr("Save image archive"),
			DefaultPath: safeName,
		})
		if err != nil || strings.TrimSpace(dst) == "" {
			task.post(func() {
				a.imgTransferBusy.Set(false)
				if err != nil {
					a.notice.Set(notice{text: a.trf("Could not open save dialog: %s", err), err: true})
				}
			})
			return
		}
		rc, err := engine.ImageSave(task.ctx, []string{ref})
		if err != nil {
			task.post(func() {
				a.imgTransferBusy.Set(false)
				a.notice.Set(notice{text: a.trf("Could not export image: %s", docker.UserMessage(err)), err: true})
			})
			return
		}
		defer func() { _ = rc.Close() }()
		written, writeErr := saveExport(task.ctx, dst, rc)
		task.post(func() {
			a.imgTransferBusy.Set(false)
			if writeErr != nil {
				a.notice.Set(notice{text: a.trf("Could not save image archive: %s", writeErr), err: true})
			} else {
				a.notice.Set(notice{text: a.trf("Saved %s (%s) to %s.", ref, formatBytes(written), dst)})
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
	a.runDaemonTask(func(task daemonTask) {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title: a.tr("Load image archive (.tar)"),
		})
		if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			task.post(func() {
				a.imgTransferBusy.Set(false)
				if err != nil {
					a.notice.Set(notice{text: a.trf("Could not open file dialog: %s", err), err: true})
				}
			})
			return
		}
		f, openErr := os.Open(paths[0])
		if openErr != nil {
			task.post(func() {
				a.imgTransferBusy.Set(false)
				a.notice.Set(notice{text: a.trf("Could not open archive: %s", openErr), err: true})
			})
			return
		}
		msg, loadErr := engine.ImageLoad(task.ctx, f)
		_ = f.Close()
		task.post(func() {
			a.imgTransferBusy.Set(false)
			if loadErr != nil {
				a.noteDaemonError(loadErr)
				a.notice.Set(notice{text: a.trf("Could not load image archive: %s", docker.UserMessage(loadErr)), err: true})
				return
			}
			if msg == "" {
				msg = "Loaded image archive."
			}
			a.notice.Set(notice{text: a.tr(msg)})
			a.RefreshImages()
		})
	})
}
