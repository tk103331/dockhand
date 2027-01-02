<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/branding/logo-light.png">
    <img src="docs/branding/logo.png" alt="Dockhand" width="480">
  </picture>
</p>

<h1 align="center">Dockhand</h1>

<p align="center">
  <a href="README.md">English</a> | 简体中文
</p>

<p align="center">
  <strong>Docker 的原生桌面客户端。</strong><br>
  容器、镜像、卷、网络、事件、实时监控和一个真正的终端——<br>
  全部装在一个纯 Go 窗口里，没有 WebView，也没有 cgo。
</p>

<p align="center">
  <a href="https://github.com/tk103331/dockhand/releases"><img src="https://img.shields.io/github/v/release/tk103331/dockhand?sort=semver" alt="最新版本"></a>
  <a href="https://github.com/tk103331/dockhand/actions/workflows/ci.yml"><img src="https://github.com/tk103331/dockhand/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <img src="https://img.shields.io/badge/Go-1.27.3-00ADD8?logo=go&logoColor=white" alt="Go 1.27.3">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-lightgrey" alt="macOS、Windows 和 Linux">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT 许可证"></a>
  <img src="https://img.shields.io/badge/UI-MyGo%20native-5B8DEF" alt="使用 MyGo 构建">
</p>

Dockhand 直接与 Docker Engine API 通信，用 [MyGo](https://github.com/egoist/mygo)
的原生 `ui` 包和 [CrychicUI](https://github.com/ELY-Open-Source/CrychicUI)
组件在 GPU 上绘制整个界面。它是一个 Go 二进制文件——没有 WebView，没有
Electron，也不依赖 `docker` 命令行。

> **状态：0.5.0。** 已覆盖容器（内嵌展示 Compose 项目）、Compose 项目（含聚合日志）、
> 镜像（含分层剖析与文件树）、存储卷、构建缓存、网络、实时事件、Docker 系统总览、
> 多引擎/Context 热切换、`Cmd/Ctrl+K` 快速跳转、操作结果 toast 提示、全量中英文实时切换、
> 系统托盘控制、可显示新版本提示的自绘标题栏，以及七标签页容器详情
> （概览、日志、2×2 实时监控、多 Shell 交互式终端、可展开文件树、进程与文件系统变更）。

## 截图

容器列表，带搜索、行内操作和「运行容器」按钮：

<p align="center">
  <img src="docs/screenshots/containers.png" width="860" alt="容器列表">
</p>

容器详情页上的实时监控和一个真正的交互式终端：

| 监控 | 终端 |
| --- | --- |
| <img src="docs/screenshots/detail-stats.png" width="420" alt="容器实时监控和 CPU 历史曲线"> | <img src="docs/screenshots/detail-shell.png" width="420" alt="容器内的交互式终端"> |

<details>
<summary>更多截图</summary>

| 概览 | 日志 |
| --- | --- |
| <img src="docs/screenshots/detail-overview.png" width="400" alt="容器概览"> | <img src="docs/screenshots/detail-logs.png" width="400" alt="容器日志"> |

| 文件 | 变更 |
| --- | --- |
| <img src="docs/screenshots/detail-files.png" width="400" alt="容器文件浏览器"> | <img src="docs/screenshots/detail-changes.png" width="400" alt="容器文件系统变更"> |

| Compose | 镜像 |
| --- | --- |
| <img src="docs/screenshots/compose.png" width="400" alt="Compose 项目"> | <img src="docs/screenshots/images.png" width="400" alt="镜像列表"> |

| 镜像详情 | 镜像层 |
| --- | --- |
| <img src="docs/screenshots/image-detail.png" width="400" alt="镜像详情与运行方式"> | <img src="docs/screenshots/image-layers.png" width="400" alt="镜像层历史"> |

| 存储卷 | 网络 |
| --- | --- |
| <img src="docs/screenshots/volumes.png" width="400" alt="存储卷列表"> | <img src="docs/screenshots/networks.png" width="400" alt="网络列表"> |

| 事件 | 系统 |
| --- | --- |
| <img src="docs/screenshots/events.png" width="400" alt="实时 Docker 事件"> | <img src="docs/screenshots/system.png" width="400" alt="Docker 系统总览"> |

| 快速跳转 | 拉取 / 搜索 |
| --- | --- |
| <img src="docs/screenshots/quick-jump.png" width="400" alt="快速跳转面板"> | <img src="docs/screenshots/pull-image.png" width="400" alt="拉取或搜索镜像"> |

| 运行容器 |
| --- |
| <img src="docs/screenshots/run-container.png" width="400" alt="运行容器对话框"> |

</details>

截图中的界面为英文版本。

## 功能

- **容器** — 支持列排序的表格（名称、镜像、状态、运行状态、端口）；关键字搜索与
  All / Running / Stopped 状态筛选；启动、停止、重启、暂停/恢复、重命名和删除；
  多选批量操作与一键清理（Prune）已停止容器。Compose 项目直接内嵌在列表中，
  带独立徽标，并可一键隐藏或展开。
- **Compose** — 自动按 `com.docker.compose.project` 标签分组展示 Compose 栈、
  运行状态和工作目录，支持折叠展开以及项目级一键 Start / Stop / Restart / Remove，
  另有独立的项目页，包含概览、聚合日志和交互式终端。
- **容器详情** — 七个按需启停的标签页，以及暂停/恢复、重命名、**Commit** 提交为
  镜像和在线修改 **Limits**（内存上限、CPU 与重启策略）：
  - **概览** — 完整 Inspect 摘要、一键复制 ID、点击已映射端口在浏览器打开、
    完整环境变量列表、已连网络与 IP/MAC、挂载、标签以及 Raw JSON 视图。
  - **日志** — 行数选择（100–2000）、跟随/暂停、实时关键字搜索、日志级别筛选与
    高亮（All / Error / Warn / Info）、Timestamps 开关、清空与导出 `.log`。
  - **监控** — 每 2 秒采样的 CPU、内存、网络、PID 和块 I/O，附带可悬停的 CPU 历史曲线。
  - **终端** — 基于 MyGo libghostty-vt 的原生交互式 Docker exec TTY 终端。
  - **文件** — 容器文件系统浏览器，支持目录导航、文本在线预览（上限 256 KiB，自动
    识别二进制文件）、复制、下载到本地与上传进容器；预览文件时文件树会保持滚动
    位置和已展开的目录。
  - **进程（Processes）** — 查看容器内实时进程列表（`top`）。
  - **变更（Changes）** — 查看容器读写层文件改动（Added / Modified / Deleted）。
- **事件** — 守护进程实时事件流，支持暂停、恢复和清空（保留最近 500 条）。
- **镜像** — 支持列排序、过滤、多选批量删除、一键 **Run** 启动、Docker Hub
  **Search** 搜索、带进度条和取消按钮的 **Pull**、**Load .tar** 导入、清理悬空镜像，
  以及镜像详情页（**信息** 与运行方式并排分组、**镜像层** 构建层历史并高亮选中层、
  **文件**、**Tag**、**Save .tar** 导出）。本地镜像与 Hub 搜索都放在浮窗里完成。
- **卷** — 支持列排序、过滤、多选批量删除、**Create volume**、**Prune** 以及卷详情页
  （挂载点、使用容器跳转与标签）。
- **网络** — 支持列排序、过滤、多选批量删除（自动保护内置 `bridge`/`host`/`none`）、
  **Create network**、**Prune** 以及网络详情页（子网/网关、标签、在线连接/断开容器）。
- **构建缓存（Builds）** — 查看 BuildKit 构建缓存，支持搜索、使用状态筛选、
  构建步骤详情抽屉与清理。
- **系统（System）** — 展示 `system df` 磁盘占用明细与一键 **Reclaim space** 空间回收、
  Docker 守护进程信息与告警，并可展开查看宿主环境、存储、运行时、插件与安全信息。
- **运行容器** — 支持镜像、名称、命令、环境变量、端口映射、卷挂载、工作目录、重启
  策略和自动启动，镜像选择使用本地与 Docker Hub 浮窗。
- **快速跳转（Quick Jump）** — `Cmd/Ctrl+K` 打开的面板可搜索容器、日志、终端、
  Compose 项目、镜像、存储卷与命令，支持滚轮滚动并保持键盘选中项可见。
- **统一按钮与 toast** — 所有界面的工具栏按钮统一设计：界面窄时只显示图标，
  宽时显示图标和名称；操作结果统一以 toast 提示。
- **自绘标题栏** — 40px 自绘标题栏，集成快速跳转输入框、语言与主题切换，
  有新版本时在标题栏显示更新提示。
- **多端点热切换 & 系统托盘** — 状态栏支持热切换 `DOCKER_HOST`、Docker CLI contexts、
  OrbStack、Kiri、Colima、Docker Desktop 或自定义端点；菜单栏托盘支持快捷启停容器。
- **主题、语言、快捷键与持久化** — 支持跟随系统/浅色/深色主题切换、中英文界面切换、
  `Cmd/Ctrl+F` 聚焦当前列表、日志或文件的筛选框并选中已有内容，
  `Cmd/Ctrl+R` 刷新、`Esc` 返回。偏好设置自动保存到本地配置文件。
- **自动刷新与内置更新** — 5 秒自动刷新开关（打开浮窗时暂停），并支持
  「检查更新…」签名更新。

## 安装

从 [Releases](https://github.com/tk103331/dockhand/releases) 页面下载安装包：

| 平台 | 安装包 |
| --- | --- |
| macOS（Apple 芯片、Intel） | `.dmg` 磁盘镜像 |
| Windows（x64、arm64） | `-setup-` 安装程序 |
| Linux（amd64、arm64） | `.tar.gz` 压缩包、`.deb`、`.rpm`、`PKGBUILD` |

带连字符的标签（例如 `v0.2.0-beta.1`）会作为预发布版本发布，一键更新会自动
跳过。

Dockhand 需要本机有正在运行的 Docker Engine API 守护进程——[OrbStack](https://orbstack.dev)、
[Kiri](https://github.com/libracoder/kiri)、Docker Desktop、Colima，或 Linux 上的 Docker Engine。
默认查找顺序如下（运行后也可在状态栏随时热切换引擎或 Docker Context）：

1. 设置了 `DOCKER_HOST` 时使用它：`unix:///path/to/docker.sock`、
   `tcp://host:2375`，或直接的 socket 路径
2. `~/.orbstack/run/docker.sock`，如果该 socket 存在（macOS 和 Linux）
3. `~/.kiri/run/docker.sock`（Linux 上还会检查 `/run/kiri/docker.sock`），如果存在
4. `/var/run/docker.sock`，Windows 上则是
   `npipe://./pipe/docker_engine` 命名管道

守护进程未运行时窗口照常打开，显示可重试的提示，而不是直接失败。

macOS 构建采用 ad-hoc 签名，Windows 构建则完全没有签名，因此在别人的机器上
打开时，Gatekeeper 或 SmartScreen 可能会要求你手动允许。

## 从源码构建

需要 Go 1.27.3 或更新版本，以及一个 Docker 守护进程。MyGo 是 `go.mod` 中的
`tool` 依赖，所以无需单独安装即可使用 `go tool mygo`：

```sh
git clone https://github.com/tk103331/dockhand.git
cd dockhand
go tool mygo dev                 # 运行应用并热重载
go tool mygo build               # 打包到 build/
```

`go tool mygo build` 为当前平台生成原生应用包；通过 `-platform` 可以交叉
构建（发布工作流构建 `darwin/arm64,darwin/amd64`、
`windows/amd64,windows/arm64` 和 `linux/amd64,linux/arm64`）。

## 开发

```sh
go tool mygo dev                 # 运行应用并热重载
go tool mygo vet .               # go vet 加原生 UI 生命周期检查
go test ./...                    # 单元测试；不需要 Docker 守护进程
CGO_ENABLED=0 GOOS=linux go build ./...   # CI 执行的交叉构建
gofmt -l .                       # 应无输出
./scripts/check-version.sh       # 校验 mygo.json、main.go、CHANGELOG.md 中的版本一致
```

测试使用进程内的假守护进程跑遍所有视图，并覆盖 socket 解析、错误分类、API
版本协商、日志流和交互式会话，因此不装 Docker 也能跑完整测试套件。

项目结构：

```
.
├── main.go                  入口：图标、菜单、更新插件、engine → app
├── mygo.json                应用标识、版本、更新源和公钥
├── internal/
│   ├── app/                 原生 UI：视图、详情标签页、对话框、流式数据
│   └── docker/              Engine 接口和 moby 客户端封装
├── resources/icon.png       应用图标
├── docs/
│   ├── branding/            Logo、标志和图标源文件（render.sh 重新生成 PNG）
│   └── screenshots/         本 README 中的截图
├── scripts/                 版本校验和 MyGo 升级
└── .github/workflows/       CI（ci.yml）和标签发布（release.yml）
```

`internal/app` 包含窗口、自绘标题栏和侧边栏（`app.go`、`view.go`）、各个列表
（`containers.go`、`compose.go`、`images.go`、`volumes.go`、`networks.go`、
`builds.go`、`events.go`）、详情页及其标签页（`container_detail.go`、
`logs.go`、`stats.go`、`terminal.go`、`files.go`）、运行容器表单（`create.go`）、
拉取进度（`pull.go`）、快速跳转面板（`palette.go`）、系统总览（`system.go`）、
自动刷新（`autorefresh.go`）和对话框与 toast（`dialogs.go`）。
`internal/docker` 负责解析守护进程端点、协商
API 版本，并返回带类型的、可直接展示给用户的错误（带 `Kind` 的
`*docker.Error`），而不是 panic。

## 发布

GitHub Actions 会根据标签构建并发布版本，并生成签名的更新，让已安装的应用
自行升级：

1. 更新 `mygo.json`、`main.go` 中的 `var version` 以及 `CHANGELOG.md` 中新增
   的 `## <version>` 小节，然后确认三者一致：

   ```sh
   ./scripts/check-version.sh
   ```

2. 提交，用 `v` 加版本号给该提交打标签，并推送标签：

   ```sh
   git tag v0.1.0
   git push origin v0.1.0
   ```

标签必须与 `mygo.json` 一致，否则工作流会在构建任何东西之前停止。
`.github/workflows/release.yml` 随后会：

- 创建一个标题为 `Dockhand v0.1.0` 的草稿发布，说明由合并的 pull request
  生成（更新窗口则改为显示该版本的 `CHANGELOG.md` 小节）；
- 在 `macos-15-intel` 上构建 macOS 磁盘镜像（arm64 和 amd64），在 Ubuntu 上
  用 NSIS 构建 Windows `-setup-` 安装程序，并构建 Linux 的 `.tar.gz` 压缩包、
  `.deb`、`.rpm` 和 `PKGBUILD` 文件；
- 上传安装包；如果设置了 `MYGO_UPDATER_PRIVATE_KEY`，还会上传签名的完整更新、
  增量更新和 `update-<platform>.json` 清单，供
  `github.com/egoist/mygo/plugins/updater` 从 `tk103331/dockhand` 的最新发布
  中读取（即菜单里的 “Check for Updates…”）；
- 所有平台都成功后发布草稿。带连字符的标签（例如 `v0.2.0-beta.1`）会作为
  预发布版本发布，已安装的应用会跳过它。

### 更新签名密钥

`go tool mygo keygen -o ~/.config/dockhand` 会把密钥对写到该目录：
`mygo-update.key` 是私钥，`mygo-update.pub` 就是 `mygo.json` 中的
`updates.publicKey`。只需把私钥（从仓库之外的文件）添加为仓库 secret 一次：

```sh
gh secret set MYGO_UPDATER_PRIVATE_KEY < ~/.config/dockhand/mygo-update.key
```

已安装的应用只接受用该密钥签名的更新，所以丢失密钥会让它们再也无法更新，
而拿到密钥的人则可以向你所有的用户推送代码。请同时把它保存在
password管理器中。不配置该密钥时工作流仍会运行并单独发布安装包，
但应用的更新检查会失败，也无法安装更新。

### 签名

发布构建在 macOS 上采用 ad-hoc 签名，在 Windows 上不签名：在其他 Mac 上
Gatekeeper 会拦截应用，直到用户手动允许；Windows 上 SmartScreen 会给出警告。
要分发给其他人，需要 macOS 的 Developer ID 证书加公证，以及 Windows 的代码
签名证书；MyGo 的 GitHub Actions 文档列出了两者所需的 runner 步骤和 secret。

## 升级 MyGo

MyGo 在 `go.mod` 中被固定了两次——`require` 行和 `tool` 指令——所以升级会
同时更新两者：

```sh
scripts/upgrade-mygo.sh latest          # 最新的已发布版本
scripts/upgrade-mygo.sh v1.0.0-beta.19  # 指定版本
```

脚本在工作区有未提交改动时拒绝运行；它用 `go get` 和 `go mod tidy` 升级模块，
然后执行与 CI 相同的检查：`go tool mygo migrate-ui .`（仅预览）、
`go tool mygo vet .`、gofmt、`./scripts/check-version.sh`、`go test ./...`
以及 Linux 和 Windows 交叉构建。它会打印升级前后的 MyGo 版本，遇到第一个
失败就停止，并把 `go.mod` 和 `go.sum` 回滚到原样，永不自动提交。

组件库 CrychicUI 自己也固定了一个 MyGo 版本——1.1.1 固定的是 MyGo
v1.0.0-beta.15，也就是 Dockhand 使用的版本。换用更新的 MyGo 时 CrychicUI
可能无法编译（在 1.0 中，`ui.NumberInput` 开始返回 `*ui.NumberInputElement`
而不是 `ui.Element`），脚本会把该模块指认为阻塞项：要么把 CrychicUI 升级到
支持新 MyGo 的版本，要么两者保持固定。请阅读 MyGo 的发布说明了解一次升级
跳过的版本；当 `migrate-ui` 列出文件时，应用迁移
（`go tool mygo migrate-ui -write .`）并审阅 diff；`TODO(mygo 1.0)` 注释标出
了仍需手动处理的部分。

`.github/dependabot.yml` 会把同样的升级作为每周一次的 pull request 提出，且
只针对 `github.com/egoist/mygo`。它的 CI 运行结果能说明升级是否可行，同样受
CrychicUI 的限制。

## 许可证

[MIT](LICENSE) © 2026 Dockhand contributors

## 致谢

- [MyGo](https://github.com/egoist/mygo) — 原生 GPU UI 工具包，以及 Dockhand
  所依赖的终端（libghostty-vt）和更新插件。
- [CrychicUI](https://github.com/ELY-Open-Source/CrychicUI) — 组件库，包括
  应用中使用的 Lucide 图标集。
- [Ghostty](https://ghostty.org) — libghostty-vt 负责解析和渲染终端输出。
- [moby/moby](https://github.com/moby/moby) — Docker Engine API 类型和客户端
  （API v1.57.1）。
- [OrbStack](https://orbstack.dev) 和 Docker Desktop — Dockhand 所连接的本地
  守护进程。
