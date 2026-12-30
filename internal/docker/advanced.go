package docker

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
)

// ContainerTopResult holds the process list running inside a container.
type ContainerTopResult struct {
	Titles    []string
	Processes [][]string
}

// ContainerUpdateSpec holds live resource and restart policy updates for a container.
type ContainerUpdateSpec struct {
	// MemoryBytes sets the memory limit in bytes (0 leaves it unchanged).
	MemoryBytes int64
	// NanoCPUs sets the CPU quota in units of 1e-9 CPUs (0 leaves it unchanged).
	NanoCPUs int64
	// RestartPolicy is "", "no", "always", "unless-stopped", or "on-failure[:N]".
	RestartPolicy string
}

// ContainerUpdate implements Engine.
func (c *Client) ContainerUpdate(ctx context.Context, id string, spec ContainerUpdateSpec) error {
	ctx, cancel, e := c.prepareID(ctx, "ContainerUpdate", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()

	var opts client.ContainerUpdateOptions
	if spec.MemoryBytes < 0 || spec.NanoCPUs < 0 {
		return &Error{
			Op:      "ContainerUpdate",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "Memory and CPU limits cannot be negative.",
		}
	}
	if spec.MemoryBytes > 0 || spec.NanoCPUs > 0 {
		res := &container.Resources{
			Memory:   spec.MemoryBytes,
			NanoCPUs: spec.NanoCPUs,
		}
		if spec.MemoryBytes > 0 {
			// Docker rejects updating Memory alone when the container's current
			// MemorySwap (0 or lower) is smaller than the new Memory limit.
			res.MemorySwap = 2 * spec.MemoryBytes
		}
		opts.Resources = res
	}
	if rpStr := strings.TrimSpace(spec.RestartPolicy); rpStr != "" {
		rp, err := parseRestartPolicy(rpStr)
		if err != nil {
			return &Error{
				Op:      "ContainerUpdate",
				Kind:    KindInvalid,
				Host:    c.host,
				Message: "The restart policy is not valid: " + err.Error(),
				Err:     err,
			}
		}
		if rpStr == string(container.RestartPolicyDisabled) {
			rp = container.RestartPolicy{Name: container.RestartPolicyDisabled}
		}
		opts.RestartPolicy = &rp
	}
	if opts.Resources == nil && opts.RestartPolicy == nil {
		return &Error{
			Op:      "ContainerUpdate",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "Specify at least one resource limit or restart policy to update.",
		}
	}
	_, err := c.cli.ContainerUpdate(ctx, id, opts)
	return c.wrap("ContainerUpdate", err)
}

// ContainerTop implements Engine.
func (c *Client) ContainerTop(ctx context.Context, id string) (ContainerTopResult, error) {
	ctx, cancel, e := c.prepareID(ctx, "ContainerTop", id, c.unaryTimeout())
	if e != nil {
		return ContainerTopResult{}, e
	}
	defer cancel()
	res, err := c.cli.ContainerTop(ctx, id, client.ContainerTopOptions{})
	if err != nil {
		return ContainerTopResult{}, c.wrap("ContainerTop", err)
	}
	return ContainerTopResult{
		Titles:    res.Titles,
		Processes: res.Processes,
	}, nil
}

// ContainerDiff implements Engine.
func (c *Client) ContainerDiff(ctx context.Context, id string) ([]container.FilesystemChange, error) {
	ctx, cancel, e := c.prepareID(ctx, "ContainerDiff", id, c.unaryTimeout())
	if e != nil {
		return nil, e
	}
	defer cancel()
	res, err := c.cli.ContainerDiff(ctx, id, client.ContainerDiffOptions{})
	if err != nil {
		return nil, c.wrap("ContainerDiff", err)
	}
	return res.Changes, nil
}

// ContainerCommit implements Engine.
func (c *Client) ContainerCommit(ctx context.Context, id, ref, comment string) (string, error) {
	ctx, cancel, e := c.prepareID(ctx, "ContainerCommit", id, c.unaryTimeout())
	if e != nil {
		return "", e
	}
	defer cancel()
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", &Error{
			Op:      "ContainerCommit",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "An image reference (e.g. myimage:latest) is required.",
		}
	}
	res, err := c.cli.ContainerCommit(ctx, id, client.ContainerCommitOptions{
		Reference: ref,
		Comment:   strings.TrimSpace(comment),
	})
	if err != nil {
		return "", c.wrap("ContainerCommit", err)
	}
	return res.ID, nil
}

