package docker

import (
	"context"
	"encoding/json"
	"strings"
	"time"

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
	// Raw cumulative CPU counters allow callers polling over time to compute
	// CPU% deltas even when a daemon omits or repeats precpu_stats (such as
	// one-shot snapshots or lightweight runtimes like Kiri).
	CPUTotalUsage  uint64
	CPUSystemUsage uint64
	OnlineCPUs     uint32
}

// Stats implements Engine. It requests a single stats response (with the
// daemon's previous sample included so CPU percent can be computed) and
// decodes it into a StatsSample. If the daemon returns an empty snapshot for
// stream=false, it falls back to one-shot=true and then a single frame from
// stream=true.
func (c *Client) Stats(ctx context.Context, containerID string) (StatsSample, error) {
	ctx, cancel, e := c.prepareID(ctx, "Stats", containerID, c.unaryTimeout())
	if e != nil {
		return StatsSample{}, e
	}
	defer cancel()

	raw, err := c.fetchStatsOnce(ctx, containerID, client.ContainerStatsOptions{
		Stream:                false,
		IncludePreviousSample: true,
	})
	if err != nil {
		return StatsSample{}, err
	}
	if isEmptyStats(&raw) {
		if alt, altErr := c.fetchStatsOnce(ctx, containerID, client.ContainerStatsOptions{
			Stream:                false,
			IncludePreviousSample: false,
		}); altErr == nil && !isEmptyStats(&alt) {
			raw = alt
		} else {
			streamCtx, streamCancel := context.WithTimeout(ctx, 3*time.Second)
			altStream, streamErr := c.fetchStatsOnce(streamCtx, containerID, client.ContainerStatsOptions{
				Stream: true,
			})
			streamCancel()
			if streamErr == nil && !isEmptyStats(&altStream) {
				raw = altStream
			}
		}
	}
	return sampleFromStats(&raw), nil
}

func (c *Client) fetchStatsOnce(ctx context.Context, containerID string, opts client.ContainerStatsOptions) (container.StatsResponse, error) {
	res, err := c.cli.ContainerStats(ctx, containerID, opts)
	if err != nil {
		return container.StatsResponse{}, c.wrap("Stats", err)
	}
	if res.Body == nil {
		return container.StatsResponse{}, &Error{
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
			return container.StatsResponse{}, c.wrap("Stats", ctxErr)
		}
		return container.StatsResponse{}, c.wrap("Stats", err)
	}
	return raw, nil
}

// isEmptyStats reports whether a decoded stats response carries no resource
// measurements at all (e.g. a stopped container or a daemon quirk on
// stream=false).
func isEmptyStats(raw *container.StatsResponse) bool {
	if raw == nil {
		return true
	}
	return raw.CPUStats.CPUUsage.TotalUsage == 0 &&
		raw.MemoryStats.Usage == 0 &&
		raw.MemoryStats.PrivateWorkingSet == 0 &&
		raw.MemoryStats.Limit == 0 &&
		raw.PidsStats.Current == 0 &&
		len(raw.Networks) == 0 &&
		len(raw.BlkioStats.IoServiceBytesRecursive) == 0
}

func sampleFromStats(raw *container.StatsResponse) StatsSample {
	online := raw.CPUStats.OnlineCPUs
	if online == 0 {
		online = uint32(len(raw.CPUStats.CPUUsage.PercpuUsage))
	}
	memLimit := raw.MemoryStats.Limit
	if memLimit == 0 && raw.MemoryStats.Commit > 0 {
		memLimit = raw.MemoryStats.Commit
	}
	s := StatsSample{
		CPUPercent:     cpuPercent(raw),
		MemoryUsage:    memoryUsage(raw.MemoryStats),
		MemoryLimit:    memLimit,
		PIDs:           raw.PidsStats.Current,
		CPUTotalUsage:  raw.CPUStats.CPUUsage.TotalUsage,
		CPUSystemUsage: raw.CPUStats.SystemUsage,
		OnlineCPUs:     online,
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
	if s.BlockRead == 0 && s.BlockWrite == 0 {
		s.BlockRead = raw.StorageStats.ReadSizeBytes
		s.BlockWrite = raw.StorageStats.WriteSizeBytes
	}
	return s
}

// memoryUsage matches Docker CLI's memory usage calculation: subtracting
// reclaimable page cache (inactive_file on cgroup v2, total_inactive_file or
// cache on cgroup v1) on Linux, and falling back to PrivateWorkingSet on
// Windows containers.
func memoryUsage(m container.MemoryStats) uint64 {
	if m.Usage == 0 && m.PrivateWorkingSet > 0 {
		return m.PrivateWorkingSet
	}
	usage := m.Usage
	if len(m.Stats) > 0 {
		if v, ok := m.Stats["inactive_file"]; ok && v < usage {
			return usage - v
		}
		if v, ok := m.Stats["total_inactive_file"]; ok && v < usage {
			return usage - v
		}
		if v, ok := m.Stats["cache"]; ok && v < usage {
			return usage - v
		}
	}
	return usage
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
	// Windows containers report CPU intervals via Read/PreRead and NumProcs.
	if raw.NumProcs > 0 && cpuDelta > 0 && !raw.Read.IsZero() && !raw.PreRead.IsZero() {
		possIntervals := uint64(raw.Read.Sub(raw.PreRead).Nanoseconds()) / 100 * uint64(raw.NumProcs)
		if possIntervals > 0 {
			return (cpuDelta / float64(possIntervals)) * 100.0
		}
	}
	return 0
}
