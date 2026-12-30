# Dockhand

A Docker desktop client built with [MyGo](https://github.com/egoist/mygo)'s
native UI — inspired by Docker Desktop and OrbStack. MyGo draws the interface
on the GPU without cgo or a WebView. The terminal plugin loads libghostty-vt,
which MyGo bundles in development and release builds.

> **Status: 0.1.0.** Native views for containers, images, volumes and
> networks, a tabbed container detail view with an interactive shell, and a
> status bar with the daemon connection state and Docker version.

## Features

- **Containers** — table with name, image, state, status and ports; filter
  box; Start / Stop / Restart / Remove (with confirmation); Refresh.
- **Container detail** — Overview shows the ID, image, creation time, state,
  ports, environment size and mounts. Logs supports tail selection (100–2000),
  pause, follow, reload and retry, keeping up to 5000 lines. Stats shows live
  resource usage and CPU history. Streaming and polling stop on tab change.
- **Shell** — opens an interactive Docker TTY with `/bin/sh`. If the shell
  cannot be started—the daemon reports it missing, or the exec fails at once
  because `/bin/sh` is not in the image (the runtime's error appears in the
  TTY and the exec exits 126/127)—Dockhand retries once with `sh`, which
  searches `PATH`. Type `exit` to end the session and see its exit code.
  Switching away closes the shell. If Ctrl-D fails, Dockhand uses Linux `/proc`,
  `sh`, `tr` and `grep` to stop processes with the session's unique marker.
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

## Releasing

GitHub Actions builds and publishes a release from a tag, with signed
updates so installed apps update themselves:

1. Bump the version in `mygo.json`, in `var version` in `main.go` and in a
   new `## <version>` section of `CHANGELOG.md`, then check that they agree:

   ```sh
   ./scripts/check-version.sh
   ```

2. Commit, tag the commit with `v` plus that version, and push the tag.

   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```

The tag must match `mygo.json`; the workflow stops before building
anything otherwise. `.github/workflows/release.yml` then:

- creates a draft release titled `Dockhand v0.1.0`, with notes generated
  from the merged pull requests (the update window shows the version's
  `CHANGELOG.md` section instead);
- builds macOS disk images (arm64 and amd64) on `macos-15-intel`, Windows
  `-setup-` installers with NSIS on Ubuntu, and Linux `.tar.gz` archives,
  `.deb`, `.rpm` and `PKGBUILD` files on Ubuntu;
- uploads the installers and, when `MYGO_UPDATER_PRIVATE_KEY` is set, the
  signed full and delta updates and `update-<platform>.json` manifests
  that `github.com/egoist/mygo/plugins/updater` reads from the latest
  release of `tk103331/dockhand` (the menu's "Check for Updates…");
- publishes the draft once every platform succeeded. A tag with a dash,
  such as `v0.2.0-beta.1`, is published as a prerelease, so installed apps
  skip it.

### Update signing key

`go tool mygo keygen -o ~/.config/dockhand` writes the key pair there:
`mygo-update.key` is the secret and `mygo-update.pub` is the
`updates.publicKey` in `mygo.json`. Add the secret key to the repository's
secrets once, from the file outside the repo:

```sh
gh secret set MYGO_UPDATER_PRIVATE_KEY < ~/.config/dockhand/mygo-update.key
```

Installed apps accept only updates signed with that key, so losing it
strands them and anyone who has it can ship code to users. Keep it in a
password manager too. The workflow runs without it and publishes the
installers alone, but then the app's update checks fail and no update can
be installed.

### Signing

Release builds are signed ad hoc on macOS and not at all on Windows:
Gatekeeper blocks the app on other Macs until the user allows it, and
SmartScreen warns on Windows. Shipping to other people needs a Developer
ID certificate with notarization for macOS and a code-signing certificate
for Windows; MyGo's GitHub Actions documentation lists the runner steps and
secrets for both.

## Upgrading MyGo

MyGo is pinned twice in `go.mod`, by the `require` line and the `tool`
directive, so an upgrade bumps both:

```sh
scripts/upgrade-mygo.sh latest          # newest tagged version
scripts/upgrade-mygo.sh v1.0.0-beta.19  # a specific version
```

The script refuses to run on a dirty tree, bumps the module with `go get`
and `go mod tidy`, then runs the checks CI runs: `go tool mygo migrate-ui .`
(preview only), `go tool mygo vet .`, gofmt, `./scripts/check-version.sh`,
`go test ./...` and the Linux and Windows cross-builds. It prints the MyGo
version before and after, stops at the first failure, rolls `go.mod` and
`go.sum` back so the tree is unchanged, and never commits.

CrychicUI, the widget library, pins a MyGo version of its own. With a newer
MyGo it may not compile (in 1.0, `ui.NumberInput` started returning
`*ui.NumberInputElement` instead of `ui.Element`), and the script names
that module as the blocker: upgrade CrychicUI to a version that supports the
new MyGo, or keep both pinned. Read the MyGo release notes for the versions
a bump skips, and when `migrate-ui` lists files, apply the migrations
(`go tool mygo migrate-ui -write .`) and review the diff; `TODO(mygo 1.0)`
comments mark what stays to do by hand.

`.github/dependabot.yml` opens the same bump as a weekly pull request, for
`github.com/egoist/mygo` only. Its CI run shows whether the bump works,
with the same CrychicUI limit.

## Layout

- `main.go` — entry point: embeds the icon, resolves the daemon endpoint,
  wires `internal/app` into `mygo.App`
- `internal/docker` — `Engine` interface and the moby/moby client wrapper:
  socket resolution, API version negotiation, typed user-presentable errors
  (`*docker.Error` with a `Kind`), and the operations the UI needs (ping,
  containers, TTY-aware logs, stats, interactive exec, images including remove and
  prune, volumes including remove, networks, system info)
- `internal/app` — native UI: injected engine, per-view load state,
  asynchronous fetches published to the UI thread via `Window.Update`,
  sidebar and status bar (`view.go`), the four list views
  (`containers.go`, `images.go`, `volumes.go`, `networks.go`), the container
  detail view (`container_detail.go`, `logs.go`, `stats.go`, `terminal.go`)
  and confirmation dialogs (`dialogs.go`)
- `scripts/check-version.sh`, `.github/workflows/ci.yml` — version check and CI
- `scripts/upgrade-mygo.sh`, `.github/workflows/release.yml`,
  `.github/dependabot.yml` — MyGo upgrades and tagged releases

## License

[MIT](LICENSE)
