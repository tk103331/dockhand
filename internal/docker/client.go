package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

// DefaultTimeout bounds each non-streaming request when the caller's context
// has no deadline of its own.
const DefaultTimeout = 15 * time.Second

// PingInfo is what the daemon reports about itself when pinged.
type PingInfo struct {
	APIVersion   string
	OSType       string
	Experimental bool
}

// RemoveOptions controls Remove.
type RemoveOptions struct {
	// Force kills a running container instead of refusing to remove it.
	Force bool
	// RemoveVolumes also removes the container's anonymous volumes.
	RemoveVolumes bool
}

// ImageRemoveOptions controls RemoveImage.
type ImageRemoveOptions struct {
	// Force removes the image even when a stopped container uses it.
	Force bool
	// PruneChildren also removes untagged parent layers.
	PruneChildren bool
}

// PruneResult reports what PruneImages removed.
type PruneResult struct {
	// Deleted is the number of deleted or untagged image references.
	Deleted int
	// Reclaimed is the disk space freed, in bytes.
	Reclaimed uint64
}

// LogOptions controls Logs. When neither Stdout nor Stderr is set, both are
// requested.
type LogOptions struct {
	Stdout     bool
	Stderr     bool
	Follow     bool
	Timestamps bool
	Details    bool
	// Tail is the number of lines from the end ("all" or "" for everything).
	Tail string
	// Since and Until are RFC 3339 timestamps or Unix timestamps (optional).
	Since string
	Until string
}

