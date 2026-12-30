package docker

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// SystemSocket is the default Docker daemon socket on Linux and macOS.
	SystemSocket = "/var/run/docker.sock"
	// orbstackSocket is OrbStack's daemon socket relative to the home directory.
	orbstackSocket = ".orbstack/run/docker.sock"
	// kiriUserSocket is Kiri's per-user daemon socket relative to the home directory.
	kiriUserSocket = ".kiri/run/docker.sock"
	// kiriSystemSocket is Kiri's packaged daemon socket on Linux.
	kiriSystemSocket = "/run/kiri/docker.sock"
	// windowsPipe is Docker's default named pipe endpoint on Windows.
	windowsPipe = "npipe:////./pipe/docker_engine"
)

// ResolveHost returns the Docker daemon endpoint Dockhand talks to:
//
//  1. DOCKER_HOST when set (a bare socket path is taken as unix://).
//  2. ~/.orbstack/run/docker.sock when that socket exists (not on Windows).
//  3. ~/.kiri/run/docker.sock (or /run/kiri/docker.sock on Linux) when present.
//  4. The platform default: /var/run/docker.sock, or the named pipe on
//     Windows.
func ResolveHost() string {
	return resolveHost(runtime.GOOS, os.Getenv, os.UserHomeDir, os.Stat)
}

// resolveHost is ResolveHost with its environment injected for tests.
func resolveHost(goos string, getenv func(string) string, homeDir func() (string, error), stat func(string) (os.FileInfo, error)) string {
	if h := strings.TrimSpace(getenv("DOCKER_HOST")); h != "" {
		return normalizeHost(h)
	}
	if goos == "windows" {
		return windowsPipe
	}
	if home, err := homeDir(); err == nil && home != "" {
		for _, rel := range []string{orbstackSocket, kiriUserSocket} {
			p := filepath.Join(home, rel)
			if fi, err := stat(p); err == nil && !fi.IsDir() {
				return unixHost(p)
			}
		}
	}
	if goos == "linux" {
		if fi, err := stat(kiriSystemSocket); err == nil && !fi.IsDir() {
			return unixHost(kiriSystemSocket)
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
