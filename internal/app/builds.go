package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/display"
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
func (a *App) RefreshBuilds() { a.refreshBuilds(false) }

func (a *App) refreshBuilds(quiet bool) {
	if quiet && a.buildsBusy {
		return
	}
	a.buildsSeq++
	seq := a.buildsSeq
	if a.engine == nil {
		if quiet {
			return
		}
		a.buildsState.Set(LoadError)
		a.buildsErr.Set("Docker is not configured: no engine is available.")
		a.buildsErrKind.Set(docker.KindUnavailable)
		a.buildsBusy = false
		a.invalidate()
		return
	}
	if !quiet {
		a.buildsState.Set(LoadLoading)
		a.buildsErr.Set("")
		a.invalidate()
	}
	a.buildsBusy = true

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
			a.buildsBusy = false
			if err != nil {
				if quiet && a.page.Get() != pageBuilds {
					return
				}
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
		if ord.Descending {
			i, j = j, i
		}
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
		DaemonWide:  true,
		Destructive: true,
		OnConfirm:   a.pruneBuilds,
	})
}

func (a *App) pruneBuilds() {
	if a.pruningBuilds.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	a.pruningBuilds.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		res, err := engine.PruneBuildCache(ctx)
		task.post(func() {
			a.pruningBuilds.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not prune build cache: %s", docker.UserMessage(err)), err: true})
			} else if res.Deleted == 0 && res.Reclaimed == 0 {
				a.notice.Set(notice{text: a.tr("No unused build cache to prune.")})
			} else {
				a.notice.Set(notice{text: a.trf("Pruned %s, reclaimed %s.", trPlural(a.lang.Peek(), res.Deleted, "build record", "build records", "条构建记录"), formatBytes(int64(res.Reclaimed)))})
			}
			a.selectedBuildID.Set("")
			a.RefreshBuilds()
		})
	})
}

// buildsView renders the OrbStack-inspired Builds / Build Cache view.
func (a *App) buildsView() {
	lang := a.lang.Peek()
	a.listToolbar("Builds", "hammer", a.buildFilter, a.buildsState, a.RefreshBuilds, func() {
		translatedDropdown("Build status", buildFilterOptions, a.buildStatusFilter, lang, nil).
			Key("builds-status-filter").
			Style(s.Width(96), s.MinWidth(84), s.Height(30), s.Padding(2, 6))
	}, func() {
		button.LoadingButton(tr(lang, "Prune"), a.pruningBuilds, a.askPruneBuilds).
			Key("builds-prune").
			Disabled(func() bool {
				return a.pruningBuilds.Get() || a.buildsState.Get() != LoadLoaded || len(a.builds.Get()) == 0
			})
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

	filtered := a.buildFilter.Get() != "" || (a.buildStatusFilter.Get() != "" && a.buildStatusFilter.Get() != buildFilterAll)
	totalSize := du.TotalSize
	if filtered || totalSize <= 0 {
		totalSize = 0
		for _, r := range rows {
			totalSize += r.Size
		}
	}
	caption := trPlural(lang, len(all), "build record", "build records", "条构建记录")
	if filtered {
		if lang == langZH {
			caption = fmt.Sprintf("%d / %s", len(rows), caption)
		} else {
			caption = fmt.Sprintf("%d of %s", len(rows), caption)
		}
	}
	caption += " " + trTotalSize(lang, totalSize)
	// Docker reports reclaimable space for the entire cache, not individual matches.
	if !filtered && du.Reclaimable > 0 {
		caption += fmt.Sprintf(tr(lang, " · %s reclaimable"), formatBytes(du.Reclaimable))
	}
	typography.Caption(caption).Style(s.NoShrink(true))

	if len(all) == 0 {
		listEmpty("hammer", tr(lang, "No build cache records"), tr(lang, "BuildKit layers and image build steps will appear here."), "", nil)
		return
	}
	if len(rows) == 0 {
		listEmpty("search", tr(lang, "No build records match the filter."), "", tr(lang, "Clear filter"), func() {
			a.buildFilter.Set("")
			a.buildStatusFilter.Set(buildFilterAll)
		})
		return
	}

	now := time.Now()
	cols := []ui.TableColumn{
		{Title: tr(lang, "Step / Description"), ID: "desc", MinWidth: 220, Sortable: true},
		{Title: tr(lang, "Type"), ID: "type", Width: 112, Sortable: true},
		{Title: tr(lang, "Status"), ID: "status", Width: 96},
		{Title: tr(lang, "Size"), ID: "size", Width: 84, Align: s.End, Sortable: true},
		{Title: tr(lang, "Used"), ID: "used", Width: 56, Align: s.End, Sortable: true},
		{Title: tr(lang, "Created"), ID: "created", Width: 120, Sortable: true},
	}
	appTable("Builds", a.listScroll[pageBuilds], rows, func(r build.CacheRecord) string { return r.ID }, cols, func(r build.CacheRecord, col int) {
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
				statusTag(tr(lang, "In Use"), display.BadgeSuccess)
			case rec.Shared:
				statusTag(tr(lang, "Shared"), display.BadgeWarning)
			default:
				statusTag(tr(lang, "Cached"), display.BadgeNeutral)
			}
		case 3:
			ui.Text(formatBytes(rec.Size)).Style(s.FontSize(12), s.FontFeatures("tnum"), s.SingleLine(true))
		case 4:
			ui.Text(fmt.Sprintf("%d×", rec.UsageCount)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
		case 5:
			rel := formatRelativeTime(rec.CreatedAt, now)
			ui.Text(rel).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(formatTime(rec.CreatedAt))
		}
	}, a.buildSort, a.selectedBuildID, nil, "used", "type").Style(s.Grow(1), s.Basis(0), s.MinHeight(0))

	// Detail drawer below the table when a build record is selected.
	ui.Dynamic(func() {
		selID := a.selectedBuildID.Get()
		if selID == "" {
			return
		}
		var found *build.CacheRecord
		for i := range rows {
			if rows[i].ID == selID {
				found = &rows[i]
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
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(144)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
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
				})
			})
		}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(4))
	})
}