// Engine is the set of Docker operations Dockhand needs. Implementations are
// safe for concurrent use, and every method returns a typed *Error when it
// fails, including when the daemon is unreachable.
type Engine interface {
	// Host is the daemon endpoint this engine talks to.
	Host() string
	// Close releases the engine's resources.
	Close() error

	// Ping checks that the daemon is reachable and negotiates the API version.
	Ping(ctx context.Context) (PingInfo, error)
	// ListContainers lists running containers, or all containers when all is true.
	ListContainers(ctx context.Context, all bool) ([]container.Summary, error)
	// Inspect returns the full details of one container.
	Inspect(ctx context.Context, id string) (container.InspectResponse, error)
	// Start starts a stopped container.
	Start(ctx context.Context, id string) error
	// Stop stops a running container, waiting up to timeout seconds when set.
	Stop(ctx context.Context, id string, timeout *int) error
	// Restart restarts a container, waiting up to timeout seconds when set.
	Restart(ctx context.Context, id string, timeout *int) error
	// Remove deletes a container.
	Remove(ctx context.Context, id string, opts RemoveOptions) error
	// Pause pauses a running container.
	Pause(ctx context.Context, id string) error
	// Unpause resumes a paused container.
	Unpause(ctx context.Context, id string) error
	// Rename changes a container's name.
	Rename(ctx context.Context, id, newName string) error
	// PruneContainers deletes stopped containers.
	PruneContainers(ctx context.Context) (PruneResult, error)
	// CopyFromContainer fetches a tar archive stream of path inside a container.
	CopyFromContainer(ctx context.Context, id, path string) (io.ReadCloser, error)
	// CopyToContainer extracts a tar archive stream into dstDir inside a container.
	CopyToContainer(ctx context.Context, id, dstDir string, content io.Reader) error
	// ContainerTop lists processes running inside a container.
	ContainerTop(ctx context.Context, id string) (ContainerTopResult, error)
	// ContainerDiff lists filesystem changes in a container's writable layer.
	ContainerDiff(ctx context.Context, id string) ([]container.FilesystemChange, error)
	// ContainerCommit creates a new image from a container's current state.
	ContainerCommit(ctx context.Context, id, ref, comment string) (string, error)
	// ContainerUpdate updates resource limits and restart policy of a container in place.
	ContainerUpdate(ctx context.Context, id string, spec ContainerUpdateSpec) error
	// Logs opens the container's log stream. The caller reads and closes it;
	// the stream is multiplexed (stdcopy) unless the container has a TTY.
	Logs(ctx context.Context, id string, opts LogOptions) (io.ReadCloser, error)
	// ListImages lists images, including intermediate ones when all is true.
	ListImages(ctx context.Context, all bool) ([]image.Summary, error)
	// ImageInspect returns detailed metadata for one image.
	ImageInspect(ctx context.Context, id string) (image.InspectResponse, error)
	// ImageHistory returns layer history for one image.
	ImageHistory(ctx context.Context, id string) ([]image.HistoryResponseItem, error)
	// ImageSearch searches Docker Hub / registry for images matching term.
	ImageSearch(ctx context.Context, term string, limit int) ([]registry.SearchResult, error)
	// ImageTag creates a new tag target pointing to source image.
	ImageTag(ctx context.Context, source, target string) error
	// ImageSave exports one or more images as a tar archive stream.
	ImageSave(ctx context.Context, refs []string) (io.ReadCloser, error)
	// ImageLoad imports images from a tar archive stream.
	ImageLoad(ctx context.Context, input io.Reader) (string, error)
	// ListVolumes lists volumes.
	ListVolumes(ctx context.Context) ([]volume.Volume, error)
	// CreateVolume creates a named volume.
	CreateVolume(ctx context.Context, name, driver string) (volume.Volume, error)
	// PruneVolumes deletes unused volumes.
	PruneVolumes(ctx context.Context) (PruneResult, error)
	// ListNetworks lists networks.
	ListNetworks(ctx context.Context) ([]network.Summary, error)
	// InspectNetwork returns full details of one network.
	InspectNetwork(ctx context.Context, id string) (network.Inspect, error)
	// CreateNetwork creates a network and returns its ID.
	CreateNetwork(ctx context.Context, spec NetworkCreateSpec) (string, error)
	// RemoveNetwork deletes a network by ID or name.
	RemoveNetwork(ctx context.Context, id string) error
	// PruneNetworks deletes unused networks.
	PruneNetworks(ctx context.Context) (PruneResult, error)
	// NetworkConnect attaches containerID to networkID.
	NetworkConnect(ctx context.Context, networkID, containerID string) error
	// NetworkDisconnect detaches containerID from networkID.
	NetworkDisconnect(ctx context.Context, networkID, containerID string, force bool) error
	// Info returns system-wide information about the daemon.
	Info(ctx context.Context) (system.Info, error)
	// DiskUsage returns disk usage broken down by resource type.
	DiskUsage(ctx context.Context) (DiskUsageSummary, error)
	// PruneBuildCache deletes unused build cache entries.
	PruneBuildCache(ctx context.Context) (PruneResult, error)
	// RemoveImage deletes an image by ID or reference.
	RemoveImage(ctx context.Context, id string, opts ImageRemoveOptions) error
	// PruneImages removes dangling (untagged) images.
	PruneImages(ctx context.Context) (PruneResult, error)
	// RemoveVolume deletes a volume by name.
	RemoveVolume(ctx context.Context, name string, force bool) error

	// Exec runs a command in a container and returns its combined output and
	// exit code. Cancel ctx to abort the command and close the connection.
	Exec(ctx context.Context, containerID string, cmd []string, tty bool) (ExecResult, error)
	// ExecInteractive attaches a terminal until Close or context cancellation.
	ExecInteractive(ctx context.Context, containerID string, cmd []string) (ExecSession, error)
	// Stats returns one point-in-time resource sample for a container.
	Stats(ctx context.Context, containerID string) (StatsSample, error)
	// Events streams daemon events since a timestamp or duration ("" for
	// live events). The stream's Events channel closes when ctx is done or the
	// stream ends; its Err channel carries the subscription's terminal failure,
	// if any, such as an immediate connection error or a mid-stream decode
	// failure. Callers should reopen the stream after receiving an error.
	Events(ctx context.Context, since string) (EventStream, error)
	// ImagePull pulls ref into the daemon and calls progress for each message.
	ImagePull(ctx context.Context, ref string, progress func(PullProgress)) (PullResult, error)
	// ContainerCreate creates a container described by spec and returns its ID.
	// When creation succeeds but AutoStart fails, the result's StartErr holds
	// the distinct start failure while ID is set.
	ContainerCreate(ctx context.Context, spec ContainerSpec) (ContainerCreateResult, error)
}

