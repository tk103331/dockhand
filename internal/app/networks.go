package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/button"
	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/data"
	"github.com/ELY-Open-Source/CrychicUI/feedback"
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
			strings.Contains(strings.ToLower(n.ID), q) {
			out = append(out, n)
		}
	}
	return out
}

// networksView draws the network list with search, create, prune and remove.
func (a *App) networksView() {
	lang := a.lang.Peek()
	a.listToolbar("Networks", a.networkFilter, a.networksState, a.RefreshNetworks, func() {
		button.LoadingButton(tr(lang, "Prune"), a.pruningNetworks, a.askPruneNetworks).
			Key("networks-prune").
			Disabled(func() bool { return a.pruningNetworks.Get() || a.networksState.Get() != LoadLoaded })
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
		func() int { return len(a.selectedNetworkIDs()) },
		a.bulkNetBusy,
		"Removing selected networks…",
		func() {
			button.Destructive(tr(lang, "Remove selected"), a.askBulkRemoveNetworks).Key("bulk-net-remove").Style(s.Height(26), s.AlignSelf(s.Center), s.Padding(2, 10), s.FontSize(11.5))
			button.Ghost(tr(lang, "Clear"), func() { a.selectedNetworks.Set(map[string]bool{}) }).Key("bulk-net-clear").Style(s.Height(26), s.AlignSelf(s.Center), s.Padding(2, 8), s.FontSize(11.5))
		},
	)
	if len(all) == 0 {
		feedback.EmptyState("network", tr(lang, "No networks"), tr(lang, "There are no networks on this Docker daemon."), "", nil)
		return
	}
	if len(rows) == 0 {
		feedback.EmptyState("search", tr(lang, "No networks match the filter."), "", tr(lang, "Clear filter"), func() { a.networkFilter.Set("") })
		return
	}

	cols := []ui.TableColumn{
		{Title: tr(lang, "Name"), ID: "name", MinWidth: 140, Sortable: true},
		{Title: tr(lang, "Driver"), ID: "driver", Width: 82, Sortable: true},
		{Title: tr(lang, "Scope"), ID: "scope", Width: 72, Sortable: true},
		{Title: tr(lang, "Subnet"), ID: "subnet", Width: 124},
		{Title: "ID", ID: "id", Width: 96},
		{Title: tr(lang, "Created"), ID: "created", Width: 152, Sortable: true},
		{Title: tr(lang, "Actions"), ID: "actions", Width: 84, Fixed: true},
	}
	data.DataTable("Networks", rows, func(n network.Summary) string { return n.ID }, cols, func(n network.Summary, col int) {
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
						button.IconButton("Select "+net.Name, glyph, func() { a.toggleNetworkSelected(net.ID) }).
							Key("net-sel:"+net.ID).Style(s.Size(20), s.BorderWidth(0), s.Background(s.Transparent), s.TextColor(col))
					})
				}
				button.Ghost(net.Name, func() { a.openNetwork(net.ID, net.Name) }).
					Key("net-open:"+net.ID).Label("Inspect "+net.Name).
					Style(s.Height(24), s.Padding(1, 3), s.NoShrink(false), s.FontWeight(550), s.TextColor(s.Palette.Accent), s.Grow(1), s.Basis(0), s.Overflow(s.ClipX)).
					Tooltip("Inspect " + net.Name)
			})
		case 1:
			ui.Text(n.Driver).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 2:
			ui.Text(n.Scope).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 3:
			subnet := "—"
			if len(n.IPAM.Config) > 0 && n.IPAM.Config[0].Subnet.IsValid() {
				subnet = n.IPAM.Config[0].Subnet.String()
			}
			ui.Text(subnet).Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(subnet)
		case 4:
			ui.Text(shortID(n.ID)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(n.ID)
		case 5:
			created := "—"
			if !n.Created.IsZero() {
				created = formatTime(n.Created)
			}
			ui.Text(created).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		case 6:
			if isBuiltinNetwork(n.Name) {
				ui.Text("—").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				return
			}
			ui.Dynamic(func() {
				if pending := a.pendingNetworks.Get()[n.ID]; pending != "" {
					ui.Text(pending+"…").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					return
				}
				id, name := n.ID, n.Name
				a.actionButton(false, actionRemove, "net-remove:"+id, func() { a.askRemoveNetwork(id, name) })
			})
		}
	}, data.DataTableOptions[string]{Sort: a.networkSort}).Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (a *App) sortedNetworks(rows []network.Summary) []network.Summary {
	ord := a.networkSort.Get()
	if ord.Column == "" || len(rows) < 2 {
		return rows
	}
	out := append([]network.Summary(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool {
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
		if ord.Descending {
			return !less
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
	for _, n := range a.networks.Get() {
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
		Title:       fmt.Sprintf("Remove %s?", plural(len(ids), "network", "networks")),
		Body:        "Selected custom networks will be deleted. Predefined networks are never removed.",
		Buttons:     []string{"Cancel", "Remove"},
		Destructive: true,
		OnConfirm:   a.bulkRemoveNetworks,
	})
}

func (a *App) bulkRemoveNetworks() {
	if a.bulkNetBusy.Get() || a.engine == nil {
		return
	}
	ids := a.selectedNetworkIDs()
	if len(ids) == 0 {
		return
	}
	a.bulkNetBusy.Set(true)
	a.notice.Set(notice{})
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		var failed int
		var lastErr error
		for _, id := range ids {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			err := engine.RemoveNetwork(ctx, id)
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
			a.bulkNetBusy.Set(false)
			a.selectedNetworks.Set(map[string]bool{})
			if failed > 0 {
				a.noteDaemonError(lastErr)
				a.notice.Set(notice{text: fmt.Sprintf("Could not remove %d of %s: %s", failed, plural(len(ids), "network", "networks"), docker.UserMessage(lastErr)), err: true})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Removed %s.", plural(len(ids), "network", "networks"))})
			}
			a.RefreshNetworks()
		})
	})
}

