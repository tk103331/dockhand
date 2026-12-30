package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"io"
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

// TestLiveV020Features exercises the v0.2.0 Engine additions end-to-end against
// the local Docker daemon (endpoint discovery, DiskUsage, ImageInspect/History,
// Volume/Network create+connect+disconnect, Container Top/Diff/Upload/Download,
// Pause/Unpause/Rename/Update, Commit/Tag/Save). Skipped unless DOCKHAND_LIVE=1.
func TestLiveV020Features(t *testing.T) {
	if os.Getenv("DOCKHAND_LIVE") != "1" {
		t.Skip("set DOCKHAND_LIVE=1 to test against the local Docker daemon")
	}
	eps := DiscoverEndpoints()
	if len(eps) == 0 {
		t.Fatal("DiscoverEndpoints returned no endpoints")
	}
	for _, ep := range eps {
		t.Logf("endpoint: %s (%s) -> %s", ep.Name, ep.Source, ep.Host)
	}

	c := New(Options{})
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	du, err := c.DiskUsage(ctx)
	if err != nil {
		t.Fatalf("DiskUsage: %v", err)
	}
	t.Logf("disk usage: images=%d(%dB) containers=%d(%dB) volumes=%d(%dB) buildCache=%d(%dB)",
		du.Images.TotalCount, du.Images.TotalSize,
		du.Containers.TotalCount, du.Containers.TotalSize,
		du.Volumes.TotalCount, du.Volumes.TotalSize,
		du.BuildCache.TotalCount, du.BuildCache.TotalSize)

	imgs, err := c.ListImages(ctx, false)
	if err != nil {
		t.Fatalf("ListImages: %v", err)
	}
	testImg := ""
	for _, im := range imgs {
		for _, rt := range im.RepoTags {
			if strings.Contains(rt, "alpine") || strings.Contains(rt, "redis") {
				testImg = rt
				break
			}
		}
		if testImg != "" {
			break
		}
	}
	if testImg == "" {
		t.Skip("no local alpine/redis image available")
	}

	insImg, err := c.ImageInspect(ctx, testImg)
	if err != nil {
		t.Fatalf("ImageInspect(%s): %v", testImg, err)
	}
	hist, err := c.ImageHistory(ctx, testImg)
	if err != nil {
		t.Fatalf("ImageHistory(%s): %v", testImg, err)
	}
	t.Logf("image %s: %s/%s layers=%d", testImg, insImg.Os, insImg.Architecture, len(hist))

	suffix := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	vol, err := c.CreateVolume(ctx, "dockhand-live-vol-"+suffix, "local")
	if err != nil {
		t.Fatalf("CreateVolume: %v", err)
	}
	defer func() { _ = c.RemoveVolume(context.Background(), vol.Name, true) }()

	netID, err := c.CreateNetwork(ctx, NetworkCreateSpec{Name: "dockhand-live-net-" + suffix, Driver: "bridge"})
	if err != nil {
		t.Fatalf("CreateNetwork: %v", err)
	}
	defer func() { _ = c.RemoveNetwork(context.Background(), netID) }()

	res, err := c.ContainerCreate(ctx, ContainerSpec{
		Image:         testImg,
		Name:          "dockhand-live-v020-" + suffix,
		Command:       []string{"sh", "-c", "sleep 60"},
		WorkingDir:    "/tmp",
		Volumes:       []string{vol.Name + ":/mnt/test"},
		RestartPolicy: "no",
		AutoStart:     true,
	})
	if err != nil {
		t.Fatalf("ContainerCreate: %v", err)
	}
	if res.StartErr != nil {
		t.Fatalf("ContainerStart: %v", res.StartErr)
	}
	defer func() { _ = c.Remove(context.Background(), res.ID, RemoveOptions{Force: true}) }()

	if err := c.NetworkConnect(ctx, netID, res.ID); err != nil {
		t.Fatalf("NetworkConnect: %v", err)
	}
	netIns, err := c.InspectNetwork(ctx, netID)
	if err != nil {
		t.Fatalf("InspectNetwork: %v", err)
	}
	if _, ok := netIns.Containers[res.ID]; !ok {
		t.Fatalf("container %s missing from network %s", res.ID, netID)
	}
	if err := c.NetworkDisconnect(ctx, netID, res.ID, false); err != nil {
		t.Fatalf("NetworkDisconnect: %v", err)
	}

	top, err := c.ContainerTop(ctx, res.ID)
	if err != nil || len(top.Processes) == 0 {
		t.Fatalf("ContainerTop: %+v, %v", top, err)
	}
	t.Logf("ContainerTop: titles=%v procs=%d", top.Titles, len(top.Processes))

	// Upload a file via CopyToContainer and read it back via CopyFromContainer.
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	payload := []byte("dockhand v0.2.0 live test\n")
	if err := tw.WriteHeader(&tar.Header{Name: "verify.txt", Mode: 0o644, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write(payload)
	_ = tw.Close()
	if err := c.CopyToContainer(ctx, res.ID, "/tmp", &tarBuf); err != nil {
		t.Fatalf("CopyToContainer: %v", err)
	}
	rc, err := c.CopyFromContainer(ctx, res.ID, "/tmp/verify.txt")
	if err != nil {
		t.Fatalf("CopyFromContainer: %v", err)
	}
	tr := tar.NewReader(rc)
	if _, err := tr.Next(); err != nil {
		_ = rc.Close()
		t.Fatalf("tar.Next: %v", err)
	}
	got, err := io.ReadAll(tr)
	_ = rc.Close()
	if err != nil || string(got) != string(payload) {
		t.Fatalf("file roundtrip = %q, err=%v", string(got), err)
	}

	diff, err := c.ContainerDiff(ctx, res.ID)
	if err != nil {
		t.Fatalf("ContainerDiff: %v", err)
	}
	t.Logf("ContainerDiff: %d changes", len(diff))

	if err := c.Pause(ctx, res.ID); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if err := c.Unpause(ctx, res.ID); err != nil {
		t.Fatalf("Unpause: %v", err)
	}
	renamed := "dockhand-live-renamed-" + suffix
	if err := c.Rename(ctx, res.ID, renamed); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if err := c.ContainerUpdate(ctx, res.ID, ContainerUpdateSpec{
		MemoryBytes:   128 * 1024 * 1024,
		RestartPolicy: "unless-stopped",
	}); err != nil {
		t.Fatalf("ContainerUpdate: %v", err)
	}
	insCtr, err := c.Inspect(ctx, res.ID)
	if err != nil {
		t.Fatalf("Inspect after update: %v", err)
	}
	if strings.TrimPrefix(insCtr.Name, "/") != renamed || insCtr.HostConfig.Memory != 128*1024*1024 || string(insCtr.HostConfig.RestartPolicy.Name) != "unless-stopped" {
		t.Fatalf("unexpected container after rename/update: name=%q mem=%d rp=%v", insCtr.Name, insCtr.HostConfig.Memory, insCtr.HostConfig.RestartPolicy)
	}

	snapRef := "dockhand-live-snap:" + suffix
	tagRef := snapRef + "-tag"
	snapID, err := c.ContainerCommit(ctx, res.ID, snapRef, "v0.2.0 live verify")
	if err != nil {
		t.Fatalf("ContainerCommit: %v", err)
	}
	defer func() {
		_ = c.RemoveImage(context.Background(), tagRef, ImageRemoveOptions{Force: true})
		_ = c.RemoveImage(context.Background(), snapRef, ImageRemoveOptions{Force: true})
	}()
	if err := c.ImageTag(ctx, snapRef, tagRef); err != nil {
		t.Fatalf("ImageTag: %v", err)
	}
	saveRC, err := c.ImageSave(ctx, []string{tagRef})
	if err != nil {
		t.Fatalf("ImageSave: %v", err)
	}
	savedBytes, err := io.Copy(io.Discard, saveRC)
	_ = saveRC.Close()
	if err != nil || savedBytes == 0 {
		t.Fatalf("ImageSave stream: bytes=%d err=%v", savedBytes, err)
	}
	t.Logf("commit=%s tagged=%s saved=%dB", snapID[:19], tagRef, savedBytes)
}
