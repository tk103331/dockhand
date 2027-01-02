<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/branding/logo-light.png">
    <img src="docs/branding/logo.png" alt="Dockhand" width="480">
  </picture>
</p>

<h1 align="center">Dockhand</h1>

<p align="center">
  English | <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <strong>A native desktop client for Docker.</strong><br>
  Containers, images, volumes, networks, events, live stats and a real terminal —<br>
  in one pure-Go window with no WebView and no cgo.
</p>

<p align="center">
  <a href="https://github.com/tk103331/dockhand/releases"><img src="https://img.shields.io/github/v/release/tk103331/dockhand?sort=semver" alt="Latest release"></a>
  <a href="https://github.com/tk103331/dockhand/actions/workflows/ci.yml"><img src="https://github.com/tk103331/dockhand/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27.3-00ADD8?logo=go&logoColor=white" alt="Go 1.27.3">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey" alt="macOS, Windows and Linux">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT license"></a>
  <img src="https://img.shields.io/badge/UI-MyGo%20native-5B8DEF" alt="Built with MyGo">
</p>

Dockhand talks to the Docker Engine API directly and draws its whole interface
on the GPU with [MyGo](https://github.com/egoist/mygo)'s native `ui` package and
[CrychicUI](https://github.com/ELY-Open-Source/CrychicUI) widgets. It is one Go
binary — no webview, no Electron, no `docker` CLI.

> **Status: 0.5.0.** Covers containers (with Compose projects inline),
> Compose stacks (with aggregated logs), images (grouped layers & files),
> volumes, build cache, networks, live events, the Docker system overview,
> multi-daemon/context switching, `Cmd/Ctrl+K` Quick Jump, toast notifications
> for operation results, full EN/中文 switching, menu bar tray controls, a
> self-drawn title bar that surfaces update checks, and a seven-tab container
> detail view (overview, logs, 2×2 live stats, interactive shell, expandable
> file tree, processes, and filesystem changes).

## Screenshots

The container list, with search, per-row actions and the Run container button:

<p align="center">
  <img src="docs/screenshots/containers.png" width="860" alt="Containers list">
</p>

Live stats and a real interactive terminal, on the container detail page:

| Stats | Shell |
| --- | --- |
| <img src="docs/screenshots/detail-stats.png" width="420" alt="Live container stats and CPU history"> | <img src="docs/screenshots/detail-shell.png" width="420" alt="Interactive shell in the container"> |

<details>
<summary>More screenshots</summary>

| Overview | Logs |
| --- | --- |
| <img src="docs/screenshots/detail-overview.png" width="400" alt="Container overview"> | <img src="docs/screenshots/detail-logs.png" width="400" alt="Container logs"> |

| Files | Changes |
| --- | --- |
| <img src="docs/screenshots/detail-files.png" width="400" alt="Container file browser"> | <img src="docs/screenshots/detail-changes.png" width="400" alt="Container filesystem changes"> |

| Compose | Images |
| --- | --- |
| <img src="docs/screenshots/compose.png" width="400" alt="Compose stacks"> | <img src="docs/screenshots/images.png" width="400" alt="Images list"> |

| Image details | Image layers |
| --- | --- |
| <img src="docs/screenshots/image-detail.png" width="400" alt="Image details and runtime settings"> | <img src="docs/screenshots/image-layers.png" width="400" alt="Image layer history"> |

| Volumes | Networks |
| --- | --- |
| <img src="docs/screenshots/volumes.png" width="400" alt="Volumes list"> | <img src="docs/screenshots/networks.png" width="400" alt="Networks list"> |

| Events | System |
| --- | --- |
| <img src="docs/screenshots/events.png" width="400" alt="Live Docker events"> | <img src="docs/screenshots/system.png" width="400" alt="Docker system overview"> |

| Quick Jump | Pull / Search |
| --- | --- |
| <img src="docs/screenshots/quick-jump.png" width="400" alt="Quick Jump palette"> | <img src="docs/screenshots/pull-image.png" width="400" alt="Pull or search an image"> |

| Run container |
| --- |
| <img src="docs/screenshots/run-container.png" width="400" alt="Run container dialog"> |

</details>

The 简体中文 README shows the same screens in Chinese.

## Features

- **Containers** — sortable table of name, image, state, status and ports;
  text search plus All / Running / Stopped state filter; Start, Stop, Restart,
  Pause / Unpause, Rename and Remove; multi-select bulk actions (Start, Stop,
  Restart, Remove); Prune stopped containers. Compose projects fold into the
  list with their own badges and a toggle that hides or shows them. Clicking a
  name opens the container's detail page.
- **Compose** — groups containers automatically by `com.docker.compose.project`
  labels into collapsible stacks with working directory info, running/total
  badges, and project-wide Start, Stop, Restart and Remove actions, plus a
  dedicated project page with an overview, aggregated logs and a shell.
- **Container detail** — seven tabs that start their work on demand and stop it
  when you leave, plus Pause / Unpause, Rename, Commit to image, and live
  Limits update (memory, CPUs, restart policy):
  - **Overview** — inspect summary with Copy ID, clickable published TCP port
    URLs (open in browser), full Environment variables, attached Networks,
    Mounts, Labels, and a Raw JSON view.
  - **Logs** — tail selector (100–2000 lines), Follow / Stop following,
    real-time substring search, level filter (All / Error / Warn / Info) with
    color highlights, Timestamps toggle, Clear, Reload and Export to `.log`.
  - **Stats** — CPU %, memory usage against the limit, network rx/tx, PIDs
    and block I/O, sampled every 2 seconds, plus a rolling CPU history chart
    (last 60 samples) with hover.
  - **Shell** — a real interactive terminal as a Docker exec TTY, rendered
    by MyGo's terminal plugin (libghostty-vt).
  - **Files** — container filesystem browser with directory navigation, inline
    text preview (up to 256 KiB with binary detection), Copy, Download and
    Upload. The tree keeps its scroll position and expanded folders while a
    file is previewed.
  - **Processes** — live `top` process list inside the container.
  - **Changes** — writable-layer filesystem diff (Added / Modified / Deleted).
- **Events** — the daemon's live event stream with Pause, Resume and Clear;
  the last 500 events stay in memory, and stream errors show inline.
- **Images** — sortable table with filter, multi-select bulk remove, quick
  **Run**, a floating **Pull / Search** panel that reads from the local cache
  or Docker Hub, **Pull** with progress bar and cancel, **Load .tar**, Prune
  dangling images, and an Image detail view (**Info** with the runtime
  settings grouped next to the image facts, **Layers** history with the
  selected layer highlighted, **Files**, **Tag**, **Save .tar**).
- **Volumes** — sortable table with filter, multi-select bulk remove,
  **Create volume**, **Prune**, and Volume detail (mountpoint, used-by
  containers, labels).
- **Networks** — sortable table with filter, multi-select bulk remove (protecting
  predefined `bridge` / `host` / `none`), **Create network**, **Prune**, and
  Network detail (IPAM subnet/gateway, labels, and online Connect / Disconnect
  of containers).
- **Builds** — the BuildKit build cache with search, a usage filter, a step
  detail drawer and Prune.
- **System** — `system df` disk usage breakdown (Images, Containers, Volumes,
  Build cache) with one-click **Reclaim space**, the daemon's own info, its
  warnings, and expandable details for the host, storage, runtime, plugins
  and security.
- **Run container** — form for image, name, command, environment variables,
  port mappings, volume mounts, working directory, restart policy and
  auto-start, with the local and Docker Hub image pickers in popovers.
- **Quick Jump** — `Cmd/Ctrl+K` opens a palette over containers, their logs
  and shells, Compose projects, images, volumes and commands; the wheel
  scrolls it and the selected entry stays in view.
- **Unified buttons and toasts** — every toolbar uses the same buttons: icons
  only in narrow windows, icons plus labels once there is room. Operation
  results arrive as toasts instead of banners.
- **Custom title bar** — a 40px self-drawn title bar with the Quick Jump
  field, the language and theme switches, and a badge when a new version is
  available.
- **Multi-daemon switcher & menu bar tray** — switch between `DOCKER_HOST`,
  Docker CLI contexts, OrbStack, Kiri, Colima, Docker Desktop or custom
  endpoints from the status bar without restarting; native menu bar tray with
  quick Start/Stop controls.
- **Appearance, language, shortcuts & settings** — Light / Dark / System theme
  toggle, English / 简体中文 language switcher and persistent settings
  (`settings.json`). Use `Cmd/Ctrl+F` to focus the current list, log or file
  filter and select its text, `Cmd/Ctrl+R` to refresh and `Esc` to go back.
- **Auto-refresh & in-app updates** — 5-second auto-refresh toggle (pausing
  while dialogs are open) and signed in-app updates via "Check for Updates…".

## Install

Download a package from the [Releases](https://github.com/tk103331/dockhand/releases)
page:

| Platform | Packages |
| --- | --- |
| macOS (Apple silicon, Intel) | `.dmg` disk images |
| Windows (x64, arm64) | `-setup-` installers |
| Linux (amd64, arm64) | `.tar.gz` archives, `.deb`, `.rpm`, `PKGBUILD` |

Tags with a dash, such as `v0.2.0-beta.1`, are published as prereleases and
are skipped by in-app updates.

Dockhand needs a running Docker Engine API daemon — [OrbStack](https://orbstack.dev),
[Kiri](https://github.com/libracoder/kiri), Docker Desktop, Colima, or Docker
Engine on Linux. It finds the daemon in this order (and lets you switch engines
or Docker CLI contexts from the status bar):

1. `DOCKER_HOST`, when set: `unix:///path/to/docker.sock`, `tcp://host:2375`,
   or a bare socket path
2. `~/.orbstack/run/docker.sock`, when that socket exists (macOS and Linux)
3. `~/.kiri/run/docker.sock` (and `/run/kiri/docker.sock` on Linux), when present
4. `/var/run/docker.sock`, or the `npipe://./pipe/docker_engine` named pipe
   on Windows

If the daemon is not running, the window opens anyway and shows a retryable
message instead of failing.

Builds are signed ad hoc on macOS and not at all on Windows, so Gatekeeper or
SmartScreen may ask you to allow the app on another machine.

## Build from source

You need Go 1.27.3 or newer and a Docker daemon. MyGo is a `tool` dependency
in `go.mod`, so `go tool mygo` works without a separate install:

```sh
git clone https://github.com/tk103331/dockhand.git
cd dockhand
go tool mygo dev                 # run with live reload
go tool mygo build               # package the app into build/
```

`go tool mygo build` produces a native app bundle for the current platform;
pass `-platform` to cross-build (the release workflow builds
`darwin/arm64,darwin/amd64`, `windows/amd64,windows/arm64` and
`linux/amd64,linux/arm64`).

## Development

```sh
go tool mygo dev                 # run the app with live reload
go tool mygo vet .               # go vet plus native UI lifetime checks
go test ./...                    # unit tests; no Docker daemon needed
CGO_ENABLED=0 GOOS=linux go build ./...   # the cross-builds CI runs
gofmt -l .                       # must print nothing
./scripts/check-version.sh       # version agrees across mygo.json, main.go, CHANGELOG.md
```

The tests run every view against an in-process fake daemon and cover socket
resolution, error classification, API version negotiation, log streaming and
the interactive session, so the suite works without Docker installed.

Project layout:

```
.
├── main.go                  entry point: icon, menu, updater plugin, engine → app
├── mygo.json                app identity, version, update feed and public key
├── internal/
│   ├── app/                 native UI: views, detail tabs, dialogs, streaming
│   └── docker/              Engine interface and the moby client wrapper
├── resources/icon.png       app icon
├── docs/
│   ├── branding/            logo, mark and icon sources (render.sh regenerates PNGs)
│   └── screenshots/         the images in this README (zh/ holds the 中文 set)
├── scripts/                 version check and MyGo upgrade
└── .github/workflows/       CI (ci.yml) and tagged releases (release.yml)
```

`internal/app` holds the window, the self-drawn title bar and the sidebar
(`app.go`, `view.go`), the lists (`containers.go`, `compose.go`, `images.go`,
`volumes.go`, `networks.go`, `builds.go`, `events.go`), the detail pages and
their tabs (`container_detail.go`, `logs.go`, `stats.go`, `terminal.go`,
`files.go`), the Run container form (`create.go`), pull progress (`pull.go`),
the Quick Jump palette (`palette.go`), the system overview (`system.go`),
auto-refresh (`autorefresh.go`) and the dialogs and toasts (`dialogs.go`).
`internal/docker` resolves the daemon endpoint, negotiates the API version,
and returns typed user-presentable errors (`*docker.Error` with a `Kind`)
instead of panicking.

## Releasing

GitHub Actions builds and publishes a release from a tag, with signed updates
so installed apps update themselves:

1. Bump the version in `mygo.json`, in `var version` in `main.go` and in a new
   `## <version>` section of `CHANGELOG.md`, then check that they agree:

   ```sh
   ./scripts/check-version.sh
   ```

2. Commit, tag the commit with `v` plus that version, and push the tag:

   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```

The tag must match `mygo.json`; the workflow stops before building anything
otherwise. `.github/workflows/release.yml` then:

- creates a draft release titled `Dockhand v0.1.0`, with notes generated from
  the merged pull requests (the update window shows the version's
  `CHANGELOG.md` section instead);
- builds macOS disk images (arm64 and amd64) on `macos-15-intel`, Windows
  `-setup-` installers with NSIS on Ubuntu, and Linux `.tar.gz` archives,
  `.deb`, `.rpm` and `PKGBUILD` files on Ubuntu;
- uploads the installers and, when `MYGO_UPDATER_PRIVATE_KEY` is set, the
  signed full and delta updates and `update-<platform>.json` manifests that
  `github.com/egoist/mygo/plugins/updater` reads from the latest release of
  `tk103331/dockhand` (the menu's "Check for Updates…");
- publishes the draft once every platform succeeded. A tag with a dash, such
  as `v0.2.0-beta.1`, is published as a prerelease, so installed apps skip it.

### Update signing key

`go tool mygo keygen -o ~/.config/dockhand` writes the key pair there:
`mygo-update.key` is the secret and `mygo-update.pub` is the
`updates.publicKey` in `mygo.json`. Add the secret key to the repository's
secrets once, from the file outside the repo:

```sh
gh secret set MYGO_UPDATER_PRIVATE_KEY < ~/.config/dockhand/mygo-update.key
```

Installed apps accept only updates signed with that key, so losing it strands
them, and anyone who has it can ship code to users. Keep it in a password
manager too. The workflow runs without it and publishes the installers alone,
but then the app's update checks fail and no update can be installed.

### Signing

Release builds are signed ad hoc on macOS and not at all on Windows:
Gatekeeper blocks the app on other Macs until the user allows it, and
SmartScreen warns on Windows. Shipping to other people needs a Developer ID
certificate with notarization for macOS and a code-signing certificate for
Windows; MyGo's GitHub Actions documentation lists the runner steps and
secrets for both.

## Upgrading MyGo

MyGo is pinned twice in `go.mod`, by the `require` line and the `tool`
directive, so an upgrade bumps both:

```sh
scripts/upgrade-mygo.sh latest          # newest tagged version
scripts/upgrade-mygo.sh v1.0.0-beta.19  # a specific version
```

The script refuses to run on a dirty tree, bumps the module with `go get` and
`go mod tidy`, then runs the checks CI runs: `go tool mygo migrate-ui .`
(preview only), `go tool mygo vet .`, gofmt, `./scripts/check-version.sh`,
`go test ./...` and the Linux and Windows cross-builds. It prints the MyGo
version before and after, stops at the first failure, rolls `go.mod` and
`go.sum` back so the tree is unchanged, and never commits.

CrychicUI, the widget library, pins a MyGo version of its own — version 1.1.1
pins MyGo v1.0.0-beta.15, the version Dockhand uses. With a newer MyGo,
CrychicUI may not compile (in 1.0, `ui.NumberInput` started returning
`*ui.NumberInputElement` instead of `ui.Element`), and the script names that
module as the blocker: upgrade CrychicUI to a version that supports the new
MyGo, or keep both pinned. Read the MyGo release notes for the versions a bump
skips, and when `migrate-ui` lists files, apply the migrations
(`go tool mygo migrate-ui -write .`) and review the diff; `TODO(mygo 1.0)`
comments mark what stays to do by hand.

`.github/dependabot.yml` opens the same bump as a weekly pull request, for
`github.com/egoist/mygo` only. Its CI run shows whether the bump works, with
the same CrychicUI limit.

## License

[MIT](LICENSE) © 2026 Dockhand contributors

## Acknowledgements

- [MyGo](https://github.com/egoist/mygo) — the native GPU UI toolkit, plus the
  terminal (libghostty-vt) and updater plugins Dockhand is built on.
- [CrychicUI](https://github.com/ELY-Open-Source/CrychicUI) — the widget
  library, including the Lucide icon set used throughout the app.
- [Ghostty](https://ghostty.org) — libghostty-vt parses and renders terminal
  output.
- [moby/moby](https://github.com/moby/moby) — Docker Engine API types and
  client (API v1.57.1).
- [OrbStack](https://orbstack.dev) and Docker Desktop — the local daemons
  Dockhand talks to.
