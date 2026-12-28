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
	cases := []struct {
		name       string
		dockerHost string
		orbstack   os.FileInfo
		statErr    error
		want       string
	}{
		{"DOCKER_HOST tcp wins", "tcp://10.0.0.5:2375", fakeFileInfo{}, nil, "tcp://10.0.0.5:2375"},
		{"DOCKER_HOST unix wins", "unix:///tmp/custom.sock", nil, os.ErrNotExist, "unix:///tmp/custom.sock"},
		{"DOCKER_HOST bare path", "/tmp/custom.sock", nil, os.ErrNotExist, "unix:///tmp/custom.sock"},
		{"DOCKER_HOST trims spaces", "  unix:///tmp/x.sock  ", nil, os.ErrNotExist, "unix:///tmp/x.sock"},
		{"orbstack socket when present", "", fakeFileInfo{}, nil, "unix://" + orbPath},
		{"orbstack missing falls back", "", nil, os.ErrNotExist, "unix:///var/run/docker.sock"},
		{"orbstack directory ignored", "", fakeFileInfo{dir: true}, nil, "unix:///var/run/docker.sock"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveHost(
				"darwin",
				func(string) string { return tc.dockerHost },
				func() (string, error) { return home, nil },
				func(p string) (os.FileInfo, error) {
					if p != orbPath {
						t.Fatalf("stat(%q), want %q", p, orbPath)
					}
					return tc.orbstack, tc.statErr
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