// Options configures New.
type Options struct {
	// Host is the daemon endpoint. Empty resolves it with ResolveHost.
	Host string
	// Timeout bounds each non-streaming request that has no deadline of its
	// own. Zero uses DefaultTimeout.
	Timeout time.Duration
}

// Client is the Engine backed by github.com/moby/moby/client.
//
// A Client is always usable: when the endpoint is malformed or the daemon is
// down, construction still succeeds and each operation returns a typed *Error.
type Client struct {
	host    string
	cli     *client.Client
	initErr *Error
	timeout time.Duration
}

// New creates an Engine for the Docker daemon. It never returns nil and never
// fails; endpoint and connection problems surface as *Error from each method.
func New(opts Options) *Client {
	host := strings.TrimSpace(opts.Host)
	if host == "" {
		host = ResolveHost()
	} else {
		host = normalizeHost(host)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	c := &Client{host: host, timeout: timeout}
	proto, addr, ok := strings.Cut(host, "://")
	if !ok || proto == "" || addr == "" {
		c.initErr = &Error{
			Op:      "New",
			Kind:    KindInvalid,
			Host:    host,
			Message: fmt.Sprintf("The Docker daemon endpoint %q is not valid.", host),
			Err:     errors.New("endpoint must look like scheme://address, e.g. unix:///var/run/docker.sock"),
		}
		return c
	}
	cli, err := client.NewClientWithOpts(
		client.WithHost(host),
		client.WithAPIVersionNegotiation(),
	)
	if err != nil {
		c.initErr = &Error{
			Op:      "New",
			Kind:    KindInvalid,
			Host:    host,
			Message: fmt.Sprintf("The Docker daemon endpoint %q is not valid.", host),
			Err:     err,
		}
		return c
	}
	c.cli = cli
	return c
}

// Host implements Engine.
func (c *Client) Host() string {
	if c == nil {
		return ""
	}
	return c.host
}

// Close implements Engine.
func (c *Client) Close() error {
	if c == nil || c.cli == nil {
		return nil
	}
	return c.cli.Close()
}

// Ping implements Engine.
func (c *Client) Ping(ctx context.Context) (PingInfo, error) {
	ctx, cancel, e := c.prepare(ctx, "Ping", c.unaryTimeout())
	if e != nil {
		return PingInfo{}, e
	}
	defer cancel()
	res, err := c.cli.Ping(ctx, client.PingOptions{NegotiateAPIVersion: true})
	if err != nil {
		return PingInfo{}, c.wrap("Ping", err)
	}
	return PingInfo{
		APIVersion:   res.APIVersion,
		OSType:       res.OSType,
		Experimental: res.Experimental,
	}, nil
}

// ListContainers implements Engine.
func (c *Client) ListContainers(ctx context.Context, all bool) ([]container.Summary, error) {
	ctx, cancel, e := c.prepare(ctx, "ListContainers", c.unaryTimeout())
	if e != nil {
		return nil, e
	}
	defer cancel()
	res, err := c.cli.ContainerList(ctx, client.ContainerListOptions{All: all})
	if err != nil {
		return nil, c.wrap("ListContainers", err)
	}
	return res.Items, nil
}

// Inspect implements Engine.
func (c *Client) Inspect(ctx context.Context, id string) (container.InspectResponse, error) {
	ctx, cancel, e := c.prepareID(ctx, "Inspect", id, c.unaryTimeout())
	if e != nil {
		return container.InspectResponse{}, e
	}
	defer cancel()
	res, err := c.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return container.InspectResponse{}, c.wrap("Inspect", err)
	}
	return res.Container, nil
}

