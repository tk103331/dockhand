package app

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/display"
	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/overlay"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/moby/moby/api/types/network"

	"dockhand/internal/docker"
)

var networkDriverOptions = []string{"bridge", "overlay", "macvlan", "none"}

// isBuiltinNetwork reports whether name is one of Docker's predefined networks
// that cannot be deleted (matching Kiri's BUILTIN_NETS).
func isBuiltinNetwork(name string) bool {
	switch name {
	case "bridge", "host", "none":
		return true
	}
	return false
}

// filteredNetworks returns networks matching the filter box.
func (a *App) filteredNetworks() []network.Summary {
	q := strings.ToLower(strings.TrimSpace(a.networkFilter.Get()))
	if q == "" {
		return a.networks.Get()
	}
	out := make([]network.Summary, 0, len(a.networks.Get()))
	for _, n := range a.networks.Get() {
		if strings.Contains(strings.ToLower(n.Name), q) ||
			strings.Contains(strings.ToLower(n.Driver), q) ||
			strings.Contains(strings.ToLower(n.Scope), q) ||
			strings.Contains(strings.ToLower(n.ID), q) ||
			strings.Contains(strings.ToLower(n.Labels[labelComposeProject]), q) || networkAddressMatches(n, q) {
			out = append(out, n)
		}
	}
	return out
}

func networkAddressMatches(n network.Summary, q string) bool {
	for _, cfg := range n.IPAM.Config {
		if (cfg.Subnet.IsValid() && strings.Contains(cfg.Subnet.String(), q)) ||
			(cfg.Gateway.IsValid() && strings.Contains(cfg.Gateway.String(), q)) {
			return true
		}
	}
	return false
}

