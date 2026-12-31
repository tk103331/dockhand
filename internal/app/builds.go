package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/build"

	"dockhand/internal/docker"
)

const (
	buildFilterAll    = "All"
	buildFilterInUse  = "In Use"
	buildFilterUnused = "Unused"
	buildFilterShared = "Shared"
)

var buildFilterOptions = []string{buildFilterAll, buildFilterInUse, buildFilterUnused, buildFilterShared}

// RefreshBuilds loads Docker build cache records from system disk usage.
func (a *App) RefreshBuilds() {
	a.buildsSeq++
	seq := a.buildsSeq
	if a.engine == nil {
		a.buildsState.Set(LoadError)
		a.buildsErr.Set("Docker is not configured: no engine is available.")
		a.buildsErrKind.Set(docker.KindUnavailable)
		a.invalidate()
		return
	}
	a.buildsState.Set(LoadLoading)
	a.buildsErr.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		du, err := engine.DiskUsage(ctx)
		a.post(func() {
			if a.closed || seq != a.buildsSeq {
				return
			}
			if err != nil {
				a.buildsState.Set(LoadError)
				a.buildsErr.Set(docker.UserMessage(err))
				a.buildsErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.diskUsage.Set(du)
			items := append([]build.CacheRecord(nil), du.BuildCacheItems...)
			sort.SliceStable(items, func(i, j int) bool {
				return items[i].CreatedAt.After(items[j].CreatedAt)
			})
			a.builds.Set(items)
			a.buildsState.Set(LoadLoaded)
			a.buildsErr.Set("")
			a.buildsErrKind.Set(docker.Kind(""))
		})
	})
}

func (a *App) filteredBuilds() []build.CacheRecord {
	all := a.builds.Get()
	q := strings.ToLower(strings.TrimSpace(a.buildFilter.Get()))
	st := a.buildStatusFilter.Get()
	if q == "" && (st == "" || st == buildFilterAll) {
		return all
	}
	out := make([]build.CacheRecord, 0, len(all))
	for _, r := range all {
		switch st {
		case buildFilterInUse:
			if !r.InUse {
				continue
			}
		case buildFilterUnused:
			if r.InUse {
				continue
			}
		case buildFilterShared:
			if !r.Shared {
				continue
			}
		}
		if q == "" ||
			strings.Contains(strings.ToLower(r.Description), q) ||
			strings.Contains(strings.ToLower(r.Type), q) ||
			strings.Contains(strings.ToLower(r.ID), q) {
			out = append(out, r)
		}
	}
	return out
}

func (a *App) sortedBuilds(rows []build.CacheRecord) []build.CacheRecord {
	ord := a.buildSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]build.CacheRecord(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
		var less bool
		switch ord.Column {
		case "desc":
			less = strings.ToLower(out[i].Description) < strings.ToLower(out[j].Description)
		case "type":
			less = strings.ToLower(out[i].Type) < strings.ToLower(out[j].Type)
		case "size":
			less = out[i].Size < out[j].Size
		case "used":
			less = out[i].UsageCount < out[j].UsageCount
		case "created":
			less = out[i].CreatedAt.Before(out[j].CreatedAt)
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

func (a *App) askPruneBuilds() {
	if a.pruningBuilds.Get() {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       "Prune Docker build cache?",
		Body:        "Removes unused build cache records to reclaim disk space. Existing images and containers are kept.",
		Buttons:     []string{"Cancel", "Prune"},
		Destructive: true,
		OnConfirm:   a.pruneBuilds,
	})
}

func (a *App) pruneBuilds() {
	if a.pruningBuilds.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	a.pruningBuilds.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := engine.PruneBuildCache(ctx)
		a.post(func() {
			if a.closed {
				return
			}
			a.pruningBuilds.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: "Could not prune build cache: " + docker.UserMessage(err), err: true})
			} else if res.Deleted == 0 && res.Reclaimed == 0 {
				a.notice.Set(notice{text: "No unused build cache to prune."})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Pruned %s, reclaimed %s.", plural(res.Deleted, "build record", "build records"), formatBytes(int64(res.Reclaimed)))})
			}
			a.selectedBuildID.Set("")
			a.RefreshBuilds()
		})
	})
}

