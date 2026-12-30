package docker

import (
	"errors"
	"os"
	"testing"
)

// fakeFileInfo satisfies os.FileInfo with only IsDir meaningful.
type fakeFileInfo struct {
	os.FileInfo
	dir bool
}

func (f fakeFileInfo) IsDir() bool { return f.dir }

func TestResolveHost(t *testing.T) {
	const home = "/Users/ada"
	const orbPath = home + "/.orbstack/run/docker.sock"
	const kiriPath = home + "/.kiri/run/docker.sock"
	cases := []struct {
		name       string
		goos       string
		dockerHost string
		files      map[string]os.FileInfo
		want       string
	}{
		{"DOCKER_HOST tcp wins", "darwin", "tcp://10.0.0.5:2375", map[string]os.FileInfo{orbPath: fakeFileInfo{}}, "tcp://10.0.0.5:2375"},
		{"DOCKER_HOST unix wins", "darwin", "unix:///tmp/custom.sock", nil, "unix:///tmp/custom.sock"},
		{"DOCKER_HOST bare path", "darwin", "/tmp/custom.sock", nil, "unix:///tmp/custom.sock"},
		{"DOCKER_HOST trims spaces", "darwin", "  unix:///tmp/x.sock  ", nil, "unix:///tmp/x.sock"},
		{"orbstack socket when present", "darwin", "", map[string]os.FileInfo{orbPath: fakeFileInfo{}}, "unix://" + orbPath},
		{"kiri user socket when present", "darwin", "", map[string]os.FileInfo{kiriPath: fakeFileInfo{}}, "unix://" + kiriPath},
		{"orbstack wins over kiri", "darwin", "", map[string]os.FileInfo{orbPath: fakeFileInfo{}, kiriPath: fakeFileInfo{}}, "unix://" + orbPath},
		{"kiri system socket on linux", "linux", "", map[string]os.FileInfo{kiriSystemSocket: fakeFileInfo{}}, "unix://" + kiriSystemSocket},
		{"kiri user socket wins over system on linux", "linux", "", map[string]os.FileInfo{kiriPath: fakeFileInfo{}, kiriSystemSocket: fakeFileInfo{}}, "unix://" + kiriPath},
		{"sockets missing fall back", "darwin", "", nil, "unix:///var/run/docker.sock"},
		{"socket directory ignored", "darwin", "", map[string]os.FileInfo{orbPath: fakeFileInfo{dir: true}, kiriPath: fakeFileInfo{dir: true}}, "unix:///var/run/docker.sock"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveHost(
				tc.goos,
				func(string) string { return tc.dockerHost },
				func() (string, error) { return home, nil },
				func(p string) (os.FileInfo, error) {
					if fi, ok := tc.files[p]; ok {
						return fi, nil
					}
					return nil, os.ErrNotExist
				},
			)
			if got != tc.want {
				t.Fatalf("resolveHost = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveHostWithoutHome(t *testing.T) {
	got := resolveHost(
		"darwin",
		func(string) string { return "" },
		func() (string, error) { return "", errors.New("no home") },
		func(string) (os.FileInfo, error) { t.Fatal("stat must not run without a home"); return nil, nil },
	)
	if got != "unix:///var/run/docker.sock" {
		t.Fatalf("resolveHost = %q", got)
	}
}

func TestResolveHostWindowsFallback(t *testing.T) {
	got := resolveHost(
		"windows",
		func(string) string { return "" },
		func() (string, error) { t.Fatal("homeDir must not run on windows"); return "", nil },
		func(string) (os.FileInfo, error) { t.Fatal("stat must not run on windows"); return nil, nil },
	)
	if got != windowsPipe {
		t.Fatalf("windows fallback = %q, want %q", got, windowsPipe)
	}
}

func TestResolveHostWindowsKeepsDockerHost(t *testing.T) {
	const custom = "npipe:////./pipe/custom_engine"
	got := resolveHost(
		"windows",
		func(string) string { return custom },
		func() (string, error) { t.Fatal("homeDir must not run"); return "", nil },
		func(string) (os.FileInfo, error) { t.Fatal("stat must not run"); return nil, nil },
	)
	if got != custom {
		t.Fatalf("windows DOCKER_HOST = %q, want %q", got, custom)
	}
}