// networksView draws the network list with search, create, prune and remove.
func (a *App) networksView() {
	lang := a.lang.Peek()
	a.listToolbar("Networks", "network", a.networkFilter, a.networksState, a.RefreshNetworks, nil, func() {
		button.LoadingButton(tr(lang, "Prune"), a.pruningNetworks, a.askPruneNetworks).
			Key("networks-prune").
			Disabled(func() bool {
				return a.pruningNetworks.Get() || a.networksState.Get() != LoadLoaded || !slices.ContainsFunc(a.networks.Get(), func(n network.Summary) bool { return !isBuiltinNetwork(n.Name) })
			})
		button.Solid(tr(lang, "Create network"), a.openNetworkCreateForm).Key("networks-create")
	})

	ui.Dynamic(func() {
		switch a.networksState.Get() {
		case LoadIdle:
			ui.Text(tr(lang, "Networks have not been loaded yet.")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadLoading:
			ui.Text(tr(lang, "Loading networks…")).Style(s.TextColor(s.Palette.TextMuted))
		case LoadError:
			a.errorState("Could not load networks", a.networksErr.Get(), a.networksErrKind.Get() == docker.KindUnavailable, a.retry(pageNetworks))
		case LoadLoaded:
			a.networkTable()
		}
	})
}

// networkTable renders the loaded networks as a table.
func (a *App) networkTable() {
	lang := a.lang.Peek()
	all := a.networks.Get()
	rows := a.sortedNetworks(a.filteredNetworks())
	label := trPlural(lang, len(all), "network", "networks", "个网络")
	if a.networkFilter.Get() != "" && len(all) > 0 {
		if lang == langZH {
			label = fmt.Sprintf("%d / %d 个网络", len(rows), len(all))
		} else {
			label = fmt.Sprintf("%d of %s", len(rows), label)
		}
	}
	var visibleIDs []string
	for _, n := range rows {
		if !isBuiltinNetwork(n.Name) {
			visibleIDs = append(visibleIDs, n.ID)
		}
	}
	a.tableControlBar(
		"nets-select-all",
		visibleIDs,
		a.selectedNetworks,
		label,
		"",
		a.bulkNetBusy,
		"Removing selected networks…",
		func() {
			bulkAction(tr(lang, "Remove selected"), "trash-2", "bulk-net-remove", true, a.askBulkRemoveNetworks)
			bulkAction(tr(lang, "Clear selection"), "x", "bulk-net-clear", false, func() { a.selectedNetworks.Set(map[string]bool{}) })
		},
	)
	if len(all) == 0 {
		listEmpty("network", tr(lang, "No networks"), tr(lang, "There are no networks on this Docker daemon."), "", nil)
		return
	}
	if len(rows) == 0 {
		listEmpty("search", tr(lang, "No networks match the filter."), "", tr(lang, "Clear filter"), func() { a.networkFilter.Set("") })
		return
	}

	cols := []ui.TableColumn{
		{Title: tr(lang, "Name"), ID: "name", MinWidth: 105, Sortable: true},
		{Title: tr(lang, "Driver"), ID: "driver", Width: 82, Sortable: true},
		{Title: tr(lang, "Scope"), ID: "scope", Width: 72, Sortable: true},
		{Title: tr(lang, "Subnet"), ID: "subnet", Width: 150},
		{Title: "ID", ID: "id", Width: 112},
		{Title: tr(lang, "Created"), ID: "created", Width: tableTimeWidth, Sortable: true},
		{Title: tr(lang, "Actions"), ID: "actions", Width: 78, Fixed: true},
	}
	appTable("Networks", a.listScroll[pageNetworks], rows, func(n network.Summary) string { return n.ID }, cols, func(n network.Summary, col int) {
		switch col {
		case 0:
			net := n
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.MaxWidth(s.Fill)).Children(func() {
				if !isBuiltinNetwork(net.Name) {
					ui.Dynamic(func() {
						sel := a.selectedNetworks.Get()[net.ID]
						glyph := "square"
						col := s.Palette.TextMuted
						if sel {
							glyph = "square-check"
							col = s.Palette.Accent
						}
						button.IconButton(fmt.Sprintf(tr(lang, "Select %s"), net.Name), glyph, func() { a.toggleNetworkSelected(net.ID) }).
							Key("net-sel:"+net.ID).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(col))
					})
				}
				button.Ghost(net.Name, func() { a.openNetwork(net.ID, net.Name) }).
					Key("net-open:"+net.ID).Label(fmt.Sprintf(tr(lang, "Inspect %s"), net.Name)).
					Style(s.Height(24), s.Padding(1, 3), s.Justify(s.Start), s.NoShrink(false), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.Overflow(s.ClipX)).
					Tooltip(fmt.Sprintf(tr(lang, "Inspect %s"), net.Name))
			})
		case 1:
			ui.Text(n.Driver).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 2:
			ui.Text(n.Scope).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 3:
			var subnets []string
			for _, cfg := range n.IPAM.Config {
				if cfg.Subnet.IsValid() {
					subnets = append(subnets, cfg.Subnet.String())
				}
			}
			subnet := strings.Join(subnets, ", ")
			if subnet == "" {
				subnet = "—"
			}
			ui.Text(subnet).Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(subnet)
		case 4:
			ui.Text(shortID(n.ID)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(n.ID)
		case 5:
			tableTimestamp(formatTime(n.Created))
		case 6:
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				copyNameAction(lang, "net-copy:"+n.ID, n.Name)
				if isBuiltinNetwork(n.Name) {
					return
				}
				ui.Dynamic(func() {
					if pending := a.pendingNetworks.Get()[n.ID]; pending != "" {
						ui.Text(tr(a.lang.Peek(), pending)+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						return
					}
					id, name := n.ID, n.Name
					a.actionButton(actionRemove, "net-remove:"+id, func() { a.askRemoveNetwork(id, name) })
				})
			})
		}
	}, a.networkSort, a.activeNetworkRow, func(n network.Summary) { a.openNetwork(n.ID, n.Name) }, "created", "id").Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (a *App) sortedNetworks(rows []network.Summary) []network.Summary {
	ord := a.networkSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]network.Summary(nil), rows...)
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
		case "scope":
			less = strings.ToLower(out[i].Scope) < strings.ToLower(out[j].Scope)
		case "created":
			less = out[i].Created.Before(out[j].Created)
		default:
			return false
		}
		return less
	})
	return out
}

func (a *App) toggleNetworkSelected(id string) {
	updateMap(a.selectedNetworks, func(m map[string]bool) {
		if m[id] {
			delete(m, id)
		} else {
			m[id] = true
		}
	})
}

func (a *App) selectedNetworkIDs() []string {
	sel := a.selectedNetworks.Get()
	if len(sel) == 0 {
		return nil
	}
	var out []string
	for _, n := range a.filteredNetworks() {
		if sel[n.ID] && !isBuiltinNetwork(n.Name) {
			out = append(out, n.ID)
		}
	}
	return out
}

func (a *App) askBulkRemoveNetworks() {
	ids := a.selectedNetworkIDs()
	if len(ids) == 0 {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf(a.tr("Remove %s?"), trPlural(a.lang.Peek(), len(ids), "network", "networks", "个网络")),
		Body:        "Selected custom networks will be deleted. Predefined networks are never removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeSelectedNetworks(ids) },
	})
}