// Start implements Engine.
func (c *Client) Start(ctx context.Context, id string) error {
	ctx, cancel, e := c.prepareID(ctx, "Start", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return c.wrap("Start", err)
}

// Stop implements Engine.
func (c *Client) Stop(ctx context.Context, id string, timeout *int) error {
	ctx, cancel, e := c.prepareID(ctx, "Stop", id, waitTimeout(c.unaryTimeout(), timeout))
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: timeout})
	return c.wrap("Stop", err)
}

// Restart implements Engine.
func (c *Client) Restart(ctx context.Context, id string, timeout *int) error {
	ctx, cancel, e := c.prepareID(ctx, "Restart", id, waitTimeout(c.unaryTimeout(), timeout))
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.ContainerRestart(ctx, id, client.ContainerRestartOptions{Timeout: timeout})
	return c.wrap("Restart", err)
}

// Remove implements Engine.
func (c *Client) Remove(ctx context.Context, id string, opts RemoveOptions) error {
	ctx, cancel, e := c.prepareID(ctx, "Remove", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{
		Force:         opts.Force,
		RemoveVolumes: opts.RemoveVolumes,
	})
	return c.wrap("Remove", err)
}

// Logs implements Engine. Logs is a stream, so it gets no default timeout; the
// caller bounds it with ctx and closes the returned reader when done.
func (c *Client) Logs(ctx context.Context, id string, opts LogOptions) (io.ReadCloser, error) {
	ctx, _, e := c.prepareID(ctx, "Logs", id, 0)
	if e != nil {
		return nil, e
	}
	stdout, stderr := opts.Stdout, opts.Stderr
	if !stdout && !stderr {
		stdout, stderr = true, true
	}
	res, err := c.cli.ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: stdout,
		ShowStderr: stderr,
		Since:      opts.Since,
		Until:      opts.Until,
		Timestamps: opts.Timestamps,
		Follow:     opts.Follow,
		Tail:       opts.Tail,
		Details:    opts.Details,
	})
	if err != nil {
		return nil, c.wrap("Logs", err)
	}
	if res == nil {
		return nil, &Error{Op: "Logs", Kind: KindUnknown, Host: c.host, Message: "The Docker daemon returned an empty log stream."}
	}
	return res, nil
}

// ListImages implements Engine.
func (c *Client) ListImages(ctx context.Context, all bool) ([]image.Summary, error) {
	ctx, cancel, e := c.prepare(ctx, "ListImages", c.unaryTimeout())
	if e != nil {
		return nil, e
	}
	defer cancel()
	res, err := c.cli.ImageList(ctx, client.ImageListOptions{All: all})
	if err != nil {
		return nil, c.wrap("ListImages", err)
	}
	return res.Items, nil
}

// ListVolumes implements Engine.
func (c *Client) ListVolumes(ctx context.Context) ([]volume.Volume, error) {
	ctx, cancel, e := c.prepare(ctx, "ListVolumes", c.unaryTimeout())
	if e != nil {
		return nil, e
	}
	defer cancel()
	res, err := c.cli.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return nil, c.wrap("ListVolumes", err)
	}
	return res.Items, nil
}

// ListNetworks implements Engine.
func (c *Client) ListNetworks(ctx context.Context) ([]network.Summary, error) {
	ctx, cancel, e := c.prepare(ctx, "ListNetworks", c.unaryTimeout())
	if e != nil {
		return nil, e
	}
	defer cancel()
	res, err := c.cli.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, c.wrap("ListNetworks", err)
	}
	return res.Items, nil
}

