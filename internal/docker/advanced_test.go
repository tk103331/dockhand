package docker

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeDirEntry struct {
	name string
	dir  bool
}

func (f fakeDirEntry) Name() string               { return f.name }
func (f fakeDirEntry) IsDir() bool                { return f.dir }
func (f fakeDirEntry) Type() os.FileMode          { return 0 }
func (f fakeDirEntry) Info() (os.FileInfo, error) { return fakeFileInfo{dir: f.dir}, nil }

func TestDiscoverEndpoints(t *testing.T) {
	const home = "/Users/ada"
	metaRoot := filepath.Join(home, ".docker", "contexts", "meta")
	kiriSock := filepath.Join(home, ".kiri", "run", "docker.sock")
	orbSock := filepath.Join(home, ".orbstack", "run", "docker.sock")

	eps := discoverEndpoints(
		"darwin",
		func(k string) string {
			if k == "DOCKER_HOST" {
				return "tcp://10.0.0.9:2375"
			}
			return ""
		},
		func() (string, error) { return home, nil },
		func(p string) (os.FileInfo, error) {
			if p == kiriSock || p == orbSock {
				return fakeFileInfo{}, nil
			}
			return nil, os.ErrNotExist
		},
		func(dir string) ([]os.DirEntry, error) {
			if dir != metaRoot {
				return nil, os.ErrNotExist
			}
			return []os.DirEntry{fakeDirEntry{name: "abc", dir: true}}, nil
		},
		func(p string) ([]byte, error) {
			if p == filepath.Join(metaRoot, "abc", "meta.json") {
				return []byte(`{"Name":"kiri-ctx","Endpoints":{"docker":{"Host":"unix:///Users/ada/.kiri/run/docker.sock"}}}`), nil
			}
			return nil, os.ErrNotExist
		},
	)

	var hosts []string
	for _, ep := range eps {
		hosts = append(hosts, ep.Host)
	}
	wantHosts := []string{
		"tcp://10.0.0.9:2375",
		"unix://" + kiriSock,
		"unix://" + orbSock,
		"unix:///var/run/docker.sock",
	}
	if strings.Join(hosts, ",") != strings.Join(wantHosts, ",") {
		t.Fatalf("discovered hosts = %v, want %v (eps=%+v)", hosts, wantHosts, eps)
	}
}

func TestAdvancedEngineMethods(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.48")
		switch {
		case r.URL.Path == "/_ping":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
		case strings.HasSuffix(r.URL.Path, "/containers/c1/top"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Titles":["PID","CMD"],"Processes":[["1","nginx"]]}`))
		case strings.HasSuffix(r.URL.Path, "/containers/c1/changes"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"Path":"/tmp/a","Kind":1},{"Path":"/etc/hosts","Kind":0}]`))
		case strings.HasSuffix(r.URL.Path, "/commit"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"sha256:committed1"}`))
		case strings.HasSuffix(r.URL.Path, "/containers/c1/update"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Warnings":[]}`))
		case strings.HasSuffix(r.URL.Path, "/containers/c1/archive") && r.Method == http.MethodPut:
			w.WriteHeader(http.StatusOK)
		case strings.HasSuffix(r.URL.Path, "/networks/net1/connect"):
			w.WriteHeader(http.StatusOK)
		case strings.HasSuffix(r.URL.Path, "/networks/net1/disconnect"):
			w.WriteHeader(http.StatusOK)
		case strings.HasSuffix(r.URL.Path, "/images/search"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"name":"nginx","star_count":20000,"is_official":true,"description":"Official build of Nginx."}]`))
		case strings.HasSuffix(r.URL.Path, "/images/nginx:latest/tag"):
			w.WriteHeader(http.StatusCreated)
		case strings.HasSuffix(r.URL.Path, "/images/get"):
			w.Header().Set("Content-Type", "application/x-tar")
			_, _ = w.Write([]byte("tarbytes"))
		case strings.HasSuffix(r.URL.Path, "/images/load"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{\"stream\":\"Loaded image: alpine:latest\\n\"}\n"))
		default:
			writeErr(w, http.StatusNotFound, "unexpected "+r.Method+" "+r.URL.Path)
		}
	}))
	defer srv.Close()

	cli := New(Options{Host: srv.URL})
	defer func() { _ = cli.Close() }()
	ctx := context.Background()

	if top, err := cli.ContainerTop(ctx, "c1"); err != nil || len(top.Processes) != 1 || top.Processes[0][1] != "nginx" {
		t.Fatalf("ContainerTop = %+v, %v", top, err)
	}
	if diff, err := cli.ContainerDiff(ctx, "c1"); err != nil || len(diff) != 2 || diff[0].Path != "/tmp/a" {
		t.Fatalf("ContainerDiff = %+v, %v", diff, err)
	}
	if id, err := cli.ContainerCommit(ctx, "c1", "myimg:v1", "snap"); err != nil || id != "sha256:committed1" {
		t.Fatalf("ContainerCommit = %q, %v", id, err)
	}
	if err := cli.ContainerUpdate(ctx, "c1", ContainerUpdateSpec{MemoryBytes: 512 * 1024 * 1024, NanoCPUs: 1_500_000_000, RestartPolicy: "unless-stopped"}); err != nil {
		t.Fatalf("ContainerUpdate: %v", err)
	}
	if err := cli.ContainerUpdate(ctx, "c1", ContainerUpdateSpec{}); KindOf(err) != KindInvalid {
		t.Fatalf("ContainerUpdate empty = %v, want KindInvalid", err)
	}
	if err := cli.CopyToContainer(ctx, "c1", "/tmp", bytes.NewReader([]byte("tar"))); err != nil {
		t.Fatalf("CopyToContainer: %v", err)
	}
	if err := cli.NetworkConnect(ctx, "net1", "c1"); err != nil {
		t.Fatalf("NetworkConnect: %v", err)
	}
	if err := cli.NetworkDisconnect(ctx, "net1", "c1", false); err != nil {
		t.Fatalf("NetworkDisconnect: %v", err)
	}
	if results, err := cli.ImageSearch(ctx, "nginx", 10); err != nil || len(results) != 1 || !results[0].IsOfficial {
		t.Fatalf("ImageSearch = %+v, %v", results, err)
	}
	if err := cli.ImageTag(ctx, "nginx:latest", "myrepo/nginx:v1"); err != nil {
		t.Fatalf("ImageTag: %v", err)
	}
	rc, err := cli.ImageSave(ctx, []string{"nginx:latest"})
	if err != nil {
		t.Fatalf("ImageSave: %v", err)
	}
	saved, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(saved) != "tarbytes" {
		t.Fatalf("ImageSave body = %q", string(saved))
	}
	if msg, err := cli.ImageLoad(ctx, bytes.NewReader([]byte("tar"))); err != nil || !strings.Contains(msg, "Loaded image: alpine:latest") {
		t.Fatalf("ImageLoad = %q, %v", msg, err)
	}
}
