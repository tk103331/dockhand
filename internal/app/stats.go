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
	// maxStatsPoints is how many CPU samples the history chart keeps.
	maxStatsPoints = 60
)

// statsState is the live resource sample of the container open in the detail
// view and its rolling CPU history. The view-visible fields are signals,
// written on the UI thread only; the rest is internal bookkeeping.
type statsState struct {
	Sample   *ui.Signal[docker.StatsSample]
	Points   *ui.Signal[[]float64] // recent CPU percentages, oldest first
	State    *ui.Signal[LoadState]
	Err      *ui.Signal[string]
	Seq      int
	InFlight bool
	ctx      context.Context
	cancel   context.CancelFunc
}

func newStatsState() statsState {
	return statsState{
		Sample: ui.NewSignal(docker.StatsSample{}),
		Points: ui.NewSignalFunc([]float64(nil), nil),
		State:  ui.NewSignal(LoadIdle),
		Err:    ui.NewSignal(""),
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
// flight. CPU history is kept so a manual Refresh does not clear the chart.
func (a *App) stopStatsPoll() {
	if a.detail.stats.cancel != nil {
		a.detail.stats.cancel()
		a.detail.stats.cancel = nil
	}
	a.detail.stats.ctx = nil
	a.detail.stats.Seq++
	a.detail.stats.InFlight = false
}

// tickStats starts one Stats sample request off the UI thread unless one is
// already in flight. The result is applied through post only if it is still
// the newest request for the container open in the detail view.
func (a *App) tickStats() {
	d := &a.detail
	if d.Tab.Get() != tabStats || d.ID.Get() == "" || a.engine == nil || d.stats.InFlight {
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
			dd.stats.Sample.Set(sample)
			dd.stats.State.Set(LoadLoaded)
			dd.stats.Err.Set("")
			points := append(append([]float64(nil), dd.stats.Points.Get()...), sample.CPUPercent)
			if over := len(points) - maxStatsPoints; over > 0 {
				points = points[over:]
			}
			dd.stats.Points.Set(points)
		})
	})
}

// statsSection draws the live stats card: CPU, memory, network, PIDs, block
// I/O and a small CPU history sparkline.
func (a *App) statsSection() {
	st := &a.detail.stats
	// Preserve the pointer's fraction of the plot as polling rebuilds the series.
	hoverX := ui.NewSignal(float32(-1))
	layout.Panel(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			sectionHeading("Resource usage", "activity")
			ui.Show(func() bool { return st.State.Get() == LoadLoading }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			})
			ui.Spacer()
			interval := a.statsInterval
			if interval <= 0 {
				interval = defaultStatsInterval
			}
			typography.Caption("every " + intervalLabel(interval)).Style(s.SingleLine(true))
		})

		ui.Dynamic(func() {
			switch st.State.Get() {
			case LoadIdle:
				ui.Text("Waiting for stats…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			case LoadError:
				if st.Err.Get() != "" {
					ui.Text(st.Err.Get()).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.LineHeight(1.35))
				}
				if len(st.Points.Get()) == 0 {
					return
				}
			case LoadLoading, LoadLoaded:
				if len(st.Points.Get()) == 0 {
					ui.Text("Collecting stats…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
			}

			sm := st.Sample.Get()
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				typography.Caption("CPU")
				ui.Spacer()
				ui.Textf("%.2f%%", sm.CPUPercent).Style(s.FontSize(18), s.FontWeight(600), s.FontFeatures("tnum"))
			})
			if len(st.Points.Get()) >= 2 {
				cpuChart(st.Points.Get(), hoverX)
			}
			statRow("Memory", formatBytes(int64(sm.MemoryUsage))+" / "+formatBytes(int64(sm.MemoryLimit)))
			if sm.MemoryLimit > 0 {
				limit := float64(sm.MemoryLimit)
				ui.Meter(float64(sm.MemoryUsage), 0, limit, &ui.MeterLevels{
					Warning:  0.8 * limit,
					Critical: 0.95 * limit,
				}).Label("Memory usage")
			}
			statRow("Network", "rx "+formatBytes(int64(sm.NetworkRx))+" · tx "+formatBytes(int64(sm.NetworkTx)))
			statRow("PIDs", fmt.Sprintf("%d", sm.PIDs))
			statRow("Block I/O", "read "+formatBytes(int64(sm.BlockRead))+" · write "+formatBytes(int64(sm.BlockWrite)))
		})
	}).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(10, 12), s.Gap(6))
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

// cpuChart draws the rolling CPU percentage as a line in a small plot scaled
// from 0 to the observed maximum (at least 100%).
func cpuChart(points []float64, hoverX *ui.Signal[float32]) {
	// Copy the samples: the Draw callback may run on later frames, after the
	// view has appended new ones.
	pts := append([]float64(nil), points...)
	ceiling := cpuAxisMax(pts)
	y := chart.NewLinear(0, ceiling)
	xs := make([]float32, len(pts))
	ys := make([]float32, len(pts))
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
	}
	// Sparkline auto-scales to the sample extent. Keep the labeled zero
	// baseline and multicore scale, and show the exact sample under the pointer.
	// MyGO rechecks hover after layout but skips leave on a destroyed plot.
	// Only reuse the pointer fraction if this plot is still under the pointer.
	hovered := ui.NewSignal(false)
	hot := ui.NewMemo(func() int {
		x := hoverX.Get()
		if !hovered.Get() || x < 0 {
			return -1
		}
		return int(math.Round(float64(x) * float64(len(pts)-1)))
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		typography.Caption("CPU history")
		ui.Spacer()
		ui.Text(func() string {
			if i := hot.Get(); i >= 0 {
				return fmt.Sprintf("%d / %d · %.2f%%", i+1, len(pts), pts[i])
			}
			return ""
		}).Style(s.FontSize(11), s.FontFeatures("tnum"))
	})
	chart.Plot(chart.Axes{
		Left: []chart.Tick{{At: 0, Label: "0%"}, {At: 1, Label: fmt.Sprintf("%.0f%%", ceiling)}},
		Label: func(_ chart.Side, tick chart.Tick) {
			ui.Text(tick.Label).Style(s.FontSize(9.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		},
	}, func(area ui.Element) {
		size := area.Size()
		area.Role(ui.RoleImage).Label("CPU samples").OnPointerMove(func(x, _ float32) {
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
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 2, s.Palette.Accent)
			if i := hot.Peek(); i >= 0 {
				x, y := chart.X(r, xs[i]), chart.Y(r, ys[i])
				p.Line(x, r.Y, x, r.Y+r.H, 1, s.Palette.TextMuted)
				p.FillPath(new(ui.Path).Circle(x, y, 5), s.Palette.Surface)
				p.FillPath(new(ui.Path).Circle(x, y, 3), s.Palette.Accent)
			}
		})
	}).Style(s.Height(42), s.Gap(4)).Label("CPU history")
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