// Info implements Engine.
func (c *Client) Info(ctx context.Context) (system.Info, error) {
	ctx, cancel, e := c.prepare(ctx, "Info", c.unaryTimeout())
	if e != nil {
		return system.Info{}, e
	}
	defer cancel()
	res, err := c.cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return system.Info{}, c.wrap("Info", err)
	}
	return res.Info, nil
}

// RemoveImage implements Engine.
func (c *Client) RemoveImage(ctx context.Context, id string, opts ImageRemoveOptions) error {
	ctx, cancel, e := c.prepareID(ctx, "RemoveImage", id, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.ImageRemove(ctx, id, client.ImageRemoveOptions{
		Force:         opts.Force,
		PruneChildren: opts.PruneChildren,
	})
	return c.wrap("RemoveImage", err)
}

// PruneImages implements Engine.
func (c *Client) PruneImages(ctx context.Context) (PruneResult, error) {
	ctx, cancel, e := c.prepare(ctx, "PruneImages", c.unaryTimeout())
	if e != nil {
		return PruneResult{}, e
	}
	defer cancel()
	res, err := c.cli.ImagePrune(ctx, client.ImagePruneOptions{})
	if err != nil {
		return PruneResult{}, c.wrap("PruneImages", err)
	}
	return PruneResult{
		Deleted:   len(res.Report.ImagesDeleted),
		Reclaimed: res.Report.SpaceReclaimed,
	}, nil
}

// RemoveVolume implements Engine.
func (c *Client) RemoveVolume(ctx context.Context, name string, force bool) error {
	ctx, cancel, e := c.prepareID(ctx, "RemoveVolume", name, c.unaryTimeout())
	if e != nil {
		return e
	}
	defer cancel()
	_, err := c.cli.VolumeRemove(ctx, name, client.VolumeRemoveOptions{Force: force})
	return c.wrap("RemoveVolume", err)
}

// unaryTimeout is the default timeout for non-streaming requests, safe on a
// nil or zero Client.
func (c *Client) unaryTimeout() time.Duration {
	if c == nil || c.timeout <= 0 {
		return DefaultTimeout
	}
	return c.timeout
}

// prepare validates the receiver and context and applies the default timeout
// to unary calls.
func (c *Client) prepare(ctx context.Context, op string, timeout time.Duration) (context.Context, context.CancelFunc, *Error) {
	if c == nil || c.initErr != nil || c.cli == nil {
		e := &Error{Op: op, Kind: KindUnavailable, Message: "Docker is not available: the engine client was not initialized."}
		if c != nil {
			e.Host = c.host
			if c.initErr != nil {
				e.Kind = c.initErr.Kind
				e.Message = c.initErr.Message
				e.Err = c.initErr
				e.Op = op
				e.Host = c.host
			}
		}
		return nil, nil, e
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout > 0 {
		if _, ok := ctx.Deadline(); !ok {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			return ctx, cancel, nil
		}
	}
	return ctx, func() {}, nil
}

// prepareID is prepare plus the shared check that a container ID was given.
func (c *Client) prepareID(ctx context.Context, op, id string, timeout time.Duration) (context.Context, context.CancelFunc, *Error) {
	ctx, cancel, e := c.prepare(ctx, op, timeout)
	if e != nil {
		return ctx, cancel, e
	}
	if strings.TrimSpace(id) == "" {
		cancel()
		return nil, nil, &Error{
			Op:      op,
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "An ID or name is required.",
		}
	}
	return ctx, cancel, nil
}

func (c *Client) wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	host := ""
	if c != nil {
		host = c.host
	}
	return classify(op, host, err)
}

// waitTimeout leaves headroom beyond a stop/restart grace period so the
// request context does not expire before the daemon's own timeout does.
func waitTimeout(base time.Duration, timeout *int) time.Duration {
	if timeout == nil || *timeout <= 0 {
		return base
	}
	d := time.Duration(*timeout)*time.Second + 10*time.Second
	if d > base {
		return d
	}
	return base
}