func (a *App) bulkRemoveNetworks() {
	a.removeSelectedNetworks(a.selectedNetworkIDs())
}

func (a *App) removeSelectedNetworks(ids []string) {
	a.runBatch(pageNetworks, actionRemove, ids)
}

func (a *App) askRemoveNetwork(id, name string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf(a.tr("Remove network %q?"), name),
		Body:        "This deletes the network. Networks with active container endpoints cannot be removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   func() { a.removeNetwork(id, name) },
	})
}

func (a *App) removeNetwork(id, name string) {
	if _, busy := a.pendingNetworks.Get()[id]; busy {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	updateMap(a.pendingNetworks, func(m map[string]string) { m[id] = "Removing" })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.RemoveNetwork(ctx, id)
		task.post(func() {
			updateMap(a.pendingNetworks, func(m map[string]string) { delete(m, id) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not remove network %s: %s", name, docker.UserMessage(err)), err: true})
			} else {
				if a.page.Get() == pageNetworkDetail && a.netDetail.ID.Get() == id {
					a.leavePage()
					a.page.Set(pageNetworks)
					a.sidebarSel.Set(string(pageNetworks))
				}
				a.notice.Set(notice{text: a.trf("Removed network %s.", name)})
			}
			a.RefreshNetworks()
		})
	})
}

func (a *App) askPruneNetworks() {
	if a.pruningNetworks.Get() {
		return
	}
	a.confirm.Set(&Confirm{
		Title:       "Prune unused networks?",
		Body:        "Removes all custom networks not used by any container. Predefined networks are kept.",
		Buttons:     []string{"Cancel", "Prune"},
		DaemonWide:  true,
		Destructive: true,
		OnConfirm:   a.pruneNetworks,
	})
}

func (a *App) pruneNetworks() {
	if a.pruningNetworks.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: a.tr("Docker is not configured: no engine is available."), err: true})
		return
	}
	a.pruningNetworks.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		res, err := engine.PruneNetworks(ctx)
		task.post(func() {
			a.pruningNetworks.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not prune networks: %s", docker.UserMessage(err)), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: a.tr("No unused networks to prune.")})
			} else {
				a.notice.Set(notice{text: a.trf("Pruned %s.", trPlural(a.lang.Peek(), res.Deleted, "network", "networks", "个网络"))})
			}
			a.RefreshNetworks()
		})
	})
}

func (a *App) openNetworkCreateForm() {
	a.netCreateGen++
	f := &a.netCreate
	f.Name.Set("")
	f.Driver.Set("bridge")
	f.Internal.Set(false)
	f.Running.Set(false)
	f.Err.Set("")
	f.Open.Set(true)
	a.invalidate()
}

func (a *App) closeNetworkCreateForm() {
	if a.netCreate.Running.Get() {
		return
	}
	a.netCreate.Open.Set(false)
	a.netCreate.Err.Set("")
	a.invalidate()
}

func (a *App) createNetwork() {
	f := &a.netCreate
	if f.Running.Get() {
		return
	}
	name := strings.TrimSpace(f.Name.Get())
	if name == "" {
		f.Err.Set("A network name is required.")
		a.invalidate()
		return
	}
	if a.engine == nil {
		f.Err.Set("Docker is not configured: no engine is available.")
		a.invalidate()
		return
	}
	spec := docker.NetworkCreateSpec{
		Name:     name,
		Driver:   strings.TrimSpace(f.Driver.Get()),
		Internal: f.Internal.Get(),
	}
	a.netCreateGen++
	gen := a.netCreateGen
	f.Running.Set(true)
	f.Err.Set("")
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		_, err := engine.CreateNetwork(ctx, spec)
		task.post(func() {
			if gen != a.netCreateGen {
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
			a.notice.Set(notice{text: a.trf("Created network %s.", name)})
			a.RefreshNetworks()
		})
	})
}