// buildsView renders the OrbStack-inspired Builds / Build Cache view.
func (a *App) buildsView() {
	lang := a.lang.Peek()
	a.listToolbar("Builds", a.buildFilter, a.buildsState, a.RefreshBuilds, func() {
		translatedDropdown("Build status", buildFilterOptions, a.buildStatusFilter, lang, nil).
			Key("builds-status-filter").
			Style(s.Width(96), s.MinWidth(84), s.Height(30), s.Padding(2, 6))
		button.LoadingButton(tr(lang, "Prune"), a.pruningBuilds, a.askPruneBuilds).
			Key("builds-prune").
			Disabled(func() bool { return a.pruningBuilds.Get() || a.buildsState.Get() != LoadLoaded })
	})

	ui.Dynamic(func() {
		switch a.buildsState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Build cache has not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text(tr(lang, "Loading build cache…")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load build cache", a.buildsErr.Get(), a.buildsErrKind.Get() == docker.KindUnavailable, a.retry(pageBuilds))
		case LoadLoaded:
			a.buildsTable()
		}
	})
}

func (a *App) buildsTable() {
	lang := a.lang.Peek()
	all := a.builds.Get()
	rows := a.sortedBuilds(a.filteredBuilds())
	du := a.diskUsage.Get().BuildCache

	var totalSize int64
	if du.TotalSize > 0 {
		totalSize = du.TotalSize
	} else {
		for _, r := range all {
			totalSize += r.Size
		}
	}
	var caption string
	if lang == langZH {
		caption = fmt.Sprintf("%d 条构建记录 · 共 %s", len(all), formatBytes(totalSize))
		if du.Reclaimable > 0 {
			caption += fmt.Sprintf(" · 可回收 %s", formatBytes(du.Reclaimable))
		}
		if a.buildFilter.Get() != "" || (a.buildStatusFilter.Get() != "" && a.buildStatusFilter.Get() != buildFilterAll) {
			caption = fmt.Sprintf("%d / %s", len(rows), caption)
		}
	} else {
		caption = fmt.Sprintf("%s · %s total", plural(len(all), "build record", "build records"), formatBytes(totalSize))
		if du.Reclaimable > 0 {
			caption += fmt.Sprintf(" · %s reclaimable", formatBytes(du.Reclaimable))
		}
		if a.buildFilter.Get() != "" || (a.buildStatusFilter.Get() != "" && a.buildStatusFilter.Get() != buildFilterAll) {
			caption = fmt.Sprintf("%d of %s", len(rows), caption)
		}
	}
	typography.Caption(caption).Style(s.NoShrink(true))

	if len(all) == 0 {
		feedback.EmptyState("hammer", tr(lang, "No build cache records"), "BuildKit layers and image build steps will appear here.", "", nil)
		return
	}
	if len(rows) == 0 {
		feedback.EmptyState("search", tr(lang, "No build records match the filter."), "", tr(lang, "Clear filter"), func() {
			a.buildFilter.Set("")
			a.buildStatusFilter.Set(buildFilterAll)
		})
		return
	}

	now := time.Now()
	cols := []ui.TableColumn{
		{Title: tr(lang, "Step / Description"), ID: "desc", MinWidth: 220, Sortable: true},
		{Title: tr(lang, "Type"), ID: "type", Width: 112, Sortable: true},
		{Title: tr(lang, "Status"), ID: "status", Width: 84},
		{Title: tr(lang, "Size"), ID: "size", Width: 84, Align: s.End, Sortable: true},
		{Title: tr(lang, "Used"), ID: "used", Width: 56, Align: s.End, Sortable: true},
		{Title: tr(lang, "Created"), ID: "created", Width: 120, Sortable: true},
	}
	data.DataTable("Builds", rows, func(r build.CacheRecord) string { return r.ID }, cols, func(r build.CacheRecord, col int) {
		rec := r
		switch col {
		case 0:
			desc := strings.TrimSpace(rec.Description)
			if desc == "" {
				desc = shortID(rec.ID)
			}
			button.Ghost(desc, func() {
				if a.selectedBuildID.Get() == rec.ID {
					a.selectedBuildID.Set("")
				} else {
					a.selectedBuildID.Set(rec.ID)
				}
			}).Key("build-open:"+rec.ID).
				Style(s.Height(24), s.Padding(1, 3), s.Font("monospace"), s.FontSize(11.5), s.Justify(s.Start), s.TextAlign(s.Start), s.TextColor(s.Palette.Accent), s.Width(s.Fill), s.Overflow(s.ClipX)).
				Tooltip(desc)
		case 1:
			ui.Text(rec.Type).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(rec.Type)
		case 2:
			switch {
			case rec.InUse:
				display.Badge(tr(lang, "In Use"), display.BadgeOptions{Variant: display.BadgeSuccess}).Style(s.AlignSelf(s.Center), s.Padding(1, 6))
			case rec.Shared:
				display.Badge(tr(lang, "Shared"), display.BadgeOptions{Variant: display.BadgeWarning}).Style(s.AlignSelf(s.Center), s.Padding(1, 6))
			default:
				display.Badge(tr(lang, "Cached"), display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.AlignSelf(s.Center), s.Padding(1, 6))
			}
		case 3:
			ui.Text(formatBytes(rec.Size)).Style(s.FontSize(12), s.FontFeatures("tnum"), s.SingleLine(true))
		case 4:
			ui.Text(fmt.Sprintf("%d×", rec.UsageCount)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
		case 5:
			rel := formatRelativeTime(rec.CreatedAt, now)
			ui.Text(rel).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(formatTime(rec.CreatedAt))
		}
	}, data.DataTableOptions[string]{Sort: a.buildSort}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))

	// Detail drawer below the table when a build record is selected.
	ui.Dynamic(func() {
		selID := a.selectedBuildID.Get()
		if selID == "" {
			return
		}
		var found *build.CacheRecord
		for i := range all {
			if all[i].ID == selID {
				found = &all[i]
				break
			}
		}
		if found == nil {
			return
		}
		rec := *found
		layout.Panel(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				a.sectionHeading("Build step details", "hammer")
				ui.Spacer()
				if rec.Description != "" {
					button.CopyButton(tr(lang, "Copy step"), rec.Description, button.CopyButtonOptions{}).Key("build-copy-desc").Style(s.Height(22), s.Padding(1, 8), s.FontSize(11.5))
				}
				button.Ghost(tr(lang, "Close"), func() { a.selectedBuildID.Set("") }).Key("build-detail-close").Style(s.Height(22), s.Padding(1, 8), s.FontSize(11.5))
			})
			inspectRow("ID", rec.ID, true)
			inspectRow(tr(lang, "Type"), rec.Type, false)
			inspectRow(tr(lang, "Size"), formatBytes(rec.Size), false)
			inspectRow(tr(lang, "Usage"), fmt.Sprintf("%d", rec.UsageCount), false)
			inspectRow(tr(lang, "Created"), formatTime(rec.CreatedAt), false)
			if rec.LastUsedAt != nil && !rec.LastUsedAt.IsZero() {
				inspectRow(tr(lang, "Last used"), formatTime(*rec.LastUsedAt), false)
			}
			if rec.Description != "" {
				inspectRow(tr(lang, "Step"), rec.Description, true)
			}
			if len(rec.Parents) > 0 {
				inspectRow(tr(lang, "Parents"), strings.Join(rec.Parents, ", "), true)
			}
		}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(4))
	})
}
