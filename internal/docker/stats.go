package docker

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// StatsSample is one point-in-time resource sample for a container, with
// plain fields for the UI.
type StatsSample struct {
	// CPUPercent is the container's CPU usage as a percentage of one core per
	// online CPU, using the same delta formula as the Docker CLI.
	CPUPercent  float64
	MemoryUsage uint64
	MemoryLimit uint64
	NetworkRx   uint64
	NetworkTx   uint64
	PIDs        uint64
	BlockRead   uint64
	BlockWrite  uint64
}

// Stats implements Engine. It requests a single stats response (with the
// daemon's previous sample included so CPU percent can be computed) and
// decodes it into a StatsSample.
func (c *Client) Stats(ctx context.Context, containerID string) (StatsSample, error) {
	ctx, cancel, e := c.prepareID(ctx, "Stats", containerID, c.unaryTimeout())
	if e != nil {
		return StatsSample{}, e
	}
	defer cancel()

	res, err := c.cli.ContainerStats(ctx, containerID, client.ContainerStatsOptions{
		Stream:                false,
		IncludePreviousSample: true,
	})
	if err != nil {
		return StatsSample{}, c.wrap("Stats", err)
	}
	if res.Body == nil {
		return StatsSample{}, &Error{
			Op:      "Stats",
			Kind:    KindUnknown,
			Host:    c.host,
			Message: "The Docker daemon returned an empty stats stream.",
		}
	}
	defer res.Body.Close()

	var raw container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&raw); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return StatsSample{}, c.wrap("Stats", ctxErr)
		}
		return StatsSample{}, c.wrap("Stats", err)
	}
	return sampleFromStats(&raw), nil
}

func sampleFromStats(raw *container.StatsResponse) StatsSample {
	s := StatsSample{
		CPUPercent:  cpuPercent(raw),
		MemoryUsage: raw.MemoryStats.Usage,
		MemoryLimit: raw.MemoryStats.Limit,
		PIDs:        raw.PidsStats.Current,
	}
	for _, n := range raw.Networks {
		s.NetworkRx += n.RxBytes
		s.NetworkTx += n.TxBytes
	}
	for _, entry := range raw.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(entry.Op) {
		case "read":
			s.BlockRead += entry.Value
		case "write":
			s.BlockWrite += entry.Value
		}
	}
	return s
}

// cpuPercent uses the Docker CLI's formula: the change in container CPU time
// over the change in system CPU time, scaled by the online CPU count.
func cpuPercent(raw *container.StatsResponse) float64 {
	cpuDelta := float64(raw.CPUStats.CPUUsage.TotalUsage) - float64(raw.PreCPUStats.CPUUsage.TotalUsage)
	systemDelta := float64(raw.CPUStats.SystemUsage) - float64(raw.PreCPUStats.SystemUsage)
	onlineCPUs := float64(raw.CPUStats.OnlineCPUs)
	if onlineCPUs == 0 {
		onlineCPUs = float64(len(raw.CPUStats.CPUUsage.PercpuUsage))
	}
	if systemDelta > 0 && cpuDelta > 0 && onlineCPUs > 0 {
		return (cpuDelta / systemDelta) * onlineCPUs * 100.0
	}
	return 0
}