func (a *App) networkCreateDialog() {
	lang := a.lang.Peek()
	f := &a.netCreate
	overlay.Modal(tr(lang, "Create network"), f.Open, overlay.ModalOptions{OnClose: func() {
		if f.Running.Get() {
			f.Open.Set(true)
			return
		}
		a.closeNetworkCreateForm()
	}}, func() {
		singleLine := s.Of(s.Width(s.Fill), s.Background(s.Palette.Background), s.Padding(8, 12))
		ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(3)).Children(func() {
			createField(tr(lang, "Network name"), func() {
				ui.TextInput(f.Name).Placeholder("e.g. app-net").OnSubmit(a.createNetwork).Key("net-create-name").
					Label("Network name").AutoFocus().Style(singleLine).Disabled(f.Running)
			})
			createField(tr(lang, "Driver"), func() {
				choice.Dropdown("Driver", networkDriverOptions, f.Driver).Key("net-create-driver").
					Style(s.Width(s.Fill), s.Height(32), s.Padding(2, 8)).Disabled(f.Running)
			})
			choice.Toggle(tr(lang, "Internal (restrict external access)"), f.Internal).Key("net-create-internal").Disabled(f.Running)
		})
		ui.Show(func() bool { return f.Err.Get() != "" }, func() {
			ui.Text(func() string { return tr(lang, f.Err.Get()) }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeNetworkCreateForm).Key("net-create-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Create"), f.Running, a.createNetwork).Key("net-create-submit").Disabled(f.Running)
		})
	})
}

func (a *App) openNetwork(id, name string) {
	a.netConnectSeq++
	a.netConnectTarget.Set("")
	a.netConnectBusy.Set(false)
	a.leavePage()
	a.detailRevision.Set(a.detailRevision.Peek() + 1)
	d := &a.netDetail
	d.ID.Set(id)
	d.Name.Set(name)
	d.Inspect.Set(network.Inspect{})
	d.Err.Set("")
	d.ErrKind.Set(docker.Kind(""))
	a.page.Set(pageNetworkDetail)
	a.sidebarSel.Set(string(pageNetworkDetail))
	a.notice.Set(notice{})
	a.refreshNetworkDetail()
}

func (a *App) backToNetworks() {
	a.netDetail.Seq++
	a.page.Set(pageNetworks)
	a.sidebarSel.Set(string(pageNetworks))
	a.notice.Set(notice{})
	a.RefreshNetworks()
}

func (a *App) refreshNetworkDetail() {
	d := &a.netDetail
	id := d.ID.Get()
	if id == "" {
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
		ins, err := engine.InspectNetwork(ctx, id)
		a.post(func() {
			if a.closed || seq != a.netDetail.Seq {
				return
			}
			if err != nil {
				a.netDetail.State.Set(LoadError)
				a.netDetail.Err.Set(docker.UserMessage(err))
				a.netDetail.ErrKind.Set(docker.KindOf(err))
				a.noteDaemonError(err)
				return
			}
			a.netDetail.Inspect.Set(ins)
			if ins.Name != "" {
				a.netDetail.Name.Set(ins.Name)
			}
			a.netDetail.State.Set(LoadLoaded)
			a.netDetail.Err.Set("")
		})
	})
}

