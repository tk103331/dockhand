package app

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/ELY-Open-Source/CrychicUI/layout"
	"github.com/ELY-Open-Source/CrychicUI/typography"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"dockhand/internal/docker"
)

const (
	// defaultStatsInterval is how often the detail view samples container stats.
	defaultStatsInterval = 2 * time.Second
	// maxStatsPoints is how many samples each rolling history chart keeps.
	maxStatsPoints = 60
)

// statsState is the live resource sample of the container open in the detail
// view and its rolling CPU, memory, network and disk throughput history.
// The view-visible fields are signals, written on the UI thread only; the rest
// is internal bookkeeping.
type statsState struct {
	Sample    *ui.Signal[docker.StatsSample]
	Points    *ui.Signal[[]float64] // recent CPU percentages, oldest first
	MemPoints *ui.Signal[[]float64] // recent memory usage in bytes, oldest first
	NetRates  *ui.Signal[[]float64] // recent network rx+tx bytes/sec, oldest first
	DiskRates *ui.Signal[[]float64] // recent block read+write bytes/sec, oldest first
	State     *ui.Signal[LoadState]
	Err       *ui.Signal[string]
	Seq       int
	InFlight  bool
	hasPrev   bool
	prev      docker.StatsSample
	prevAt    time.Time
	ctx       context.Context
	cancel    context.CancelFunc
}

func newStatsState() statsState {
	return statsState{
		Sample:    ui.NewSignal(docker.StatsSample{}),
		Points:    ui.NewSignalFunc([]float64(nil), nil),
		MemPoints: ui.NewSignalFunc([]float64(nil), nil),
		NetRates:  ui.NewSignalFunc([]float64(nil), nil),
		DiskRates: ui.NewSignalFunc([]float64(nil), nil),
		State:     ui.NewSignal(LoadIdle),
		Err:       ui.NewSignal(""),
	}
}

// startStatsPoll begins sampling the open container's stats every
// statsInterval until stopStatsPoll cancels it. The ticker goroutine owns no
// UI state: it only posts ticks to the UI thread, where tickStats starts
// Engine.Stats through runAsync, and results are applied only while their
// sequence still matches. The ticker exits when its context is canceled, so
// navigating away or closing the window stops it and leaks no goroutine.
func (a *App) startStatsPoll() {
	a.stopStatsPoll()
	d := &a.detail
	if d.Tab.Get() != tabStats || d.ID.Get() == "" {
		return
	}
	if a.engine == nil {
		d.stats.State.Set(LoadError)
		d.stats.Err.Set("Docker is not configured: no engine is available.")
		return
	}
	if ins := d.Inspect.Get(); ins.State != nil && !ins.State.Running {
		d.stats.State.Set(LoadError)
		d.stats.Err.Set("Start the container to monitor its resource usage.")
		return
	}
	id := d.ID.Get()
	interval := a.statsInterval
	if interval <= 0 {
		interval = defaultStatsInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.stats.ctx = ctx
	d.stats.cancel = cancel
	d.stats.State.Set(LoadLoading)
	d.stats.Err.Set("")
	a.tickStats()
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.post(func() {
					if ctx.Err() != nil || a.closed || a.page.Get() != pageDetail || a.detail.Tab.Get() != tabStats || a.detail.ID.Get() != id {
						return
					}
					a.tickStats()
				})
			}
		}
	}()
}

// stopStatsPoll cancels the stats ticker and invalidates any sample still in
// flight. History is kept so a manual Refresh does not clear the charts.
func (a *App) stopStatsPoll() {
	if a.detail.stats.cancel != nil {
		a.detail.stats.cancel()
		a.detail.stats.cancel = nil
	}
	a.detail.stats.ctx = nil
	a.detail.stats.Seq++
	a.detail.stats.InFlight = false
}

// appendSeries appends v to a capped rolling series signal.
func appendSeries(sig *ui.Signal[[]float64], v float64) {
	pts := append(append([]float64(nil), sig.Get()...), v)
	if over := len(pts) - maxStatsPoints; over > 0 {
		pts = pts[over:]
	}
	sig.Set(pts)
}

// computeIORates calculates network and disk throughput (bytes/sec) between two
// cumulative Docker stats snapshots.
func computeIORates(prev, cur docker.StatsSample, dt time.Duration) (netBps, diskBps float64) {
	secs := dt.Seconds()
	if secs <= 0 {
		return 0, 0
	}
	prevNet := prev.NetworkRx + prev.NetworkTx
	curNet := cur.NetworkRx + cur.NetworkTx
	if curNet >= prevNet {
		netBps = float64(curNet-prevNet) / secs
	}
	prevDisk := prev.BlockRead + prev.BlockWrite
	curDisk := cur.BlockRead + cur.BlockWrite
	if curDisk >= prevDisk {
		diskBps = float64(curDisk-prevDisk) / secs
	}
	return netBps, diskBps
}

