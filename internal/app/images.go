package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

// imagesView draws the image list with its filter, prune and remove actions.
func (a *App) imagesView() {
	listToolbar("Images", a.imageFilter, a.imagesState, a.RefreshImages, func() {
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
	rows := a.filteredImageRows()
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

	tagWidth, createdWidth, actionsWidth := float32(110), float32(172), float32(96)
	if compact {
		tagWidth, createdWidth, actionsWidth = 74, 98, 72
	}
	cols := []ui.TableColumn{
		{Title: "Repository", MinWidth: 110},
		{Title: "Tag", Width: tagWidth},
		{Title: "ID", Width: 104},
		{Title: "Size", Width: 86, Align: s.End},
		{Title: "Created", Width: createdWidth},
		{Title: "Actions", Width: actionsWidth, Fixed: true},
	}
	data.DataTable("Images", rows, func(r imageRow) string { return r.ref }, cols, func(r imageRow, col int) {
		switch col {
		case 0:
			ui.Text(r.repo).Style(s.FontSize(12.5), s.FontWeight(550), s.SingleLine(true), s.Ellipsis("…")).Tooltip(r.repo)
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
				actionButton(compact, actionRemove, "img-remove:"+ref, func() { a.askRemoveImage(ref) })
			})
		}
	}, data.DataTableOptions[string]{}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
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
