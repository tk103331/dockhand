package docker

import (
	"context"
	"io"
	"strings"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

// NetworkCreateSpec describes a network to create.
type NetworkCreateSpec struct {
	Name     string
	Driver   string
	Internal bool
}

// DiskUsageBucket summarizes disk usage for one Docker resource category.
type DiskUsageBucket struct {
	TotalCount  int64
	ActiveCount int64
	TotalSize   int64
	Reclaimable int64
}

// DiskUsageSummary reports system disk usage across Docker resources.
type DiskUsageSummary struct {
	Images          DiskUsageBucket
	Containers      DiskUsageBucket
	Volumes         DiskUsageBucket
	BuildCache      DiskUsageBucket
	BuildCacheItems []build.CacheRecord
	VolumeItems     []volume.Volume
}

// TotalSize returns the combined disk usage across all buckets.
func (d DiskUsageSummary) TotalSize() int64 {
	return d.Images.TotalSize + d.Containers.TotalSize + d.Volumes.TotalSize + d.BuildCache.TotalSize
}

// TotalReclaimable returns the combined reclaimable space across all buckets.
func (d DiskUsageSummary) TotalReclaimable() int64 {
	return d.Images.Reclaimable + d.Containers.Reclaimable + d.Volumes.Reclaimable + d.BuildCache.Reclaimable
}

// Pause implements Engine.
func (c *Client) Pause(ctx context.Context, id string) error {
	ctx, cancel, e := c.prepareID(ctx, "Pause", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.ContainerPause(ctx, id, client.ContainerPauseOptions{})
	return c.wrap("Pause", err)
}

// Unpause implements Engine.
func (c *Client) Unpause(ctx context.Context, id string) error {
	ctx, cancel, e := c.prepareID(ctx, "Unpause", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.ContainerUnpause(ctx, id, client.ContainerUnpauseOptions{})
	return c.wrap("Unpause", err)
}

// Rename implements Engine.
func (c *Client) Rename(ctx context.Context, id, newName string) error {
	ctx, cancel, e := c.prepareID(ctx, "Rename", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	name := strings.TrimSpace(newName)
	if name == "" {
		return &Error{
			Op:      "Rename",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A new container name is required.",
		}
	}
	_, err := c.cli.ContainerRename(ctx, id, client.ContainerRenameOptions{NewName: name})
	return c.wrap("Rename", err)
}

// PruneContainers implements Engine.
func (c *Client) PruneContainers(ctx context.Context) (PruneResult, error) {
	ctx, cancel, e := c.prepare(ctx, "PruneContainers", c.unaryTimeout())
	if e != nil {
		return PruneResult{}, e
	}
	defer cancel()
	res, err := c.cli.ContainerPrune(ctx, client.ContainerPruneOptions{})
	if err != nil {
		return PruneResult{}, c.wrap("PruneContainers", err)
	}
	return PruneResult{
		Deleted:   len(res.Report.ContainersDeleted),
		Reclaimed: res.Report.SpaceReclaimed,
	}, nil
}

// CopyFromContainer implements Engine. The caller must close the returned reader.
func (c *Client) CopyFromContainer(ctx context.Context, id, path string) (io.ReadCloser, error) {
	ctx, _, e := c.prepareID(ctx, "CopyFromContainer", id, 0)
	if e != nil {
		return nil, e
	}
	p := strings.TrimSpace(path)
	if p == "" {
		return nil, &Error{
			Op:      "CopyFromContainer",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A container path is required.",
		}
	}
	res, err := c.cli.CopyFromContainer(ctx, id, client.CopyFromContainerOptions{SourcePath: p})
	if err != nil {
		return nil, c.wrap("CopyFromContainer", err)
	}
	if res.Content == nil {
		return nil, &Error{Op: "CopyFromContainer", Kind: KindUnknown, Host: c.host, Message: "The Docker daemon returned an empty archive stream."}
	}
	return res.Content, nil
}

// ImageInspect implements Engine.
func (c *Client) ImageInspect(ctx context.Context, id string) (image.InspectResponse, error) {
	ctx, cancel, e := c.prepareID(ctx, "ImageInspect", id, c.unaryTimeout())
	if e != nil {
		return image.InspectResponse{}, e
	}
	defer cancel()
	res, err := c.cli.ImageInspect(ctx, id)
	if err != nil {
		return image.InspectResponse{}, c.wrap("ImageInspect", err)
	}
	return res.InspectResponse, nil
}

// ImageHistory implements Engine.
func (c *Client) ImageHistory(ctx context.Context, id string) ([]image.HistoryResponseItem, error) {
	ctx, cancel, e := c.prepareID(ctx, "ImageHistory", id, c.unaryTimeout())
	if e != nil {
		return nil, e
	}
	defer cancel()
	res, err := c.cli.ImageHistory(ctx, id)
	if err != nil {
		return nil, c.wrap("ImageHistory", err)
	}
	return res.Items, nil
}

// CreateVolume implements Engine.
func (c *Client) CreateVolume(ctx context.Context, name, driver string) (volume.Volume, error) {
	ctx, cancel, e := c.prepare(ctx, "CreateVolume", c.unaryTimeout())
	if e != nil {
		return volume.Volume{}, e
	}
	defer cancel()
	opts := client.VolumeCreateOptions{
		Name:   strings.TrimSpace(name),
		Driver: strings.TrimSpace(driver),
	}
	res, err := c.cli.VolumeCreate(ctx, opts)
	if err != nil {
		return volume.Volume{}, c.wrap("CreateVolume", err)
	}
	return res.Volume, nil
}

// PruneVolumes implements Engine.
func (c *Client) PruneVolumes(ctx context.Context) (PruneResult, error) {
	ctx, cancel, e := c.prepare(ctx, "PruneVolumes", c.unaryTimeout())
	if e != nil {
		return PruneResult{}, e
	}
	defer cancel()
	res, err := c.cli.VolumePrune(ctx, client.VolumePruneOptions{})
	if err != nil {
		return PruneResult{}, c.wrap("PruneVolumes", err)
	}
	return PruneResult{
		Deleted:   len(res.Report.VolumesDeleted),
		Reclaimed: res.Report.SpaceReclaimed,
	}, nil
}

// InspectNetwork implements Engine.
func (c *Client) InspectNetwork(ctx context.Context, id string) (network.Inspect, error) {
	ctx, cancel, e := c.prepareID(ctx, "InspectNetwork", id, c.unaryTimeout())
	if e != nil {
		return network.Inspect{}, e
	}
	defer cancel()
	res, err := c.cli.NetworkInspect(ctx, id, client.NetworkInspectOptions{})
	if err != nil {
		return network.Inspect{}, c.wrap("InspectNetwork", err)
	}
	return res.Network, nil
}

// CreateNetwork implements Engine.
func (c *Client) CreateNetwork(ctx context.Context, spec NetworkCreateSpec) (string, error) {
	ctx, cancel, e := c.prepare(ctx, "CreateNetwork", c.unaryTimeout())
	if e != nil {
		return "", e
	}
	defer cancel()
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		return "", &Error{
			Op:      "CreateNetwork",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A network name is required.",
		}
	}
	driver := strings.TrimSpace(spec.Driver)
	res, err := c.cli.NetworkCreate(ctx, name, client.NetworkCreateOptions{
		Driver:   driver,
		Internal: spec.Internal,
	})
	if err != nil {
		return "", c.wrap("CreateNetwork", err)
	}
	return res.ID, nil
}

// RemoveNetwork implements Engine.
func (c *Client) RemoveNetwork(ctx context.Context, id string) error {
	ctx, cancel, e := c.prepareID(ctx, "RemoveNetwork", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.NetworkRemove(ctx, id, client.NetworkRemoveOptions{})
	return c.wrap("RemoveNetwork", err)
}

// PruneNetworks implements Engine.
func (c *Client) PruneNetworks(ctx context.Context) (PruneResult, error) {
	ctx, cancel, e := c.prepare(ctx, "PruneNetworks", c.unaryTimeout())
	if e != nil {
		return PruneResult{}, e
	}
	defer cancel()
	res, err := c.cli.NetworkPrune(ctx, client.NetworkPruneOptions{})
	if err != nil {
		return PruneResult{}, c.wrap("PruneNetworks", err)
	}
	return PruneResult{
		Deleted: len(res.Report.NetworksDeleted),
	}, nil
}

// DiskUsage implements Engine.
func (c *Client) DiskUsage(ctx context.Context) (DiskUsageSummary, error) {
	ctx, cancel, e := c.prepare(ctx, "DiskUsage", c.unaryTimeout())
	if e != nil {
		return DiskUsageSummary{}, e
	}
	defer cancel()
	res, err := c.cli.DiskUsage(ctx, client.DiskUsageOptions{
		Containers: true,
		Images:     true,
		Volumes:    true,
		BuildCache: true,
		Verbose:    true,
	})
	if err != nil {
		return DiskUsageSummary{}, c.wrap("DiskUsage", err)
	}
	return DiskUsageSummary{
		Images: DiskUsageBucket{
			TotalCount:  res.Images.TotalCount,
			ActiveCount: res.Images.ActiveCount,
			TotalSize:   res.Images.TotalSize,
			Reclaimable: res.Images.Reclaimable,
		},
		Containers: DiskUsageBucket{
			TotalCount:  res.Containers.TotalCount,
			ActiveCount: res.Containers.ActiveCount,
			TotalSize:   res.Containers.TotalSize,
			Reclaimable: res.Containers.Reclaimable,
		},
		Volumes: DiskUsageBucket{
			TotalCount:  res.Volumes.TotalCount,
			ActiveCount: res.Volumes.ActiveCount,
			TotalSize:   res.Volumes.TotalSize,
			Reclaimable: res.Volumes.Reclaimable,
		},
		BuildCache: DiskUsageBucket{
			TotalCount:  res.BuildCache.TotalCount,
			ActiveCount: res.BuildCache.ActiveCount,
			TotalSize:   res.BuildCache.TotalSize,
			Reclaimable: res.BuildCache.Reclaimable,
		},
		BuildCacheItems: res.BuildCache.Items,
		VolumeItems:     res.Volumes.Items,
	}, nil
}

// PruneBuildCache implements Engine.
func (c *Client) PruneBuildCache(ctx context.Context) (PruneResult, error) {
	ctx, cancel, e := c.prepare(ctx, "PruneBuildCache", c.unaryTimeout())
	if e != nil {
		return PruneResult{}, e
	}
	defer cancel()
	res, err := c.cli.BuildCachePrune(ctx, client.BuildCachePruneOptions{All: true})
	if err != nil {
		return PruneResult{}, c.wrap("PruneBuildCache", err)
	}
	return PruneResult{
		Deleted:   len(res.Report.CachesDeleted),
		Reclaimed: res.Report.SpaceReclaimed,
	}, nil
}