// cpuPercentFromDelta computes CPU percentage from two consecutive samples'
// cumulative CPU counters when the daemon omitted or repeated precpu_stats.
func cpuPercentFromDelta(prev, cur docker.StatsSample) float64 {
	if cur.CPUTotalUsage <= prev.CPUTotalUsage || cur.CPUSystemUsage <= prev.CPUSystemUsage {
		return 0
	}
	cpus := float64(cur.OnlineCPUs)
	if cpus == 0 {
		cpus = float64(prev.OnlineCPUs)
	}
	if cpus == 0 {
		cpus = 1
	}
	cpuDelta := float64(cur.CPUTotalUsage - prev.CPUTotalUsage)
	sysDelta := float64(cur.CPUSystemUsage - prev.CPUSystemUsage)
	return (cpuDelta / sysDelta) * cpus * 100.0
}

// tickStats starts one Stats sample request off the UI thread unless one is
// already in flight. The result is applied through post only if it is still
// the newest request for the container open in the detail view.
func (a *App) tickStats() {
	d := &a.detail
	if d.Tab.Get() != tabStats || d.ID.Get() == "" || a.engine == nil || d.stats.InFlight {
		return
	}
	if ins := d.Inspect.Get(); ins.State != nil && !ins.State.Running {
		a.stopStatsPoll()
		d.stats.State.Set(LoadError)
		d.stats.Err.Set("Start the container to monitor its resource usage.")
		return
	}
	d.stats.Seq++
	seq := d.stats.Seq
	gen := a.detailGen
	id := d.ID.Get()
	d.stats.InFlight = true
	engine := a.engine
	timeout := a.timeout
	// Derive the request's timeout from the poller's cancellable context, so
	// stopping the poller also aborts a sample already in flight.
	pollerCtx := d.stats.ctx
	if pollerCtx == nil {
		pollerCtx = context.Background()
	}
	a.runAsync(func() {
		ctx, cancel := context.WithTimeout(pollerCtx, timeout)
		defer cancel()
		sample, err := engine.Stats(ctx, id)
		now := time.Now()
		a.post(func() {
			dd := &a.detail
			// Validate the request still belongs to the open container before
			// clearing InFlight, so a stale result cannot re-enable sampling
			// for a different container.
			if gen != a.detailGen || seq != dd.stats.Seq || a.closed || a.page.Get() != pageDetail || dd.Tab.Get() != tabStats || dd.ID.Get() != id {
				return
			}
			dd.stats.InFlight = false
			if err != nil {
				dd.stats.State.Set(LoadError)
				dd.stats.Err.Set(docker.UserMessage(err))
				a.noteDaemonError(err)
				return
			}
			var netRate, diskRate float64
			if dd.stats.hasPrev {
				netRate, diskRate = computeIORates(dd.stats.prev, sample, now.Sub(dd.stats.prevAt))
				if sample.CPUPercent == 0 {
					sample.CPUPercent = cpuPercentFromDelta(dd.stats.prev, sample)
				}
			}
			dd.stats.prev = sample
			dd.stats.prevAt = now
			dd.stats.hasPrev = true

			dd.stats.Sample.Set(sample)
			dd.stats.State.Set(LoadLoaded)
			dd.stats.Err.Set("")
			appendSeries(dd.stats.Points, sample.CPUPercent)
			appendSeries(dd.stats.MemPoints, float64(sample.MemoryUsage))
			appendSeries(dd.stats.NetRates, netRate)
			appendSeries(dd.stats.DiskRates, diskRate)
		})
	})
}