// CopyToContainer implements Engine.
func (c *Client) CopyToContainer(ctx context.Context, id, dstDir string, content io.Reader) error {
	ctx, _, e := c.prepareID(ctx, "CopyToContainer", id, 0)
	if e != nil {
		return e
	}
	dstDir = strings.TrimSpace(dstDir)
	if dstDir == "" {
		dstDir = "/"
	}
	if content == nil {
		return &Error{
			Op:      "CopyToContainer",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "An archive stream is required.",
		}
	}
	_, err := c.cli.CopyToContainer(ctx, id, client.CopyToContainerOptions{
		DestinationPath:           dstDir,
		Content:                   content,
		AllowOverwriteDirWithFile: true,
	})
	return c.wrap("CopyToContainer", err)
}

// NetworkConnect implements Engine.
func (c *Client) NetworkConnect(ctx context.Context, networkID, containerID string) error {
	ctx, cancel, e := c.prepareID(ctx, "NetworkConnect", networkID, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return &Error{
			Op:      "NetworkConnect",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A container ID or name is required.",
		}
	}
	_, err := c.cli.NetworkConnect(ctx, networkID, client.NetworkConnectOptions{
		Container: containerID,
	})
	return c.wrap("NetworkConnect", err)
}

// NetworkDisconnect implements Engine.
func (c *Client) NetworkDisconnect(ctx context.Context, networkID, containerID string, force bool) error {
	ctx, cancel, e := c.prepareID(ctx, "NetworkDisconnect", networkID, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return &Error{
			Op:      "NetworkDisconnect",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A container ID or name is required.",
		}
	}
	_, err := c.cli.NetworkDisconnect(ctx, networkID, client.NetworkDisconnectOptions{
		Container: containerID,
		Force:     force,
	})
	return c.wrap("NetworkDisconnect", err)
}

// ImageSearch implements Engine.
func (c *Client) ImageSearch(ctx context.Context, term string, limit int) ([]registry.SearchResult, error) {
	ctx, cancel, e := c.prepare(ctx, "ImageSearch", c.unaryTimeout())
	if e != nil {
		return nil, e
	}
	defer cancel()
	term = strings.TrimSpace(term)
	if term == "" {
		return nil, &Error{
			Op:      "ImageSearch",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A search term is required.",
		}
	}
	if limit <= 0 {
		limit = 25
	}
	res, err := c.cli.ImageSearch(ctx, term, client.ImageSearchOptions{Limit: limit})
	if err != nil {
		return nil, c.wrap("ImageSearch", err)
	}
	return res.Items, nil
}

// ImageTag implements Engine.
func (c *Client) ImageTag(ctx context.Context, source, target string) error {
	ctx, cancel, e := c.prepareID(ctx, "ImageTag", source, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	target = strings.TrimSpace(target)
	if target == "" {
		return &Error{
			Op:      "ImageTag",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "A target image tag is required.",
		}
	}
	_, err := c.cli.ImageTag(ctx, client.ImageTagOptions{
		Source: strings.TrimSpace(source),
		Target: target,
	})
	return c.wrap("ImageTag", err)
}

// ImageSave implements Engine. The caller must close the returned tar reader.
func (c *Client) ImageSave(ctx context.Context, refs []string) (io.ReadCloser, error) {
	ctx, _, e := c.prepare(ctx, "ImageSave", 0)
	if e != nil {
		return nil, e
	}
	var clean []string
	for _, r := range refs {
		if t := strings.TrimSpace(r); t != "" {
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		return nil, &Error{
			Op:      "ImageSave",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "At least one image reference is required.",
		}
	}
	res, err := c.cli.ImageSave(ctx, clean)
	if err != nil {
		return nil, c.wrap("ImageSave", err)
	}
	return res, nil
}

// ImageLoad implements Engine. It streams a tar archive into the daemon and
// returns the daemon's summary message.
func (c *Client) ImageLoad(ctx context.Context, input io.Reader) (string, error) {
	ctx, _, e := c.prepare(ctx, "ImageLoad", 0)
	if e != nil {
		return "", e
	}
	if input == nil {
		return "", &Error{
			Op:      "ImageLoad",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "An image archive stream is required.",
		}
	}
	res, err := c.cli.ImageLoad(ctx, input)
	if err != nil {
		return "", c.wrap("ImageLoad", err)
	}
	defer func() { _ = res.Close() }()

	dec := json.NewDecoder(res)
	var lines []string
	for {
		var msg struct {
			Stream string `json:"stream"`
			Error  string `json:"error"`
		}
		if err := dec.Decode(&msg); err != nil {
			if err == io.EOF {
				break
			}
			break
		}
		if msg.Error != "" {
			return "", &Error{
				Op:      "ImageLoad",
				Kind:    KindInternal,
				Host:    c.host,
				Message: msg.Error,
			}
		}
		if s := strings.TrimSpace(msg.Stream); s != "" {
			lines = append(lines, s)
		}
	}
	return strings.Join(lines, "; "), nil
}