func (a *App) askRemoveNetwork(id, name string) {
	a.confirm.Set(&Confirm{
		Title:       fmt.Sprintf("Remove network %q?", name),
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
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	updateMap(a.pendingNetworks, func(m map[string]string) { m[id] = "Removing" })
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.RemoveNetwork(ctx, id)
		a.post(func() {
			if a.closed {
				return
			}
			updateMap(a.pendingNetworks, func(m map[string]string) { delete(m, id) })
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: fmt.Sprintf("Could not remove network %s: %s", name, docker.UserMessage(err)), err: true})
			} else {
				a.notice.Set(notice{text: "Removed network " + name + "."})
				if a.page.Get() == pageNetworkDetail && a.netDetail.ID.Get() == id {
					a.backToNetworks()
					return
				}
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
		Destructive: true,
		OnConfirm:   a.pruneNetworks,
	})
}

func (a *App) pruneNetworks() {
	if a.pruningNetworks.Get() {
		return
	}
	if a.engine == nil {
		a.notice.Set(notice{text: "Docker is not configured: no engine is available.", err: true})
		return
	}
	a.pruningNetworks.Set(true)
	a.notice.Set(notice{})
	a.invalidate()

	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		res, err := engine.PruneNetworks(ctx)
		a.post(func() {
			if a.closed {
				return
			}
			a.pruningNetworks.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: "Could not prune networks: " + docker.UserMessage(err), err: true})
			} else if res.Deleted == 0 {
				a.notice.Set(notice{text: "No unused networks to prune."})
			} else {
				a.notice.Set(notice{text: fmt.Sprintf("Pruned %s.", plural(res.Deleted, "network", "networks"))})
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
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		_, err := engine.CreateNetwork(ctx, spec)
		a.post(func() {
			if a.closed || gen != a.netCreateGen {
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
			a.notice.Set(notice{text: "Created network " + name + "."})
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
			ui.Text(f.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Width(s.Fill), s.LineHeight(1.35))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Align(s.Center), s.Gap(8)).Children(func() {
			button.Ghost(tr(lang, "Cancel"), a.closeNetworkCreateForm).Key("net-create-cancel").Disabled(f.Running)
			button.LoadingButton(tr(lang, "Create"), f.Running, a.createNetwork).Key("net-create-submit").Disabled(f.Running)
		})
	})
}