// statsSection draws the OrbStack-inspired 2x2 live resource chart grid
// (CPU, Memory, Network, Disk / Block I/O) plus PIDs and memory meter.
func (a *App) statsSection() {
	lang := a.lang.Peek()
	st := &a.detail.stats
	hoverCPU := ui.NewSignal(float32(-1))
	hoverMem := ui.NewSignal(float32(-1))
	hoverNet := ui.NewSignal(float32(-1))
	hoverDisk := ui.NewSignal(float32(-1))
	narrow := ui.NewMemo(func() bool { return ui.Current().Size().Get().Width < 560 })

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
			a.sectionHeading("Resource usage", "activity")
			ui.Show(func() bool { return st.State.Get() == LoadLoading }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			})
			ui.Spacer()
			interval := a.statsInterval
			if interval <= 0 {
				interval = defaultStatsInterval
			}
			everyText := "every " + intervalLabel(interval)
			if lang == langZH {
				everyText = "每 " + intervalLabel(interval)
			}
			typography.Caption(everyText).Style(s.SingleLine(true))
		})

		ui.Dynamic(func() {
			switch st.State.Get() {
			case LoadIdle:
				ui.Text(tr(lang, "Waiting for stats…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			case LoadError:
				if st.Err.Get() != "" {
					ui.Text(tr(lang, st.Err.Get())).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
				}
				if len(st.Points.Get()) == 0 {
					return
				}
			case LoadLoading, LoadLoaded:
				if len(st.Points.Get()) == 0 {
					ui.Text(tr(lang, "Collecting stats…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
			}

			sm := st.Sample.Get()
			cpuPts := st.Points.Get()
			memPts := st.MemPoints.Get()
			netPts := st.NetRates.Get()
			diskPts := st.DiskRates.Get()

			latestNet := 0.0
			if len(netPts) > 0 {
				latestNet = netPts[len(netPts)-1]
			}
			latestDisk := 0.0
			if len(diskPts) > 0 {
				latestDisk = diskPts[len(diskPts)-1]
			}

			cpuCard := func() {
				statsChartCard(
					"CPU",
					fmt.Sprintf("%.2f%%", sm.CPUPercent),
					tr(lang, "CPU history"),
					"CPU samples",
					cpuPts,
					cpuAxisMax(cpuPts),
					s.Palette.Danger,
					hoverCPU,
					func(v float64) string { return fmt.Sprintf("%.2f%%", v) },
					func(v float64) string { return fmt.Sprintf("%.0f%%", v) },
					nil,
				)
			}
			memCeiling := float64(sm.MemoryLimit)
			if memCeiling <= 0 {
				memCeiling = seriesAxisMax(memPts, 64*1024*1024)
			}
			memoryLabel := formatBytes(int64(sm.MemoryUsage))
			if sm.MemoryLimit > 0 {
				memoryLabel += " / " + formatBytes(int64(sm.MemoryLimit))
			}
			memCard := func() {
				statsChartCard(
					tr(lang, "Memory"),
					memoryLabel,
					tr(lang, "Memory history"),
					"Memory samples",
					memPts,
					memCeiling,
					s.Palette.Accent,
					hoverMem,
					func(v float64) string { return formatBytes(int64(v)) },
					func(v float64) string { return formatBytes(int64(v)) },
					nil,
				)
			}
			netCard := func() {
				statsChartCard(
					tr(lang, "Network"),
					formatRateBytes(latestNet),
					"rx "+formatBytes(int64(sm.NetworkRx))+" · tx "+formatBytes(int64(sm.NetworkTx)),
					"Network samples",
					netPts,
					seriesAxisMax(netPts, 1024),
					s.Palette.Success,
					hoverNet,
					formatRateBytes,
					formatRateBytes,
					nil,
				)
			}
			diskCard := func() {
				statsChartCard(
					tr(lang, "Block I/O"),
					formatRateBytes(latestDisk),
					"read "+formatBytes(int64(sm.BlockRead))+" · write "+formatBytes(int64(sm.BlockWrite)),
					"Disk samples",
					diskPts,
					seriesAxisMax(diskPts, 1024),
					s.Palette.Warning,
					hoverDisk,
					formatRateBytes,
					formatRateBytes,
					nil,
				)
			}

			if narrow.Get() {
				cpuCard()
				memCard()
				netCard()
				diskCard()
			} else {
				// Row 1: CPU and Memory live chart cards (equal height).
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
					cpuCard()
					memCard()
				})
				// Row 2: Network and Disk (Block I/O) live chart cards (equal height).
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
					netCard()
					diskCard()
				})
			}

			// Compact summary panel for Memory limit meter & PIDs so all 4 chart cards stay identical in height.
			layout.Panel(func() {
				if sm.MemoryLimit > 0 {
					limit := float64(sm.MemoryLimit)
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						typography.Caption(tr(lang, "Memory limit")).Style(s.Width(82), s.NoShrink(true), s.SingleLine(true))
						ui.Meter(float64(sm.MemoryUsage), 0, limit, &ui.MeterLevels{
							Warning:  0.8 * limit,
							Critical: 0.95 * limit,
						}).Label("Memory usage").Style(s.Grow(1), s.Basis(0))
					})
				}
				statRow("PIDs", fmt.Sprintf("%d", sm.PIDs))
			}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(8, 12), s.Gap(6))
		})
	})
}

func statsChartCard(
	title, value, subtitle, areaLabel string,
	points []float64,
	ceiling float64,
	color s.Color,
	hoverX *ui.Signal[float32],
	formatVal func(float64) string,
	formatTick func(float64) string,
	footer func(),
) {
	layout.Panel(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			typography.Heading(title, 5).Style(s.SingleLine(true), s.FontWeight(600))
			ui.Spacer()
			ui.Text(value).Style(s.FontSize(14), s.FontWeight(600), s.FontFeatures("tnum"), s.SingleLine(true), s.Ellipsis("…")).Tooltip(value)
		})
		if len(points) >= 2 {
			areaChart(subtitle, areaLabel, points, ceiling, color, hoverX, formatVal, formatTick)
		} else {
			typography.Caption(subtitle).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(subtitle)
		}
		if footer != nil {
			footer()
		}
	}).Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.MinWidth(200), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
}

