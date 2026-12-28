# Dockhand

A Docker desktop client built with [MyGo](https://github.com/egoist/mygo)'s
native UI — inspired by Docker Desktop and OrbStack. It is a single pure-Go
binary with no cgo and no WebView: the interface is drawn by MyGo directly on
the GPU.

> **Status: 0.1.0.** Native views for containers, images, volumes and
> networks, a container detail view with streamed logs and an inspect
> summary, and a status bar with the daemon connection state and Docker
> version.

## Features

- **Containers** — table with name, image, state, status and ports; filter
  box; Start / Stop / Restart / Remove (with confirmation); Refresh.
- **Container detail** — inspect summary (ID, image, created, state, ports,
  environment size, mounts) and a live log viewer: last N lines (100–2000),
  follow with Stop following / Follow, reload and retry, bounded at 5000
  lines in memory.
- **Images** — repository, tag, ID, size, created; filter box; Remove with
  confirmation; Prune dangling images.
- **Volumes** — name, driver, size when the daemon reports usage data,
  created; filter box; Remove with confirmation.
- **Networks** — name, driver, scope, ID, created.
- **Navigation** — sidebar between the four lists, Back from the detail view.
- **Status bar** — daemon connection state (Connected / Connecting… / Daemon
  unreachable), Docker server version and API version, daemon endpoint and
  app version.
- **Error handling** — an unreachable daemon shows the resolved socket path
  and a Retry button; every action reports its outcome in a dismissible
  banner.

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
  containers, logs with TTY-aware demultiplexing, images including remove and
  prune, volumes including remove, networks, system info)
- `internal/app` — native UI: injected engine, per-view load state,
  asynchronous fetches published to the UI thread via `Window.Update`,
  sidebar and status bar (`view.go`), the four list views
  (`containers.go`, `images.go`, `volumes.go`, `networks.go`), the container
  detail view (`container_detail.go`, `logs.go`) and confirmation dialogs
  (`dialogs.go`)
- `scripts/check-version.sh`, `.github/workflows/ci.yml` — version check and CI

## License

[MIT](LICENSE)