func (a *App) openNetwork(id, name string) {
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
		typography.Heading(d.Name, 3).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(d.Name)
		ui.Spacer()
		button.CopyButton(tr(lang, "Copy ID"), d.ID, button.CopyButtonOptions{}).Style(s.Height(24), s.Padding(1, 8), s.FontSize(11.5))
		ui.Show(func() bool { return !isBuiltinNetwork(d.Name.Get()) }, func() {
			a.actionButton(false, actionRemove, "net-detail-remove", func() { a.askRemoveNetwork(d.ID.Get(), d.Name.Get()) })
		})
		button.RefreshButton(tr(lang, "Refresh"), func() bool { return d.State.Get() == LoadLoading }, a.refreshNetworkDetail)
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
		layout.Panel(func() {
			a.sectionHeading("Network details", "network")
			ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
					inspectRow(tr(lang, "Name"), ins.Name, false)
					inspectRow("ID", ins.ID, true)
					inspectRow(tr(lang, "Driver"), ins.Driver, false)
					inspectRow(tr(lang, "Scope"), ins.Scope, false)
					if len(ins.IPAM.Config) > 0 {
						cfg := ins.IPAM.Config[0]
						if cfg.Subnet.IsValid() {
							inspectRow(tr(lang, "Subnet"), cfg.Subnet.String(), true)
						}
						if cfg.Gateway.IsValid() {
							inspectRow(tr(lang, "Gateway"), cfg.Gateway.String(), true)
						}
					}
					internal := tr(lang, "Off")
					if ins.Internal {
						internal = tr(lang, "On")
					}
					inspectRow(tr(lang, "Internal"), internal, false)
					ipv6 := tr(lang, "Off")
					if ins.EnableIPv6 {
						ipv6 = tr(lang, "On")
					}
					inspectRow("IPv6", ipv6, false)
					if !ins.Created.IsZero() {
						inspectRow(tr(lang, "Created"), formatTime(ins.Created), false)
					}

					ui.Box().Style(s.Height(6))
					a.sectionHeading("Connected containers", "box")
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
						for _, cid := range cids {
							id := cid
							ep := ins.Containers[id]
							name := ep.Name
							if name == "" {
								name = shortID(id)
							}
							var meta []string
							if ep.IPv4Address.IsValid() {
								meta = append(meta, ep.IPv4Address.String())
							}
							if len(ep.MacAddress) > 0 {
								meta = append(meta, ep.MacAddress.String())
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
								button.Ghost(name, func() { a.openContainer(id, name) }).
									Style(s.Height(22), s.Padding(1, 4), s.FontWeight(600), s.TextColor(s.Palette.Accent))
								if len(meta) > 0 {
									ui.Text(strings.Join(meta, " · ")).Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
								}
								ui.Spacer()
								button.IconLabel(tr(lang, "Disconnect"), "unlink", func() { a.disconnectFromNetwork(netID, id, name) }).
									Key("net-disc:"+id).Disabled(a.netConnectBusy).
									Style(s.Height(22), s.Padding(1, 6), s.FontSize(11.5), s.TextColor(s.Palette.Danger))
							})
						}
					}

					// Connect an existing container to this network.
					ui.Box().Style(s.Height(4))
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.TextInput(a.netConnectTarget).Placeholder(tr(lang, "Container name or ID to connect")).
							OnSubmit(func() { a.connectToNetwork(ins.ID) }).
							Key("net-connect-target").Label("Connect container").
							Style(s.Grow(1), s.Basis(0), s.MaxWidth(280), s.Background(s.Palette.Background), s.Padding(6, 10)).
							Disabled(a.netConnectBusy)
						button.LoadingButton(tr(lang, "Connect"), a.netConnectBusy, func() { a.connectToNetwork(ins.ID) }).
							Key("net-connect-btn").Disabled(a.netConnectBusy)
					})

					if len(ins.Labels) > 0 {
						ui.Box().Style(s.Height(6))
						a.sectionHeading("Labels", "tag")
						keys := make([]string, 0, len(ins.Labels))
						for k := range ins.Labels {
							keys = append(keys, k)
						}
						sort.Strings(keys)
						for _, k := range keys {
							inspectRow(k, ins.Labels[k], true)
						}
					}
				})
			})
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(10, 12), s.Gap(6))
	})
}

func (a *App) connectToNetwork(networkID string) {
	if a.netConnectBusy.Get() || a.engine == nil {
		return
	}
	target := strings.TrimSpace(a.netConnectTarget.Get())
	if target == "" {
		a.notice.Set(notice{text: "Enter a container name or ID to connect.", err: true})
		return
	}
	a.netConnectBusy.Set(true)
	a.notice.Set(notice{})
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.NetworkConnect(ctx, networkID, target)
		a.post(func() {
			if a.closed {
				return
			}
			a.netConnectBusy.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: fmt.Sprintf("Could not connect %s: %s", target, docker.UserMessage(err)), err: true})
				return
			}
			a.netConnectTarget.Set("")
			a.notice.Set(notice{text: fmt.Sprintf("Connected %s to network.", target)})
			a.refreshNetworkDetail()
		})
	})
}

func (a *App) disconnectFromNetwork(networkID, containerID, name string) {
	if a.netConnectBusy.Get() || a.engine == nil {
		return
	}
	a.netConnectBusy.Set(true)
	a.notice.Set(notice{})
	engine := a.engine
	timeout := a.timeout
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		err := engine.NetworkDisconnect(ctx, networkID, containerID, false)
		a.post(func() {
			if a.closed {
				return
			}
			a.netConnectBusy.Set(false)
			if err != nil {
				a.noteDaemonError(err)
				a.notice.Set(notice{text: fmt.Sprintf("Could not disconnect %s: %s", name, docker.UserMessage(err)), err: true})
				return
			}
			a.notice.Set(notice{text: fmt.Sprintf("Disconnected %s from network.", name)})
			a.refreshNetworkDetail()
		})
	})
}
