package docker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// EndpointOption describes a discovered Docker daemon endpoint or CLI context.
type EndpointOption struct {
	Name   string
	Host   string
	Source string // e.g. "env", "context", "socket"
}

type dockerContextMeta struct {
	Name      string `json:"Name"`
	Endpoints map[string]struct {
		Host string `json:"Host"`
	} `json:"Endpoints"`
}

// DiscoverEndpoints returns available Docker daemon endpoints from DOCKER_HOST,
// Docker CLI contexts (~/.docker/contexts/meta), and well-known local sockets.
func DiscoverEndpoints() []EndpointOption {
	return discoverEndpoints(runtime.GOOS, os.Getenv, os.UserHomeDir, os.Stat, os.ReadDir, os.ReadFile)
}

func discoverEndpoints(
	goos string,
	getenv func(string) string,
	homeDir func() (string, error),
	stat func(string) (os.FileInfo, error),
	readDir func(string) ([]os.DirEntry, error),
	readFile func(string) ([]byte, error),
) []EndpointOption {
	var out []EndpointOption
	seen := make(map[string]bool)
	add := func(name, host, source string) {
		host = strings.TrimSpace(host)
		if host == "" {
			return
		}
		host = normalizeHost(host)
		if seen[host] {
			return
		}
		seen[host] = true
		out = append(out, EndpointOption{Name: name, Host: host, Source: source})
	}

	if h := strings.TrimSpace(getenv("DOCKER_HOST")); h != "" {
		add("DOCKER_HOST", h, "env")
	}

	home, _ := homeDir()
	if home != "" {
		// Read Docker CLI contexts (~/.docker/contexts/meta/<hash>/meta.json).
		metaRoot := filepath.Join(home, ".docker", "contexts", "meta")
		if entries, err := readDir(metaRoot); err == nil {
			var ctxs []EndpointOption
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				b, err := readFile(filepath.Join(metaRoot, e.Name(), "meta.json"))
				if err != nil {
					continue
				}
				var m dockerContextMeta
				if err := json.Unmarshal(b, &m); err != nil {
					continue
				}
				if ep, ok := m.Endpoints["docker"]; ok && strings.TrimSpace(ep.Host) != "" {
					name := strings.TrimSpace(m.Name)
					if name == "" {
						name = e.Name()
					}
					ctxs = append(ctxs, EndpointOption{Name: "Context: " + name, Host: ep.Host, Source: "context"})
				}
			}
			sort.Slice(ctxs, func(i, j int) bool { return ctxs[i].Name < ctxs[j].Name })
			for _, c := range ctxs {
				add(c.Name, c.Host, c.Source)
			}
		}
	}

	if goos == "windows" {
		add("Docker Engine (Windows)", windowsPipe, "socket")
		add("Kiri (Windows)", "npipe:////./pipe/kiri", "socket")
		return out
	}

	checkSocket := func(name, path string) {
		if fi, err := stat(path); err == nil && !fi.IsDir() {
			add(name, unixHost(path), "socket")
		}
	}

	if home != "" {
		checkSocket("OrbStack", filepath.Join(home, orbstackSocket))
		checkSocket("Kiri", filepath.Join(home, kiriUserSocket))
		checkSocket("Docker Desktop", filepath.Join(home, ".docker", "run", "docker.sock"))
		checkSocket("Colima", filepath.Join(home, ".colima", "default", "docker.sock"))
		checkSocket("Rancher Desktop", filepath.Join(home, ".rd", "docker.sock"))
	}
	if goos == "linux" {
		checkSocket("Kiri (system)", kiriSystemSocket)
	}
	checkSocket("System Docker", SystemSocket)

	// Always offer the platform default even if the socket does not exist yet.
	add("System Docker", unixHost(SystemSocket), "socket")
	return out
}
