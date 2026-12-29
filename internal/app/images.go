package app

import (
	"context"
	"fmt"
	"strings"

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
	for _, im := range imgs {
		if len(im.RepoTags) == 0 {
			rows = append(rows, imageRow{img: im, repo: "<none>", tag: "<none>", ref: im.ID})
			continue
		}
		for _, rt := range im.RepoTags {
			repo, tag := splitRepoTag(rt)
			rows = append(rows, imageRow{img: im, repo: repo, tag: tag, ref: rt})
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
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text("Images").Style(s.FontSize(20), s.FontWeight(s.Bold), s.SingleLine(true))
		ui.Spacer()
		ui.SearchField(a.imageFilter).Placeholder("Filter images").Label("Filter images").Style(s.Width(220))
		ui.Show(func() bool { return a.imagesState.Get() == LoadLoading || a.pruning.Get() }, func() {
			ui.Spinner().Style(s.Width(14), s.Height(14))
		})
		prune := ui.Button("Prune").OnClick(a.askPruneImages)
		prune.Disabled(func() bool { return a.pruning.Get() || a.imagesState.Get() != LoadLoaded })
		ui.Button("Refresh").OnClick(a.RefreshImages)
	})
	a.pullBar()

	ui.Dynamic(func() {
		switch a.imagesState.Get() {
		case LoadIdle:
			ui.Text("Images have not been loaded yet.").Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text("Loading images…").Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load images", a.imagesErr.Get(), a.imagesErrKind.Get() == docker.KindUnavailable, a.retry(pageImages))
		case LoadLoaded:
			a.imageTable()
		}
	})
}

// imageTable renders the loaded images as a table.
func (a *App) imageTable() {
	total := len(imageRowsOf(a.images.Get()))
	rows := a.filteredImageRows()
	label := plural(len(rows), "image", "images")
	if a.imageFilter.Get() != "" && total > 0 {
		label = fmt.Sprintf("%d of %s", len(rows), plural(total, "image", "images"))
	}
	ui.Text(label).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))

	if total == 0 {
		card := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16, 18), s.Gap(6), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		card.Children(func() {
			ui.Text("No images").Style(s.FontSize(14), s.FontWeight(600))
			ui.Text("There are no images on this Docker daemon. Pull one with docker pull, then press Refresh.").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		})
		return
	}

	if len(rows) == 0 {
		card := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(16, 18), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		card.Children(func() {
			ui.Text("No images match the filter.").Style(s.FontSize(13))
			ui.Button("Clear filter").Style(s.Height(24), s.Padding(2, 10)).OnClick(func() { a.imageFilter.Set("") })
		})
		return
	}

	cols := []ui.TableColumn{
		{Title: "Repository", MinWidth: 110},
		{Title: "Tag", Width: 110},
		{Title: "ID", Width: 104},
		{Title: "Size", Width: 86, Align: s.End},
		{Title: "Created", Width: 172},
		{Title: "Actions", Width: 96, Fixed: true},
	}
	ui.Table(rows, func(r imageRow) string { return r.ref }, cols, func(r imageRow, col int) {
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
			ui.Text(formatUnix(r.img.Created)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 5:
			ui.Dynamic(func() {
				if pending := a.pendingImg.Get()[r.ref]; pending != "" {
					ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					return
				}
				ref := r.ref
				a.smallActionButton(actionRemove, "img-remove:"+ref, true, func() { a.askRemoveImage(ref) })
			})
		}
	}).Style(s.Grow(1))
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
