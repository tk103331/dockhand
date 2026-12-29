package app

import (
	"context"
	"fmt"
	"strings"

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
	rows := imageRowsOf(a.images)
	q := strings.ToLower(strings.TrimSpace(a.imageFilter))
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
func (a *App) imagesView(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, "Images").FontSize(20).Bold().SingleLine()
		ui.Spacer(c)
		ui.SearchField(c, &a.imageFilter).Placeholder("Filter images").Label("Filter images").Width(220)
		if a.imagesState == LoadLoading || a.pruning {
			ui.Spinner(c).Size(14, 14)
		}
		prune := ui.Button(c, "Prune").OnClick(a.askPruneImages)
		prune.Disabled(a.pruning || a.imagesState != LoadLoaded)
		ui.Button(c, "Refresh").OnClick(a.RefreshImages)
	})
	a.pullBar(c)

	switch a.imagesState {
	case LoadIdle:
		ui.Text(c, "Images have not been loaded yet.").TextColor(t.TextMuted)
	case LoadLoading:
		ui.Text(c, "Loading images…").TextColor(t.TextMuted)
	case LoadError:
		a.errorState(c, "Could not load images", a.imagesErr, a.imagesErrKind == docker.KindUnavailable, a.retry(pageImages))
	case LoadLoaded:
		a.imageTable(c)
	}
}

// imageTable renders the loaded images as a table.
func (a *App) imageTable(c *ui.Context) {
	t := c.Theme()
	total := len(imageRowsOf(a.images))
	rows := a.filteredImageRows()
	label := plural(len(rows), "image", "images")
	if a.imageFilter != "" && total > 0 {
		label = fmt.Sprintf("%d of %s", len(rows), plural(total, "image", "images"))
	}
	ui.Text(c, label).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)

	if total == 0 {
		card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(6).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "No images").FontSize(14).FontWeight(600)
			ui.Text(c, "There are no images on this Docker daemon. Pull one with docker pull, then press Refresh.").FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}

	if len(rows) == 0 {
		card := ui.Column(c).FillWidth().Shrink(0).Padding(16, 18).Gap(8).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "No images match the filter.").FontSize(13)
			ui.Button(c, "Clear filter").Height(24).Padding(2, 10).OnClick(func() { a.imageFilter = "" })
		})
		return
	}

	cols := []ui.TableColumn{
		{Title: "Repository", MinWidth: 110},
		{Title: "Tag", Width: 110},
		{Title: "ID", Width: 104},
		{Title: "Size", Width: 86, Align: ui.End},
		{Title: "Created", Width: 172},
		{Title: "Actions", Width: 96, Fixed: true},
	}
	a.imageList.Key = func(i int) any { return rows[i].ref }
	a.imageList.Label = func(i int) string { return "image " + imageRef(rows[i].repo, rows[i].tag) }
	ui.Table(c, &a.imageList, cols, len(rows), func(row, col int) {
		r := rows[row]
		switch col {
		case 0:
			ui.Text(c, r.repo).FontSize(12.5).FontWeight(550).SingleLine().Ellipsis("…").Tooltip(r.repo)
		case 1:
			ui.Text(c, r.tag).FontSize(12).SingleLine().Ellipsis("…").Tooltip(r.tag)
		case 2:
			id := shortImageID(r.img.ID)
			ui.Text(c, id).FontSize(12).TextColor(t.TextMuted).SingleLine().Tooltip(r.img.ID)
		case 3:
			ui.Text(c, formatBytes(r.img.Size)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		case 4:
			ui.Text(c, formatUnix(r.img.Created)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		case 5:
			if pending := a.pendingImg[r.ref]; pending != "" {
				ui.Text(c, pending+"…").FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				return
			}
			ref := r.ref
			a.smallActionButton(c, actionRemove, "img-remove:"+ref, true, func() { a.askRemoveImage(ref) })
		}
	}).Grow(1)
}

// askRemoveImage opens a confirmation before removing an image.
func (a *App) askRemoveImage(ref string) {
	a.confirm = &Confirm{
		Title:       fmt.Sprintf("Remove image %q?", ref),
		Body:        "The image is untagged and its layers are deleted unless another tag or container uses them.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeImage(ref) },
	}
}

// removeImage deletes an image off the UI thread and refreshes the list.
func (a *App) removeImage(ref string) {
	if _, busy := a.pendingImg[ref]; busy {
		return
	}
	if a.engine == nil {
		a.notice = notice{text: "Docker is not configured: no engine is available.", err: true}
		return
	}
	a.pendingImg[ref] = "Removing"
	a.notice = notice{}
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
			delete(a.pendingImg, ref)
			if err != nil {
				a.noteDaemonError(err)
				a.notice = notice{text: fmt.Sprintf("Could not remove image %s: %s", ref, docker.UserMessage(err)), err: true}
			} else {
				a.notice = notice{text: "Removed image " + ref + "."}
			}
			a.RefreshImages()
		})
	})
}

// askPruneImages opens a confirmation before pruning dangling images.
func (a *App) askPruneImages() {
	if a.pruning {
		return
	}
	a.confirm = &Confirm{
		Title:       "Prune unused images?",
		Body:        "Removes dangling images that no container uses. This cannot be undone.",
		Buttons:     []string{"Cancel", "Prune"},
		Destructive: true,
		OnConfirm:   a.pruneImages,
	}
}

// pruneImages prunes dangling images off the UI thread and refreshes the list.
func (a *App) pruneImages() {
	if a.pruning {
		return
	}
	if a.engine == nil {
		a.notice = notice{text: "Docker is not configured: no engine is available.", err: true}
		return
	}
	a.pruning = true
	a.notice = notice{}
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
			a.pruning = false
			if err != nil {
				a.noteDaemonError(err)
				a.notice = notice{text: "Could not prune images: " + docker.UserMessage(err), err: true}
			} else if res.Deleted == 0 {
				a.notice = notice{text: "No unused images to prune."}
			} else {
				a.notice = notice{text: fmt.Sprintf("Pruned %s, reclaimed %s.", plural(res.Deleted, "image", "images"), formatBytes(int64(res.Reclaimed)))}
			}
			a.RefreshImages()
		})
	})
}
