package docker

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// ContainerCreateResult is the outcome of ContainerCreate. When creation
// succeeds but AutoStart fails, ID holds the created container and StartErr
// the distinct start failure, so the caller can offer a Start retry instead
// of creating a duplicate or hitting a name conflict.
type ContainerCreateResult struct {
	ID       string
	StartErr error
}

// PortSpec describes one published port for ContainerCreate.
type PortSpec struct {
	// HostPort is the host port to publish on; 0 lets Docker choose one.
	HostPort int
	// ContainerPort is the port inside the container (1-65535).
	ContainerPort int
	// Protocol is tcp, udp or sctp; empty means tcp.
	Protocol string
}

// ContainerSpec is the description of a container to create.
type ContainerSpec struct {
	Image         string
	Name          string
	Command       []string
	Env           []string
	WorkingDir    string
	Ports         []PortSpec
	Volumes       []string // Docker bind/volume specs such as "/host:/ctr" or "vol:/data:ro"
	AutoStart     bool
	RestartPolicy string
}

// PortBinding converts p to the Docker API's container-port key and host
// binding. The container port key is "<port>/<protocol>"; HostPort 0 becomes
// an empty host port so Docker picks an ephemeral one.
func (p PortSpec) PortBinding() (network.Port, network.PortBinding, error) {
	proto := strings.ToLower(strings.TrimSpace(p.Protocol))
	if proto == "" {
		proto = "tcp"
	}
	switch proto {
	case "tcp", "udp", "sctp":
	default:
		return network.Port{}, network.PortBinding{}, fmt.Errorf("unknown protocol %q (use tcp, udp or sctp)", p.Protocol)
	}
	if p.ContainerPort < 1 || p.ContainerPort > 65535 {
		return network.Port{}, network.PortBinding{}, fmt.Errorf("container port %d is out of range (1-65535)", p.ContainerPort)
	}
	if p.HostPort < 0 || p.HostPort > 65535 {
		return network.Port{}, network.PortBinding{}, fmt.Errorf("host port %d is out of range (0-65535)", p.HostPort)
	}
	port, err := network.ParsePort(strconv.Itoa(p.ContainerPort) + "/" + proto)
	if err != nil {
		return network.Port{}, network.PortBinding{}, fmt.Errorf("container port %d is not valid: %w", p.ContainerPort, err)
	}
	hostPort := ""
	if p.HostPort > 0 {
		hostPort = strconv.Itoa(p.HostPort)
	}
	return port, network.PortBinding{HostPort: hostPort}, nil
}

func parseRestartPolicy(s string) (container.RestartPolicy, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == string(container.RestartPolicyDisabled) {
		return container.RestartPolicy{}, nil
	}
	name, retries, hasRetries := strings.Cut(s, ":")
	policy := container.RestartPolicy{Name: container.RestartPolicyMode(name)}
	switch policy.Name {
	case container.RestartPolicyAlways, container.RestartPolicyUnlessStopped, container.RestartPolicyOnFailure:
	default:
		return container.RestartPolicy{}, fmt.Errorf("unknown restart policy %q (use no, always, on-failure or unless-stopped)", s)
	}
	if hasRetries {
		if policy.Name != container.RestartPolicyOnFailure {
			return container.RestartPolicy{}, fmt.Errorf("restart policy %q does not take a retry count", name)
		}
		n, err := strconv.Atoi(retries)
		if err != nil || n < 0 {
			return container.RestartPolicy{}, fmt.Errorf("restart policy retry count %q is not valid", retries)
		}
		policy.MaximumRetryCount = n
	}
	return policy, nil
}

// ContainerCreate implements Engine. It builds the daemon's container config
// and host config from spec, creates the container, optionally starts it, and
// returns the new container ID. When creation succeeds but starting fails, the
// result carries the ID and a distinct StartErr rather than an error, so the
// created container is not lost.
func (c *Client) ContainerCreate(ctx context.Context, spec ContainerSpec) (ContainerCreateResult, error) {
	ctx, cancel, e := c.prepare(ctx, "ContainerCreate", c.unaryTimeout())
	if e != nil {
		return ContainerCreateResult{}, e
	}
	defer cancel()

	image := strings.TrimSpace(spec.Image)
	if image == "" {
		return ContainerCreateResult{}, &Error{
			Op:      "ContainerCreate",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "An image is required.",
		}
	}
	restartPolicy, err := parseRestartPolicy(spec.RestartPolicy)
	if err != nil {
		return ContainerCreateResult{}, &Error{
			Op:      "ContainerCreate",
			Kind:    KindInvalid,
			Host:    c.host,
			Message: "The restart policy is not valid: " + err.Error(),
			Err:     err,
		}
	}

	cfg := &container.Config{
		Image:      image,
		Cmd:        spec.Command,
		Env:        spec.Env,
		WorkingDir: spec.WorkingDir,
	}
	hostCfg := &container.HostConfig{
		Binds:           spec.Volumes,
		PublishAllPorts: false,
		RestartPolicy:   restartPolicy,
	}
	for _, ps := range spec.Ports {
		port, binding, err := ps.PortBinding()
		if err != nil {
			return ContainerCreateResult{}, &Error{
				Op:      "ContainerCreate",
				Kind:    KindInvalid,
				Host:    c.host,
				Message: "The port mapping is not valid: " + err.Error(),
				Err:     err,
			}
		}
		if cfg.ExposedPorts == nil {
			cfg.ExposedPorts = network.PortSet{}
		}
		cfg.ExposedPorts[port] = struct{}{}
		if hostCfg.PortBindings == nil {
			hostCfg.PortBindings = network.PortMap{}
		}
		hostCfg.PortBindings[port] = append(hostCfg.PortBindings[port], binding)
	}

	res, err := c.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config:     cfg,
		HostConfig: hostCfg,
		Name:       strings.TrimSpace(spec.Name),
	})
	if err != nil {
		return ContainerCreateResult{}, c.wrap("ContainerCreate", err)
	}
	if strings.TrimSpace(res.ID) == "" {
		return ContainerCreateResult{}, &Error{
			Op:      "ContainerCreate",
			Kind:    KindUnknown,
			Host:    c.host,
			Message: "The Docker daemon did not return a container ID.",
		}
	}
	if spec.AutoStart {
		if _, err := c.cli.ContainerStart(ctx, res.ID, client.ContainerStartOptions{}); err != nil {
			return ContainerCreateResult{ID: res.ID, StartErr: c.wrap("Start", err)}, nil
		}
	}
	return ContainerCreateResult{ID: res.ID}, nil
}
