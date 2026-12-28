package docker

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	// SystemSocket is the default Docker daemon socket on Linux and macOS.
	SystemSocket = "/var/run/docker.sock"
	// orbstackSocket is OrbStack's daemon socket relative to the home directory.
	orbstackSocket = ".orbstack/run/docker.sock"
)

// ResolveHost returns the Docker daemon endpoint Dockhand talks to:
//
//  1. DOCKER_HOST when set (a bare socket path is taken as unix://).
//  2. ~/.orbstack/run/docker.sock when that socket exists.
//  3. /var/run/docker.sock.
func ResolveHost() string {
	return resolveHost(os.Getenv, os.UserHomeDir, os.Stat)
}

// resolveHost is ResolveHost with its environment injected for tests.
func resolveHost(getenv func(string) string, homeDir func() (string, error), stat func(string) (os.FileInfo, error)) string {
	if h := strings.TrimSpace(getenv("DOCKER_HOST")); h != "" {
		return normalizeHost(h)
	}
	if home, err := homeDir(); err == nil && home != "" {
		p := filepath.Join(home, orbstackSocket)
		if fi, err := stat(p); err == nil && !fi.IsDir() {
			return unixHost(p)
		}
	}
	return unixHost(SystemSocket)
}

// normalizeHost accepts either a full endpoint ("unix:///path", "tcp://host:2375")
// or a bare socket path ("/path/to/docker.sock").
func normalizeHost(h string) string {
	if strings.Contains(h, "://") {
		return h
	}
	return unixHost(h)
}

// unixHost encodes a socket path as a unix:// endpoint.
func unixHost(path string) string {
	return (&url.URL{Scheme: "unix", Path: filepath.ToSlash(path)}).String()
}
