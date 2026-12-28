# Dockhand

A Docker desktop client built with [MyGo](https://github.com/egoist/mygo)'s
native UI — inspired by Docker Desktop and OrbStack. It is a single pure-Go
binary with no cgo and no WebView: the interface is drawn by MyGo directly on
the GPU.

> **Status: 0.1.0 foundation.** The window is a placeholder that lists the
> containers of the local Docker daemon. The full interface lands in the next
> round.

## Requirements

- Go 1.27.3 or newer
- A Docker Engine API daemon: [OrbStack](https://orbstack.dev), Docker
  Desktop, or Docker Engine on Linux

Dockhand picks the daemon endpoint in this order:

1. `DOCKER_HOST` when set (`unix:///path/to/docker.sock`, `tcp://host:2375`,
   or a bare socket path)
2. `~/.orbstack/run/docker.sock` when that socket exists
3. `/var/run/docker.sock`

If the daemon is not running, the window opens anyway and shows a retryable
message instead of failing.

## Development

```sh
go tool mygo dev                 # run the app with live reload
go tool mygo build               # package the app into build/
go test ./...                    # unit tests; no Docker daemon needed
CGO_ENABLED=0 go test -count=1 ./...
go tool mygo vet .               # go vet + native UI lifetime checks
./scripts/check-version.sh       # version consistency across mygo.json, main.go, CHANGELOG.md
```

## Layout

- `main.go` — entry point: embeds the icon, resolves the daemon endpoint,
  wires `internal/app` into `mygo.App`
- `internal/docker` — `Engine` interface and the moby/moby client wrapper:
  socket resolution, API version negotiation, typed user-presentable errors
  (`*docker.Error` with a `Kind`), and the operations the UI needs (ping,
  containers, logs, images, volumes, networks, system info)
- `internal/app` — native UI state: the injected engine, container
  loading / loaded / error state, asynchronous fetches published to the UI
  thread via `Window.Update`, and the placeholder window
- `scripts/check-version.sh`, `.github/workflows/ci.yml` — version check and CI

## License

[MIT](LICENSE)
