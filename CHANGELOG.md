# Changelog

All notable changes to Dockhand are documented in this file. The section of
the current version is included in the release notes of updates built with
`go tool mygo build`.

## 0.2.0

### Highlights

- **Compose projects view**: automatically groups containers by
  `com.docker.compose.project` labels into collapsible stacks with working
  directory metadata, running/total badges, and project-wide Start, Stop,
  Restart and Remove actions.
- **Multi-daemon & context switcher**: auto-detects Kiri sockets
  (`~/.kiri/run/docker.sock` and `/run/kiri/docker.sock`), OrbStack, Docker
  Desktop, Colima, Rancher Desktop, `DOCKER_HOST`, and Docker CLI contexts
  (`~/.docker/contexts/meta`), with hot switching from the status bar without
  restarting.
- **Menu bar / system tray**: native tray icon showing connection state,
  running container count, quick Start/Stop controls, Show Window and Refresh.
- **Container detail upgrades**:
  - **Overview**: Copy ID, clickable published TCP port URLs (open in browser),
    full Environment variables, attached Networks (IP/Gateway/MAC), Labels,
    and a Raw JSON toggle.
  - **Logs**: real-time substring search, level filter (`All` / `Error` /
    `Warn` / `Info`) with color highlights, Timestamps toggle, Clear, and
    Export to `.log`.
  - **Files**: container filesystem browser with directory navigation, inline
    text preview (up to 256 KiB with binary detection), Copy, Download and
    Upload (`CopyFromContainer` / `CopyToContainer`).
  - **Processes (`top`) & Changes (`diff`)**: live process table and
    writable-layer filesystem changes (`Added` / `Modified` / `Deleted`).
  - **Container actions**: Pause / Unpause, Rename, Commit to image, and live
    Limits update (memory, CPUs, restart policy via `ContainerUpdate`).
- **Containers, Images, Volumes & Networks management**:
  - Clickable column-header sorting across all four resource tables.
  - Multi-select bulk actions on Containers (Start / Stop / Restart / Remove)
    and bulk Remove on Images, Volumes and custom Networks.
  - State filter (`All` / `Running` / `Stopped`) and Prune stopped containers.
  - Run container form expanded with Volume mounts, Working directory, and
    Restart policy, plus quick **Run** directly from any image row or detail.
  - Docker Hub **Search**, Cancel pull, Image detail (**Info** + **Layers**
    history), **Tag**, **Save .tar**, and **Load .tar**.
  - **Create volume**, **Prune volumes**, and Volume detail (mountpoint,
    used-by containers, labels).
  - Network filter, **Create network**, custom **Remove** (protecting
    `bridge`/`host`/`none`), **Prune networks**, and Network detail with online
    **Connect / Disconnect** of containers.
- **Storage & system overview**: daemon system info, `system df` disk usage
  breakdown (Images, Containers, Volumes, Build cache) and one-click
  **Reclaim space**.
- **Appearance, i18n, shortcuts & persistence**: System / Light / Dark theme
  toggle, English / 简体中文 switcher, `Cmd/Ctrl+R` refresh and `Esc` back
  shortcuts, and atomic settings persistence (`settings.json`).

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
