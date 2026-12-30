# Changelog

All notable changes to Dockhand are documented in this file. The section of
the current version is included in the release notes of updates built with
`go tool mygo build`.

## 0.1.0

### Foundation

- **Native MyGo scaffold**: single pure-Go binary with no cgo and no WebView,
  using MyGo's native `ui` package (GPU-drawn), pinned to MyGo v1.0.0-beta.15
  with CrychicUI v1.1.1 for widgets.
- **Docker engine layer** (`internal/docker`): `Engine` interface over the
  moby/moby client v0.6.4 / API v1.57.1 covering ping, container listing,
  inspect, start, stop, restart, remove, log streaming, images, volumes,
  networks and system info. Daemon endpoint resolution follows `DOCKER_HOST`,
  then `~/.orbstack/run/docker.sock`, then `/var/run/docker.sock`. Every
  method returns a typed, user-presentable `*docker.Error` when the daemon is
  unreachable, and never panics.
- **App state** (`internal/app`): `App` with the injected engine, per-view
  loading / loaded / empty / error state, and asynchronous loading published
  to the UI thread through `Window.Update` with stale-result rejection.
- **Containers view**: table with name, image, state, status and ports;
  filter box; Start, Stop, Restart and Remove (confirmation required);
  Refresh; empty state; unreachable-daemon state with the resolved socket
  path and Retry.
- **Container detail tabs**: Overview shows the inspect summary (ID, image,
  created, state, ports, environment count, mounts); Logs streams the last N
  lines with Stop following / Follow, reload and retry; Stats shows live CPU,
  memory, network, PID and block I/O usage with a CPU history chart; Shell
  opens an interactive Docker TTY (`/bin/sh`, retried once with `sh`) and
  closes on tab change, with cleanup of leftover processes by session marker.
- **Images view**: repository, tag, ID, size, created; filter; Remove with
  confirmation; Prune dangling images.
- **Volumes and Networks views**: volumes with name, driver, size when
  reported and Remove with confirmation; networks with name, driver, scope,
  ID and created.
- **Navigation and status bar**: sidebar between Containers, Images, Volumes
  and Networks; status bar with daemon connection state, Docker server
  version, API version, endpoint and app version.
- **Engine additions**: image remove/prune, volume remove and log stream
  demultiplexing for non-TTY containers.
- **Tests**: unit tests for socket resolution, error classification, API
  version negotiation and every operation against an in-process fake daemon,
  plus `ui.NewTester` tests for every view — loading, populated, empty,
  error, actions, log streaming and navigation — no Docker daemon required.

### Distribution and maintenance

- **Release workflow**: `.github/workflows/release.yml` builds macOS, Windows
  and Linux packages on a `v*` tag, creates the GitHub release (a prerelease
  for tags with a dash), and uploads signed update manifests when
  `MYGO_UPDATER_PRIVATE_KEY` is set.
- **In-app updates**: the MyGo updater plugin runs in `main.go` with "Check
  for Updates…" in the app menu, so a released version replaces the installed
  app in place.
- **MyGo upgrades**: `scripts/upgrade-mygo.sh` bumps MyGo and runs the CI
  checks, reporting when CrychicUI blocks the new version; Dependabot
  proposes the bump weekly.