func (a *App) networkDetailView() {
	lang := a.lang.Peek()
	d := &a.netDetail
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10)).Children(func() {
		button.IconLabel(tr(lang, "Back"), "arrow-left", a.backToNetworks)
		detailHeading(d.Name, "network")
		ui.Dynamic(func() {
			if d.State.Get() != LoadLoaded {
				return
			}
			ins := d.Inspect.Get()
			compact := compactWindow()
			ui.Show(func() bool { return !compact.Get() }, func() {
				if ins.Driver != "" {
					display.Badge(ins.Driver, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.MaxWidth(100))
				}
				if ins.Scope != "" {
					display.Badge(ins.Scope, display.BadgeOptions{Variant: display.BadgeNeutral}).Style(s.MaxWidth(96))
				}
			})
			if proj := strings.TrimSpace(ins.Labels[labelComposeProject]); proj != "" {
				a.projectLink("net-detail-compose:"+proj, proj)
			}
		})
		button.CopyButton(tr(lang, "Copy ID"), d.ID, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
		ui.Show(func() bool { return !isBuiltinNetwork(d.Name.Get()) }, func() {
			a.actionButton(actionRemove, "net-detail-remove", func() { a.askRemoveNetwork(d.ID.Get(), d.Name.Get()) }).Disabled(func() bool { return a.pendingNetworks.Get()[d.ID.Get()] != "" })
		})
		refreshButton(lang, func() bool { return d.State.Get() == LoadLoading }, a.refreshNetworkDetail)
	})

	ui.Dynamic(func() {
		switch d.State.Get() {
		case LoadIdle, LoadLoading:
			ui.Text(tr(lang, "Loading network details…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
			return
		case LoadError:
			a.errorState("Could not inspect network", d.Err.Get(), d.ErrKind.Get() == docker.KindUnavailable, func() {
				a.RefreshStatus()
				a.refreshNetworkDetail()
			})
			return
		}
		ins := d.Inspect.Get()
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				// Card 1: Basic network metadata, IPAM configuration, and flags.
				layout.Panel(func() {
					a.sectionHeading("Network details", "network")
					inspectRow(tr(lang, "Name"), ins.Name, false)
					inspectRow("ID", ins.ID, true)
					inspectRow(tr(lang, "Driver"), ins.Driver, false)
					inspectRow(tr(lang, "Scope"), ins.Scope, false)
					if !ins.Created.IsZero() {
						inspectRow(tr(lang, "Created"), formatTime(ins.Created), false)
					}

					if len(ins.IPAM.Config) > 0 {
						ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(3, 0), s.Background(s.Palette.Border.Alpha(0.6)))
						for _, cfg := range ins.IPAM.Config {
							if cfg.Subnet.IsValid() {
								inspectRow(tr(lang, "Subnet"), cfg.Subnet.String(), true)
							}
							if cfg.Gateway.IsValid() {
								inspectRow(tr(lang, "Gateway"), cfg.Gateway.String(), true)
							}
							if cfg.IPRange.IsValid() {
								inspectRow(tr(lang, "IP Range"), cfg.IPRange.String(), true)
							}
						}
					}

					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(3, 0), s.Background(s.Palette.Border.Alpha(0.6)))
					boolLabel := func(v bool) (string, display.BadgeVariant) {
						if v {
							return tr(lang, "On"), display.BadgeSuccess
						}
						return tr(lang, "Off"), display.BadgeNeutral
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Center), s.Wrap(true)).Children(func() {
						for _, flag := range []struct {
							name string
							val  bool
						}{
							{tr(lang, "Internal"), ins.Internal},
							{"IPv6", ins.EnableIPv6},
							{tr(lang, "Attachable"), ins.Attachable},
						} {
							lbl, variant := boolLabel(flag.val)
							ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
								typography.Caption(flag.name).Style(s.SingleLine(true))
								display.Badge(lbl, display.BadgeOptions{Variant: variant}).Style(s.Padding(1, 6))
							})
						}
					})
				}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(6))

				// Card 2: Connected containers in an aligned table + Connect input.
				layout.Panel(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						a.sectionHeading("Connected containers", "box")
						display.Badge(fmt.Sprintf("%d", len(ins.Containers)), display.BadgeOptions{Variant: display.BadgeNeutral})
					})
					if len(ins.Containers) == 0 {
						typography.Caption(tr(lang, "No containers are connected to this network."))
					} else {
						cids := make([]string, 0, len(ins.Containers))
						for cid := range ins.Containers {
							cids = append(cids, cid)
						}
						sort.Slice(cids, func(i, j int) bool {
							return ins.Containers[cids[i]].Name < ins.Containers[cids[j]].Name
						})
						netID := ins.ID
						ui.Column().Style(s.Width(s.Fill), s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border.Alpha(0.6)), s.Overflow(s.Clip)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(6, 10), s.Align(s.Center), s.BorderColor(s.Palette.Border.Alpha(0.6)), s.BorderWidth(0, 0, 1, 0)).Children(func() {
								typography.Caption(tr(lang, "Container")).Style(s.Grow(1), s.Basis(0), s.FontWeight(600))
								typography.Caption("IPv4").Style(s.Width(156), s.NoShrink(true), s.FontWeight(600))
								typography.Caption("MAC").Style(s.Width(148), s.NoShrink(true), s.FontWeight(600))
								typography.Caption(tr(lang, "Actions")).Style(s.Width(48), s.NoShrink(true), s.FontWeight(600), s.TextAlign(s.End))
							})
							for i, cid := range cids {
								id := cid
								ep := ins.Containers[id]
								name := ep.Name
								if name == "" {
									name = shortID(id)
								}
								ipv4 := "—"
								if ep.IPv4Address.IsValid() {
									ipv4 = ep.IPv4Address.String()
								}
								mac := "—"
								if len(ep.MacAddress) > 0 {
									mac = ep.MacAddress.String()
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
										inlineLink("net-ctr:"+id, name, "Open "+name, func() { a.openContainer(id, name) })
									})
									ui.Text(ipv4).Selectable().Style(s.Width(156), s.NoShrink(true), s.Font("monospace"), s.FontSize(11.5), s.SingleLine(true), s.Ellipsis("…")).Tooltip(ipv4)
									ui.Text(mac).Selectable().Style(s.Width(148), s.NoShrink(true), s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")).Tooltip(mac)
									ui.Row().Style(s.Width(48), s.NoShrink(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
										button.IconButton(tr(lang, "Disconnect"), "unlink", func() { a.disconnectFromNetwork(netID, id, name) }).
											Key("net-disc:"+id).Disabled(a.netConnectBusy).
											Style(s.Size(24, 24), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(s.Palette.Danger)).
											Tooltip(tr(lang, "Disconnect"))
									})
								})
							}
						})
					}

					// Connect an existing container to this network.
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(4, 0, 0, 0)).Children(func() {
						ui.TextInput(a.netConnectTarget).Placeholder(tr(lang, "Container name or ID to connect")).
							OnSubmit(func() { a.connectToNetwork(ins.ID) }).
							Key("net-connect-target").Label("Connect container").
							Style(s.Grow(1), s.Basis(0), s.MaxWidth(300), s.Background(s.Palette.Background), s.Padding(6, 10)).
							Disabled(a.netConnectBusy)
						button.LoadingButton(tr(lang, "Connect"), a.netConnectBusy, func() { a.connectToNetwork(ins.ID) }).
							Key("net-connect-btn").Disabled(a.netConnectBusy)
					})
				}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))

				// Card 3: Driver options (when present).
				if len(ins.Options) > 0 {
					optKeys := make([]string, 0, len(ins.Options))
					for k := range ins.Options {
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
								inspectKVRow(k, ins.Options[k], i > 0)
							}
						})
					}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))
				}

				// Card 4: Labels (wide key column + selectable values).
				if len(ins.Labels) > 0 {
					keys := make([]string, 0, len(ins.Labels))
					for k := range ins.Labels {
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
								inspectKVRow(k, ins.Labels[k], i > 0)
							}
						})
					}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 14), s.Gap(8))
				}
			})
		})
	})
}

