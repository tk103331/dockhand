package app

import (
	"context"
	"fmt"
	"math"
	"time"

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
// view and its rolling CPU history. It is written on the UI thread only.
type statsState struct {
	Sample   docker.StatsSample
	Points   []float64 // recent CPU percentages, oldest first
	State    LoadState
	Err      string
	Seq      int
	InFlight bool
	ctx      context.Context
	cancel   context.CancelFunc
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
	if d.ID == "" {
		return
	}
	if a.engine == nil {
		d.stats.State = LoadError
		d.stats.Err = "Docker is not configured: no engine is available."
		return
	}
	id := d.ID
	interval := a.statsInterval
	if interval <= 0 {
		interval = defaultStatsInterval
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.stats.ctx = ctx
	d.stats.cancel = cancel
	d.stats.State = LoadLoading
	d.stats.Err = ""
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.post(func() {
					if ctx.Err() != nil || a.closed || a.page != pageDetail || a.detail.ID != id {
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
	if d.ID == "" || a.engine == nil || d.stats.InFlight {
		return
	}
	d.stats.Seq++
	seq := d.stats.Seq
	gen := a.detailGen
	id := d.ID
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
			if gen != a.detailGen || seq != dd.stats.Seq || a.closed || a.page != pageDetail || dd.ID != id {
				return
			}
			dd.stats.InFlight = false
			if err != nil {
				dd.stats.State = LoadError
				dd.stats.Err = docker.UserMessage(err)
				a.noteDaemonError(err)
				return
			}
			dd.stats.Sample = sample
			dd.stats.State = LoadLoaded
			dd.stats.Err = ""
			dd.stats.Points = append(dd.stats.Points, sample.CPUPercent)
			if over := len(dd.stats.Points) - maxStatsPoints; over > 0 {
				keep := make([]float64, len(dd.stats.Points)-over)
				copy(keep, dd.stats.Points[over:])
				dd.stats.Points = keep
			}
		})
	})
}

// statsSection draws the live stats card: CPU, memory, network, PIDs, block
// I/O and a small CPU history sparkline.
func (a *App) statsSection(c *ui.Context) {
	t := c.Theme()
	s := &a.detail.stats
	card := ui.Column(c).FillWidth().Shrink(0).Padding(10, 14).Gap(6).Radius(10).
		Background(t.Surface).Border(1, t.Border)
	card.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "Stats").FontSize(13).FontWeight(650).SingleLine()
			if s.State == LoadLoading {
				ui.Spinner(c).Size(12, 12)
			}
			ui.Spacer(c)
			interval := a.statsInterval
			if interval <= 0 {
				interval = defaultStatsInterval
			}
			ui.Text(c, "every "+intervalLabel(interval)).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})

		switch s.State {
		case LoadIdle:
			ui.Text(c, "Waiting for stats…").FontSize(12).TextColor(t.TextMuted)
			return
		case LoadError:
			if s.Err != "" {
				ui.Text(c, s.Err).FontSize(12).TextColor(t.Danger).LineHeight(1.35)
			}
			if len(s.Points) == 0 {
				return
			}
		case LoadLoading, LoadLoaded:
			if len(s.Points) == 0 {
				ui.Text(c, "Collecting stats…").FontSize(12).TextColor(t.TextMuted)
				return
			}
		}

		sm := s.Sample
		statRow(c, "CPU", fmt.Sprintf("%.2f%%", sm.CPUPercent))
		statRow(c, "Memory", formatBytes(int64(sm.MemoryUsage))+" / "+formatBytes(int64(sm.MemoryLimit)))
		if sm.MemoryLimit > 0 {
			limit := float64(sm.MemoryLimit)
			ui.Meter(c, float64(sm.MemoryUsage), 0, limit, &ui.MeterLevels{
				Warning:  0.8 * limit,
				Critical: 0.95 * limit,
			}).Label("Memory usage")
		}
		statRow(c, "Network", "rx "+formatBytes(int64(sm.NetworkRx))+" · tx "+formatBytes(int64(sm.NetworkTx)))
		statRow(c, "PIDs", fmt.Sprintf("%d", sm.PIDs))
		statRow(c, "Block I/O", "read "+formatBytes(int64(sm.BlockRead))+" · write "+formatBytes(int64(sm.BlockWrite)))
		if len(s.Points) >= 2 {
			cpuChart(c, s.Points)
		}
	})
}

// statRow is one label/value line of the stats card.
func statRow(c *ui.Context, label, value string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).Width(62).Shrink(0).SingleLine()
		ui.Text(c, value).FontSize(11.5).Grow(1).Basis(0).SingleLine().Ellipsis("…").Tooltip(value)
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
func cpuChart(c *ui.Context, points []float64) {
	t := c.Theme()
	// Copy the samples: the Draw callback may run on later frames, after the
	// view has appended new ones.
	pts := append([]float64(nil), points...)
	max := cpuAxisMax(pts)
	y := chart.NewLinear(0, max)
	xs := make([]float32, len(pts))
	ys := make([]float32, len(pts))
	for i, v := range pts {
		if len(pts) > 1 {
			xs[i] = float32(i) / float32(len(pts)-1)
		}
		if v < 0 {
			v = 0
		}
		if v > max {
			v = max
		}
		ys[i] = y.At(v)
	}
	ui.Text(c, "CPU history").FontSize(11).TextColor(t.TextMuted).SingleLine()
	chart.Plot(c, chart.Axes{
		Left: []chart.Tick{{At: 0, Label: "0%"}, {At: 1, Label: fmt.Sprintf("%.0f%%", max)}},
		Label: func(_ chart.Side, tick chart.Tick) {
			ui.Text(c, tick.Label).FontSize(9.5).TextColor(t.TextMuted).NoWrap()
		},
	}, func(area ui.Element) {
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Line(r.X, chart.Y(r, 0), r.X+r.W, chart.Y(r, 0), 1, t.Border)
			p.StrokePath(chart.Line(r, xs, ys, chart.CurveLinear), 1.5, t.Accent)
		})
	}).Height(42).Gap(4).Label("CPU history")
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
