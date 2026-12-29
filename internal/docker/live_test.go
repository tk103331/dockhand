package docker

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	mobyclient "github.com/moby/moby/client"
)

// TestLiveDaemon exercises the real local Docker daemon through ResolveHost.
// It is skipped unless DOCKHAND_LIVE=1 so CI and machines without Docker stay
// green: DOCKHAND_LIVE=1 go test -count=1 -v -run TestLiveDaemon ./internal/docker
func TestLiveDaemon(t *testing.T) {
	if os.Getenv("DOCKHAND_LIVE") != "1" {
		t.Skip("set DOCKHAND_LIVE=1 to test against the local Docker daemon")
	}
	host := ResolveHost()
	c := New(Options{Host: host})
	defer func() { _ = c.Close() }()
	ctx := context.Background()

	ping, err := c.Ping(ctx)
	if err != nil {
		t.Fatalf("Ping %s: %v", host, err)
	}
	t.Logf("host=%s daemon-api=%s ostype=%s experimental=%v", host, ping.APIVersion, ping.OSType, ping.Experimental)
	t.Logf("negotiated client-api=%s (client max=%s)", c.cli.ClientVersion(), mobyclient.MaxAPIVersion)

	info, err := c.Info(ctx)
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	t.Logf("server=%s os=%s containers=%d running=%d", info.ServerVersion, info.OperatingSystem, info.Containers, info.ContainersRunning)

	cs, err := c.ListContainers(ctx, true)
	if err != nil {
		t.Fatalf("ListContainers: %v", err)
	}
	if len(cs) == 0 {
		t.Fatal("ListContainers returned no containers")
	}
	for i, ct := range cs {
		name := ""
		if len(ct.Names) > 0 {
			name = strings.TrimPrefix(ct.Names[0], "/")
		}
		id := ct.ID
		if len(id) > 12 {
			id = id[:12]
		}
		t.Logf("container[%d] id=%s name=%s image=%s state=%s status=%q", i, id, name, ct.Image, ct.State, ct.Status)
	}

	// Read-only checks against one of the running mydb-local-* containers:
	// one stats sample and an `echo hi` exec. Nothing is created or removed.
	target := ""
	for _, ct := range cs {
		if ct.State != "running" || len(ct.Names) == 0 {
			continue
		}
		name := strings.TrimPrefix(ct.Names[0], "/")
		if !strings.HasPrefix(name, "mydb-local-") {
			continue
		}
		if target == "" || name == "mydb-local-redis" {
			target = name
		}
		if name == "mydb-local-redis" {
			break
		}
	}
	if target == "" {
		t.Log("no running mydb-local-* container; skipping read-only Stats/Exec live checks")
	} else {
		sample, err := c.Stats(ctx, target)
		if err != nil {
			t.Fatalf("Stats(%s): %v", target, err)
		}
		t.Logf("stats %s cpu=%.2f%% mem=%d/%d rx=%d tx=%d pids=%d blkio=%d/%d",
			target, sample.CPUPercent, sample.MemoryUsage, sample.MemoryLimit,
			sample.NetworkRx, sample.NetworkTx, sample.PIDs, sample.BlockRead, sample.BlockWrite)

		execRes, err := c.Exec(ctx, target, []string{"sh", "-c", "echo hi"}, false)
		if err != nil {
			t.Fatalf("Exec(%s): %v", target, err)
		}
		if execRes.ExitCode != 0 || strings.TrimSpace(execRes.Output) != "hi" {
			t.Fatalf("Exec(%s) = %+v, want exit 0 and output %q", target, execRes, "hi")
		}
		t.Logf("exec %s sh -c 'echo hi' -> exit=%d output=%q", target, execRes.ExitCode, execRes.Output)
	}

	evCtx, evCancel := context.WithCancel(ctx)
	stream, err := c.Events(evCtx, "")
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	// Establish the subscription before canceling: an immediate connection or
	// query failure is delivered asynchronously on Err, so canceling right away
	// would mask it and log a false "subscription ok".
	select {
	case err := <-stream.Err:
		t.Fatalf("Events subscription failed: %v", err)
	case <-time.After(2 * time.Second):
	}
	evCancel()

	// Drain the (now canceled) stream with a bound, then observe the terminal
	// error channel rather than assuming the cancel was clean.
	drainDeadline := time.After(5 * time.Second)
drain:
	for {
		select {
		case _, ok := <-stream.Events:
			if !ok {
				break drain
			}
		case <-drainDeadline:
			t.Fatal("Events channel did not close after cancel")
		}
	}
	select {
	case err := <-stream.Err:
		if err != nil {
			t.Logf("events stream reported %v after cancel", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Events error channel did not close after cancel")
	}
	t.Log("events stream opened and canceled cleanly")

	imgs, err := c.ListImages(ctx, false)
	if err != nil {
		t.Fatalf("ListImages: %v", err)
	}
	vols, err := c.ListVolumes(ctx)
	if err != nil {
		t.Fatalf("ListVolumes: %v", err)
	}
	nets, err := c.ListNetworks(ctx)
	if err != nil {
		t.Fatalf("ListNetworks: %v", err)
	}
	t.Logf("images=%d volumes=%d networks=%d", len(imgs), len(vols), len(nets))
}

// TestLiveContainerCreateAndRemove creates a throwaway container from an
// image already present on the local daemon, verifies it by Inspect, and
// removes it again. It is skipped unless DOCKHAND_LIVE=1.
func TestLiveContainerCreateAndRemove(t *testing.T) {
	if os.Getenv("DOCKHAND_LIVE") != "1" {
		t.Skip("set DOCKHAND_LIVE=1 to test against the local Docker daemon")
	}
	host := ResolveHost()
	c := New(Options{Host: host})
	defer func() { _ = c.Close() }()
	ctx := context.Background()

	imgs, err := c.ListImages(ctx, false)
	if err != nil {
		t.Fatalf("ListImages: %v", err)
	}
	image := ""
	for _, im := range imgs {
		for _, tag := range im.RepoTags {
			if tag == "redis:7.4-alpine" {
				image = tag
				break
			}
			if image == "" && tag != "" && !strings.Contains(tag, "<none>") {
				image = tag
			}
		}
		if image == "redis:7.4-alpine" {
			break
		}
	}
	if image == "" {
		t.Skip("no local image available for the create round trip")
	}

	name := fmt.Sprintf("dockhand-live-test-%d", os.Getpid())
	res, err := c.ContainerCreate(ctx, ContainerSpec{
		Image:     image,
		Name:      name,
		Command:   []string{"true"},
		Env:       []string{"DOCKHAND_LIVE=1"},
		AutoStart: false,
	})
	if err != nil {
		t.Fatalf("ContainerCreate(%s): %v", image, err)
	}
	id := res.ID
	defer func() {
		if err := c.Remove(context.Background(), id, RemoveOptions{Force: true, RemoveVolumes: true}); err != nil {
			t.Errorf("cleanup Remove(%s): %v", id, err)
		}
	}()
	ins, err := c.Inspect(ctx, id)
	if err != nil {
		t.Fatalf("Inspect(%s): %v", id, err)
	}
	if strings.TrimPrefix(ins.Name, "/") != name {
		t.Fatalf("created container name = %q, want %q", ins.Name, name)
	}
	if ins.Config == nil || ins.Config.Image != image {
		t.Fatalf("created container image = %+v, want %q", ins.Config, image)
	}
	if len(ins.Config.Env) == 0 || !strings.Contains(strings.Join(ins.Config.Env, "\n"), "DOCKHAND_LIVE=1") {
		t.Fatalf("created container env = %v", ins.Config.Env)
	}
	t.Logf("created %s image=%s id=%s, removing", name, image, id[:12])
}