func (a *App) connectToNetwork(networkID string) {
	if a.netConnectBusy.Get() || a.engine == nil {
		return
	}
	target := strings.TrimSpace(a.netConnectTarget.Get())
	if target == "" {
		a.notice.Set(notice{text: a.tr("Enter a container name or ID to connect."), err: true})
		return
	}
	revision := a.detailRevision.Peek()
	a.netConnectSeq++
	seq := a.netConnectSeq
	a.netConnectBusy.Set(true)
	a.notice.Set(notice{})
	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.NetworkConnect(ctx, networkID, target)
		task.post(func() {
			if seq == a.netConnectSeq {
				a.netConnectBusy.Set(false)
			}
			stillViewing := a.page.Peek() == pageNetworkDetail && a.netDetail.ID.Peek() == networkID && revision == a.detailRevision.Peek()
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not connect %s: %s", target, docker.UserMessage(err)), err: true})
				return
			}
			a.notice.Set(notice{text: a.trf("Connected %s to network.", target)})
			if stillViewing {
				a.netConnectTarget.Set("")
				a.refreshNetworkDetail()
			} else if a.page.Peek() == pageNetworks {
				a.RefreshNetworks()
			}
		})
	})
}

func (a *App) disconnectFromNetwork(networkID, containerID, name string) {
	if a.netConnectBusy.Get() || a.engine == nil {
		return
	}
	revision := a.detailRevision.Peek()
	a.netConnectSeq++
	seq := a.netConnectSeq
	a.netConnectBusy.Set(true)
	a.notice.Set(notice{})
	engine := a.engine
	timeout := a.timeout
	a.runDaemonTask(func(task daemonTask) {
		ctx, cancel := context.WithTimeout(task.ctx, timeout)
		defer cancel()
		err := engine.NetworkDisconnect(ctx, networkID, containerID, false)
		task.post(func() {
			if seq == a.netConnectSeq {
				a.netConnectBusy.Set(false)
			}
			stillViewing := a.page.Peek() == pageNetworkDetail && a.netDetail.ID.Peek() == networkID && revision == a.detailRevision.Peek()
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: a.trf("Could not disconnect %s: %s", name, docker.UserMessage(err)), err: true})
				return
			}
			a.notice.Set(notice{text: a.trf("Disconnected %s from network.", name)})
			if stillViewing {
				a.refreshNetworkDetail()
			} else if a.page.Peek() == pageNetworks {
				a.RefreshNetworks()
			}
		})
	})
}
