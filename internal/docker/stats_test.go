package docker

import (
	"context"
	"math"
	"strings"
	"testing"
)

func TestStatsComputesSample(t *testing.T) {
	c, d := newFakeClient(t, "1.56")
	got, err := c.Stats(context.Background(), "c1")
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if math.Abs(got.CPUPercent-40) > 1e-9 {
		t.Errorf("CPUPercent = %v, want 40", got.CPUPercent)
	}
	if got.MemoryUsage != 1024 || got.MemoryLimit != 4096 {
		t.Errorf("memory = %d/%d, want 1024/4096", got.MemoryUsage, got.MemoryLimit)
	}
	if got.NetworkRx != 150 || got.NetworkTx != 225 {
		t.Errorf("network = rx %d tx %d, want rx 150 tx 225", got.NetworkRx, got.NetworkTx)
	}
	if got.PIDs != 5 {
		t.Errorf("PIDs = %d, want 5", got.PIDs)
	}
	if got.BlockRead != 1500 || got.BlockWrite != 2000 {
		t.Errorf("block io = read %d write %d, want read 1500 write 2000", got.BlockRead, got.BlockWrite)
	}
	if !d.hasRequest("GET /v1.56/containers/c1/stats", "stream=false") {
		t.Errorf("stats query missing stream=false; requests: %v", d.full)
	}
}

func TestStatsCPUPercentUsesPercpuWhenOnlineCPUsMissing(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	got, err := c.Stats(context.Background(), "c2")
	if err != nil {
		t.Fatalf("Stats(c2): %v", err)
	}
	// delta 200 / system delta 1000 * 4 per-CPU entries * 100 = 80%.
	if math.Abs(got.CPUPercent-80) > 1e-9 {
		t.Errorf("CPUPercent = %v, want 80", got.CPUPercent)
	}
	if got.MemoryUsage != 2048 || got.MemoryLimit != 8192 {
		t.Errorf("memory = %d/%d", got.MemoryUsage, got.MemoryLimit)
	}
}

func TestStatsZeroSampleHasNoNaN(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	got, err := c.Stats(context.Background(), "c3")
	if err != nil {
		t.Fatalf("Stats(c3): %v", err)
	}
	if math.IsNaN(got.CPUPercent) || got.CPUPercent != 0 {
		t.Fatalf("CPUPercent = %v, want 0", got.CPUPercent)
	}
	if got != (StatsSample{}) {
		t.Fatalf("Stats(c3) = %+v, want zero sample", got)
	}
}

func TestStatsErrors(t *testing.T) {
	c, _ := newFakeClient(t, "1.56")
	ctx := context.Background()

	if _, err := c.Stats(ctx, "  "); KindOf(err) != KindInvalid {
		t.Fatalf("Stats(empty id) kind = %v", KindOf(err))
	}
	_, err := c.Stats(ctx, "missing")
	if de, ok := AsError(err); !ok || de.Op != "Stats" || de.Kind != KindNotFound || !strings.Contains(de.Message, "No such container: missing") {
		t.Fatalf("Stats(missing) = %#v", err)
	}
	_, err = c.Stats(ctx, "boom")
	if de, ok := AsError(err); !ok || de.Op != "Stats" || de.Kind != KindInternal || !strings.Contains(de.Message, "stats exploded") {
		t.Fatalf("Stats(boom) = %#v", err)
	}
}