// statRow is one label/value line of the stats card.
func statRow(label, value string) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		typography.Caption(label).Style(s.Width(62), s.NoShrink(true), s.SingleLine(true))
		ui.Text(value).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextAlign(s.End), s.Grow(1), s.Basis(0), s.SingleLine(true), s.Ellipsis("…")).Tooltip(value)
	})
}

// cpuAxisMax returns the top of the CPU history axis. It stays at 100% on a
// single-core host but scales up to the observed maximum so multicore
// percentages above 100% are not clipped.
func cpuAxisMax(points []float64) float64 {
	max := 100.0
	for _, v := range points {
		if v > max {
			max = v
		}
	}
	if max > 100 {
		max = math.Ceil(max/100) * 100
	}
	return max
}

func seriesAxisMax(points []float64, floor float64) float64 {
	max := floor
	for _, v := range points {
		if v > max {
			max = v
		}
	}
	if max <= 0 {
		return 1
	}
	return max * 1.15
}

// areaChart draws an OrbStack-style filled area + line sparkline scaled from 0
// to ceiling, with interactive pointer hover scrubbing.
func areaChart(
	label, areaLabel string,
	points []float64,
	ceiling float64,
	color s.Color,
	hoverX *ui.Signal[float32],
	formatVal func(float64) string,
	formatTick func(float64) string,
) {
	pts := append([]float64(nil), points...)
	if ceiling <= 0 {
		ceiling = 1
	}
	y := chart.NewLinear(0, ceiling)
	xs := make([]float32, len(pts))
	ys := make([]float32, len(pts))
	zeros := make([]float32, len(pts))
	for i, v := range pts {
		if len(pts) > 1 {
			xs[i] = float32(i) / float32(len(pts)-1)
		}
		if v < 0 {
			v = 0
		}
		if v > ceiling {
			v = ceiling
		}
		ys[i] = y.At(v)
		zeros[i] = y.At(0)
	}
	hovered := ui.NewSignal(false)
	hot := ui.NewMemo(func() int {
		x := hoverX.Get()
		if !hovered.Get() || x < 0 {
			return -1
		}
		return int(math.Round(float64(x) * float64(len(pts)-1)))
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		typography.Caption(label).Style(s.SingleLine(true), s.Ellipsis("…")).Tooltip(label)
		ui.Spacer()
		ui.Text(func() string {
			if i := hot.Get(); i >= 0 {
				return fmt.Sprintf("%d / %d · %s", i+1, len(pts), formatVal(pts[i]))
			}
			return ""
		}).Style(s.FontSize(11), s.FontFeatures("tnum"), s.SingleLine(true))
	})
	chart.Plot(chart.Axes{
		Left: []chart.Tick{{At: 0, Label: "0"}, {At: 1, Label: formatTick(ceiling)}},
		Label: func(_ chart.Side, tick chart.Tick) {
			ui.Text(tick.Label).Style(s.FontSize(9.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		},
	}, func(area ui.Element) {
		size := area.Size()
		area.Role(ui.RoleImage).Label(areaLabel).OnPointerMove(func(x, _ float32) {
			if w := size.Peek().Width; w > 0 {
				hoverX.Set(min(max(x/w, 0), 1))
			}
		}).OnHover(func(in bool) {
			hovered.Set(in)
			if !in {
				hoverX.Set(-1)
			}
		})
		ui.Effect(func() { hot.Get(); area.Repaint() })
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Line(r.X, chart.Y(r, 0), r.X+r.W, chart.Y(r, 0), 1, s.Palette.Border)
			p.FillPath(chart.Area(r, xs, zeros, ys, chart.CurveLinear), color.Alpha(0.16))
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2, color)
			if i := hot.Peek(); i >= 0 {
				x, py := chart.X(r, xs[i]), chart.Y(r, ys[i])
				p.Line(x, r.Y, x, r.Y+r.H, 1, s.Palette.TextMuted)
				p.FillPath(new(ui.Path).Circle(x, py, 5), s.Palette.Surface)
				p.FillPath(new(ui.Path).Circle(x, py, 3), color)
			}
		})
	}).Style(s.Height(68), s.Gap(4)).Label(label)
}

// intervalLabel renders a poll interval compactly ("2s", "500ms").
func intervalLabel(d time.Duration) string {
	if d >= time.Second {
		secs := d.Seconds()
		if secs == float64(int(secs)) {
			return fmt.Sprintf("%ds", int(secs))
		}
		return fmt.Sprintf("%.1fs", secs)
	}
	return d.String()
}
