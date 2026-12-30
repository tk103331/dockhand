package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtraEngineMethods(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		w.Header().Set("Api-Version", "1.48")
		switch {
		case r.URL.Path == "/_ping":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
		case strings.HasSuffix(r.URL.Path, "/containers/c1/pause"):
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/containers/c1/unpause"):
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/containers/c1/rename"):
			if r.URL.Query().Get("name") != "renamed" {
				writeErr(w, http.StatusBadRequest, "bad name")
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/containers/prune"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ContainersDeleted":["c1","c2"],"SpaceReclaimed":4096}`))
		case strings.HasSuffix(r.URL.Path, "/containers/c1/archive"):
			var buf bytes.Buffer
			tw := tar.NewWriter(&buf)
			data := []byte("hello container")
			_ = tw.WriteHeader(&tar.Header{Name: "hello.txt", Mode: 0644, Size: int64(len(data))})
			_, _ = tw.Write(data)
			_ = tw.Close()
			stat := base64.StdEncoding.EncodeToString([]byte(`{"name":"hello.txt","size":15,"mode":420}`))
			w.Header().Set("X-Docker-Container-Path-Stat", stat)
			w.Header().Set("Content-Type", "application/x-tar")
			_, _ = w.Write(buf.Bytes())
		case strings.HasSuffix(r.URL.Path, "/images/img1/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"sha256:1111","RepoTags":["nginx:latest"],"Os":"linux","Architecture":"arm64","Size":1024}`))
		case strings.HasSuffix(r.URL.Path, "/images/img1/history"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"Id":"sha256:1111","Created":1700000000,"CreatedBy":"CMD [\"nginx\"]","Size":512}]`))
		case strings.HasSuffix(r.URL.Path, "/volumes/create"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Name":"mydata","Driver":"local"}`))
		case strings.HasSuffix(r.URL.Path, "/volumes/prune"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"VolumesDeleted":["old"],"SpaceReclaimed":2048}`))
		case strings.HasSuffix(r.URL.Path, "/networks/net1") && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Name":"appnet","Id":"net1","Driver":"bridge","Scope":"local"}`))
		case strings.HasSuffix(r.URL.Path, "/networks/create"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"net2"}`))
		case strings.HasSuffix(r.URL.Path, "/networks/net1") && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/networks/prune"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"NetworksDeleted":["unused"]}`))
		case strings.HasSuffix(r.URL.Path, "/system/df"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Images":[{"Id":"i1","Size":1000,"Containers":1}],"Containers":[{"Id":"c1","SizeRw":200,"State":"running"}],"Volumes":[{"Name":"v1","UsageData":{"Size":500,"RefCount":0}}],"BuildCache":[{"ID":"b1","Size":300,"InUse":false}]}`))
		case strings.HasSuffix(r.URL.Path, "/build/prune"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"CachesDeleted":["b1"],"SpaceReclaimed":300}`))
		default:
			writeErr(w, http.StatusNotFound, "unexpected path "+r.URL.Path)
		}
	}))
	defer srv.Close()

	cli := New(Options{Host: srv.URL})
	defer func() { _ = cli.Close() }()
	ctx := context.Background()

	if err := cli.Pause(ctx, "c1"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if err := cli.Unpause(ctx, "c1"); err != nil {
		t.Fatalf("Unpause: %v", err)
	}
	if err := cli.Rename(ctx, "c1", "renamed"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if err := cli.Rename(ctx, "c1", "  "); KindOf(err) != KindInvalid {
		t.Fatalf("Rename empty = %v, want KindInvalid", err)
	}
	if res, err := cli.PruneContainers(ctx); err != nil || res.Deleted != 2 || res.Reclaimed != 4096 {
		t.Fatalf("PruneContainers = %+v, %v", res, err)
	}
	rc, err := cli.CopyFromContainer(ctx, "c1", "/hello.txt")
	if err != nil {
		t.Fatalf("CopyFromContainer: %v", err)
	}
	tr := tar.NewReader(rc)
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "hello.txt" {
		t.Fatalf("tar header = %+v, %v", hdr, err)
	}
	body, _ := io.ReadAll(tr)
	_ = rc.Close()
	if string(body) != "hello container" {
		t.Fatalf("tar body = %q", string(body))
	}
	if ins, err := cli.ImageInspect(ctx, "img1"); err != nil || ins.Architecture != "arm64" {
		t.Fatalf("ImageInspect = %+v, %v", ins, err)
	}
	if hist, err := cli.ImageHistory(ctx, "img1"); err != nil || len(hist) != 1 || hist[0].Size != 512 {
		t.Fatalf("ImageHistory = %+v, %v", hist, err)
	}
	if vol, err := cli.CreateVolume(ctx, "mydata", "local"); err != nil || vol.Name != "mydata" {
		t.Fatalf("CreateVolume = %+v, %v", vol, err)
	}
	if res, err := cli.PruneVolumes(ctx); err != nil || res.Deleted != 1 || res.Reclaimed != 2048 {
		t.Fatalf("PruneVolumes = %+v, %v", res, err)
	}
	if netIns, err := cli.InspectNetwork(ctx, "net1"); err != nil || netIns.Name != "appnet" {
		t.Fatalf("InspectNetwork = %+v, %v", netIns, err)
	}
	if id, err := cli.CreateNetwork(ctx, NetworkCreateSpec{Name: "appnet", Driver: "bridge"}); err != nil || id != "net2" {
		t.Fatalf("CreateNetwork = %q, %v", id, err)
	}
	if _, err := cli.CreateNetwork(ctx, NetworkCreateSpec{}); KindOf(err) != KindInvalid {
		t.Fatalf("CreateNetwork empty = %v", err)
	}
	if err := cli.RemoveNetwork(ctx, "net1"); err != nil {
		t.Fatalf("RemoveNetwork: %v", err)
	}
	if res, err := cli.PruneNetworks(ctx); err != nil || res.Deleted != 1 {
		t.Fatalf("PruneNetworks = %+v, %v", res, err)
	}
	if du, err := cli.DiskUsage(ctx); err != nil || du.Images.TotalCount != 1 || du.BuildCache.Reclaimable != 300 {
		t.Fatalf("DiskUsage = %+v, %v", du, err)
	}
	if res, err := cli.PruneBuildCache(ctx); err != nil || res.Deleted != 1 || res.Reclaimed != 300 {
		t.Fatalf("PruneBuildCache = %+v, %v", res, err)
	}
}
