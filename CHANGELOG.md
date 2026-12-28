# Changelog

All notable changes to Dockhand are documented in this file. The section of
the current version is included in the release notes of updates built with
`go tool mygo build`.

## 0.1.0

### Foundation

- **Native MyGO scaffold**: single pure-Go binary with no cgo and no WebView,
  using MyGo's native `ui` package (GPU-drawn), pinned to MyGO v0.11.1.
- **Docker engine layer** (`internal/docker`): `Engine` interface over the
  moby/moby client v0.6.4 / API v1.57.1 covering ping, container listing,
  inspect, start, stop, restart, remove, log streaming, images, volumes,
  networks and system info. Daemon endpoint resolution follows `DOCKER_HOST`,
  then `~/.orbstack/run/docker.sock`, then `/var/run/docker.sock`. Every
  method returns a typed, user-presentable `*docker.Error` when the daemon is
  unreachable, and never panics.
- **App state** (`internal/app`): `App` with the injected engine, container
  loading / loaded / error state, and asynchronous loading published to the
  UI thread through `Window.Update` with stale-result rejection.
- **Placeholder window**: shows the daemon endpoint and the list of
  containers with Refresh and Retry actions. The full interface comes next.
- **Tests**: unit tests for socket resolution, error classification, API
  version negotiation and every operation against an in-process fake daemon,
  plus `ui.NewTester` tests for the app state machine — no Docker daemon
  required.
