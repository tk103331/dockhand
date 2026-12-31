package app

import (
	"fmt"

	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/navigation"
	"github.com/egoist/mygo/ui"
)

const (
	langEN = "en"
	langZH = "zh"
)

var zhStrings = map[string]string{
	// Navigation & sidebar
	"Containers":   "容器",
	"Compose":      "Compose 项目",
	"Images":       "镜像",
	"Volumes":      "卷",
	"Builds":       "构建缓存",
	"Networks":     "网络",
	"Events":       "事件",
	"Storage":      "存储与系统",
	"Quick Jump":   "快速跳转",
	"Views":        "视图",
	"Light":        "浅色",
	"Dark":         "深色",
	"Auto":         "跟随系统",
	"Toggle theme": "切换主题",

	// Status bar & daemon
	"Connected":                 "已连接",
	"Connecting…":               "正在连接…",
	"Daemon unreachable":        "守护进程不可达",
	"Docker daemon unreachable": "Docker 守护进程不可达",
	"Docker daemon":             "Docker 守护进程",
	"Switch daemon":             "切换守护进程",
	"Switch Docker daemon":      "切换 Docker 守护进程",
	"Auto-refresh":              "自动刷新",
	"Daemon endpoint: ":         "守护进程地址：",
	"Socket: ":                  "套接字：",
	"Remote Docker":             "远程 Docker",
	"Active":                    "当前使用",
	"Use":                       "使用",
	"Custom endpoint":           "自定义地址",
	"Show Dockhand":             "显示 Dockhand",
	"Quit Dockhand":             "退出 Dockhand",
	"Open Details":              "打开详情",

	// Common actions & controls
	"Refresh":             "刷新",
	"Prune":               "清理",
	"Back":                "返回",
	"Dismiss":             "关闭",
	"Close":               "关闭",
	"Retry":               "重试",
	"Cancel":              "取消",
	"Remove":              "删除",
	"Start":               "启动",
	"Stop":                "停止",
	"Restart":             "重启",
	"Pause":               "暂停",
	"Unpause":             "恢复",
	"Resume":              "继续",
	"Rename":              "重命名",
	"Commit":              "提交镜像",
	"Limits":              "资源限制",
	"Clone":               "克隆",
	"Create":              "创建",
	"Save":                "保存",
	"Apply":               "应用",
	"Connect":             "连接",
	"Disconnect":          "断开",
	"Clear":               "清空",
	"Clear filter":        "清除筛选",
	"Export":              "导出",
	"Copy":                "复制",
	"Copy ID":             "复制 ID",
	"Copy JSON":           "复制 JSON",
	"Copy name":           "复制名称",
	"Copy path":           "复制路径",
	"Copy step":           "复制步骤",
	"Copy docker run":     "复制 docker run",
	"Copy exec":           "复制 exec",
	"Raw JSON":            "原始 JSON",
	"Summary":             "摘要视图",
	"Details":             "详情",
	"Search":              "搜索",
	"Upload":              "上传",
	"Download":            "下载",
	"Root":                "根目录",
	"Up":                  "上一级",
	"Select all":          "全选",
	"Deselect all":        "取消全选",
	"Start selected":      "启动选中",
	"Stop selected":       "停止选中",
	"Restart selected":    "重启选中",
	"Remove selected":     "删除选中",
	"Run":                 "运行",
	"Run container":       "运行容器",
	"Create container":    "创建容器",
	"Create volume":       "创建卷",
	"Create network":      "创建网络",
	"Reclaim space":       "回收空间",
	"Reclaim":             "回收",
	"Load .tar":           "导入 .tar",
	"Save .tar":           "导出 .tar",
	"Tag":                 "打标签",
	"Pull":                "拉取",
	"Pull image":          "拉取镜像",
	"Pull / Search image": "拉取 / 搜索镜像",
	"Pull update":         "拉取更新",
	"Search Hub":          "搜索 Hub",
	"Cancel pull":         "取消拉取",
	"Local":               "本地镜像",
	"Hub":                 "搜索 Hub",
	"Raw":                 "文本",
	"Form":                "表单",
	"Add variable":        "添加变量",
	"Add port":            "添加端口",
	"Add mount":           "添加挂载",

	// Filter & dropdown values
	"All":      "全部",
	"Running":  "运行中",
	"Stopped":  "已停止",
	"In Use":   "使用中",
	"Unused":   "未使用",
	"Dangling": "悬空",
	"Shared":   "共享",
	"Cached":   "已缓存",
	"Error":    "错误",
	"Warn":     "警告",
	"Info":     "信息",
	"stdout":   "标准输出",
	"stderr":   "标准错误",

	// Container states & health
	"running":    "运行中",
	"exited":     "已退出",
	"paused":     "已暂停",
	"restarting": "重启中",
	"created":    "已创建",
	"dead":       "已停止",
	"unknown":    "未知",
	"healthy":    "健康",
	"unhealthy":  "异常",
	"starting":   "启动中",
	"Added":      "新增",
	"Modified":   "修改",
	"Deleted":    "删除",

	// Filter placeholders
	"Filter containers": "筛选容器",
	"Filter images":     "筛选镜像",
	"Filter volumes":    "筛选卷",
	"Filter networks":   "筛选网络",
	"Filter compose":    "筛选 Compose",
	"Filter builds":     "筛选构建缓存",
	"Filter logs":       "筛选日志",
	"Filter stack logs": "筛选项目日志",
	"Filter files":      "筛选文件",

	// Table columns
	"Name":               "名称",
	"Image":              "镜像",
	"State":              "状态",
	"Status":             "状态",
	"Ports":              "端口",
	"Actions":            "操作",
	"Repository":         "仓库",
	"Size":               "大小",
	"Created":            "创建时间",
	"Driver":             "驱动",
	"Scope":              "作用域",
	"Subnet":             "子网",
	"Step / Description": "步骤 / 描述",
	"Type":               "类型",
	"Used":               "复用",
	"Resource":           "资源",
	"Total":              "总数",
	"Active count":       "活跃",
	"Reclaimable":        "可回收",
	"Date Modified":      "修改时间",
	"Kind":               "类型",
	"Folder":             "文件夹",
	"File":               "文件",
	"Symlink":            "符号链接",
	"Change":             "变更",
	"Path":               "路径",
	"Host Port":          "主机端口",
	"Container Port":     "容器端口",
	"Protocol":           "协议",

	// Detail tabs & sections
	"Overview":                           "概览",
	"Logs":                               "日志",
	"Stats":                              "监控",
	"Shell":                              "终端",
	"Files":                              "文件",
	"Processes":                          "进程",
	"Changes":                            "变更",
	"Layers":                             "镜像层",
	"Inspect":                            "详情概览",
	"Port Forwards":                      "端口转发",
	"Domain":                             "域名",
	"Environment variables":              "环境变量",
	"Environment":                        "环境变量",
	"Mounts":                             "挂载",
	"Labels":                             "标签",
	"Entrypoint":                         "入口点",
	"Command":                            "命令",
	"Working dir":                        "工作目录",
	"Uptime":                             "运行时间",
	"Exit code":                          "退出码",
	"Restarts":                           "重启次数",
	"Health":                             "健康状态",
	"Health log":                         "健康日志",
	"User":                               "用户",
	"Platform":                           "平台",
	"Tags":                               "标签",
	"Exposed":                            "暴露端口",
	"Used by":                            "关联容器",
	"Image details":                      "镜像详情",
	"Volume details":                     "卷详情",
	"Network details":                    "网络详情",
	"Mountpoint":                         "挂载点",
	"Gateway":                            "网关",
	"Internal":                           "仅内部",
	"Connected containers":               "已连接容器",
	"Added in this image":                "此镜像中添加",
	"added in this image":                "此镜像中添加",
	"From base image":                    "来自基础镜像",
	"How it runs":                        "运行方式",
	"Image settings":                     "镜像的设置",
	"Config":                             "设置",
	"layers":                             "层",
	"Disk usage":                         "磁盘占用",
	"Engine":                             "引擎版本",
	"API version":                        "API 版本",
	"Endpoint":                           "连接地址",
	"Kernel":                             "内核",
	"Arch":                               "架构",
	"Memory":                             "内存",
	"Network":                            "网络",
	"Block I/O":                          "磁盘 I/O",
	"Resource usage":                     "资源监控",
	"CPU history":                        "CPU 历史",
	"Memory history":                     "内存历史",
	"Memory limit":                       "内存限额",
	"Container output":                   "容器日志",
	"Follow":                             "实时跟踪",
	"Stop following":                     "停止跟踪",
	"Reload logs":                        "重新加载",
	"Timestamps":                         "时间戳",
	"Wrap":                               "自动换行",
	"Container files":                    "容器文件",
	"Running processes":                  "运行中进程",
	"Filesystem changes":                 "文件系统变更",
	"Refresh processes":                  "刷新进程",
	"Refresh changes":                    "刷新变更",
	"Refresh files":                      "刷新文件",
	"Start shell":                        "启动终端",
	"Retry shell":                        "重试终端",
	"New shell":                          "新建终端",
	"Starting shell…":                    "正在启动终端…",
	"No shell is running.":               "暂无运行中的终端。",
	"Leaving this tab closes the shell.": "离开此标签页将关闭终端。",
	"Build step details":                 "构建步骤详情",
	"Usage":                              "复用次数",
	"Last used":                          "上次使用",
	"Step":                               "步骤",
	"Parents":                            "父级缓存",
	"Docker Hub results":                 "Docker Hub 搜索结果",
	"Official":                           "官方",
	"Live events":                        "实时事件",
	"Streaming":                          "监听中",
	"Paused":                             "已暂停",

	// Create container & other modals
	"Name (optional)":                                 "名称（可选）",
	"Volume mounts (optional)":                        "卷挂载（可选）",
	"Working directory (optional)":                    "工作目录（可选）",
	"Restart policy":                                  "重启策略",
	"Port mappings":                                   "端口映射",
	"Auto-start":                                      "创建后自动启动",
	"Creating…":                                       "正在创建…",
	"Local images":                                    "本地镜像",
	"No matching local images.":                       "没有匹配的本地镜像。",
	"Loading local images…":                           "正在加载本地镜像…",
	"Searching Docker Hub…":                           "正在搜索 Docker Hub…",
	"No Docker Hub images found.":                     "未找到匹配的 Docker Hub 镜像。",
	"No images found on Docker Hub.":                  "在 Docker Hub 上未找到匹配的镜像。",
	"Search Docker Hub to select an image.":           "搜索 Docker Hub 选择镜像。",
	"No environment variables added.":                 "暂未添加环境变量。",
	"No port mappings added.":                         "暂未添加端口映射。",
	"No volume mounts added.":                         "暂未添加卷挂载。",
	"Leave empty for a generated name":                "留空则自动生成名称",
	"Leave empty for generated name":                  "留空则自动生成名称",
	"Arguments for entrypoint":                        "传递给入口点的参数",
	"e.g. alpine:latest or pick Local / Hub":          "如 alpine:latest，或选择本地/搜索 Hub",
	"Search Docker Hub (e.g. nginx, postgres)":        "搜索 Docker Hub（如 nginx、postgres）",
	"Host port (e.g. 8080)":                           "主机端口（如 8080）",
	"Container port (e.g. 80)":                        "容器端口（如 80）",
	"Host path or volume name":                        "宿主机路径或卷名称",
	"Container path (e.g. /data)":                     "容器路径（如 /data）",
	"Image to pull, e.g. alpine:latest":               "输入镜像名称，如 alpine:latest",
	"Container name or ID to connect":                 "输入要连接的容器名称或 ID",
	"Container name":                                  "容器名称",
	"Snapshot message":                                "快照备注",
	"Choose host folder":                              "选择宿主机目录",
	"Browse folder":                                   "选择目录",
	"Rename container":                                "重命名容器",
	"New name":                                        "新名称",
	"Commit container to image":                       "提交容器为镜像",
	"Image reference":                                 "镜像名称",
	"Comment (optional)":                              "备注（可选）",
	"Update container limits":                         "修改容器资源限制",
	"Memory limit in MiB (optional)":                  "内存限制（MiB，可选）",
	"CPU limit (optional)":                            "CPU 限制（可选）",
	"Volume name (optional)":                          "卷名称（可选）",
	"Network name":                                    "网络名称",
	"Internal (restrict external access)":             "内部网络（禁止外部访问）",
	"Tag image":                                       "给镜像打标签",
	"Target repository:tag":                           "目标 仓库:标签",
	"Mount":                                           "挂载路径",
	"Enter an image reference above and choose Pull.": "点击右上角“拉取镜像”拉取或搜索镜像。",
	"There are no volumes on this Docker daemon.":     "当前 Docker 守护进程暂无卷。",
	"There are no networks on this Docker daemon.":    "当前 Docker 守护进程暂无网络。",
	"No running container for this image":             "暂无运行此镜像的容器",
	"Start a container using this image to browse its live filesystem.":         "启动一个使用此镜像的容器以浏览实时文件系统。",
	"Cannot browse volume files":                                                "无法浏览卷文件",
	"Start a container mounting this volume to inspect and download its files.": "启动一个挂载此卷的容器以查看和下载文件。",
	"No layer history": "暂无镜像层历史",
	"The daemon did not report history for this image.":      "守护进程未返回该镜像的历史记录。",
	"Waiting for the container details before loading logs…": "等待加载容器详情后再获取日志…",
	"Retry logs":   "重试日志",
	"Retry files":  "重试文件",
	"(empty file)": "（空文件）",

	// Quick Jump categories & actions
	"Container":                          "容器",
	"Volume":                             "卷",
	"Action":                             "操作",
	"Navigate":                           "导航",
	"Go to Containers":                   "前往容器",
	"Go to Compose":                      "前往 Compose 项目",
	"Go to Images":                       "前往镜像",
	"Go to Volumes":                      "前往卷",
	"Go to Builds":                       "前往构建缓存",
	"Go to Networks":                     "前往网络",
	"Go to Events":                       "前往事件",
	"Go to Storage":                      "前往存储与系统",
	"Toggle language":                    "切换语言",
	"Refresh current view":               "刷新当前视图",
	"Open container logs":                "打开容器日志",
	"Open interactive terminal":          "打开交互式终端",
	"Create and start a new container":   "创建并启动新容器",
	"Pull an image or search Docker Hub": "拉取镜像或搜索 Docker Hub",
	"Switch context, OrbStack, Kiri or custom endpoint":           "切换上下文、OrbStack、Kiri 或自定义地址",
	"Cycle System / Light / Dark appearance":                      "切换 跟随系统 / 浅色 / 深色 外观",
	"Switch between English and 简体中文":                             "在 English 与 简体中文 间切换",
	"Reload daemon status and active page":                        "重新加载守护进程状态和当前页面",
	"Switch sidebar page":                                         "切换侧边栏页面",
	"No matching containers, resources, or commands.":             "没有匹配的容器、资源或命令。",
	"Search containers, logs, shells, images, volumes, commands…": "搜索容器、日志、终端、镜像、卷或命令…",

	// Loading / empty states
	"No containers":                  "暂无容器",
	"No Compose projects":            "暂无 Compose 项目",
	"No images":                      "暂无镜像",
	"No volumes":                     "暂无卷",
	"No build cache records":         "暂无构建缓存记录",
	"No networks":                    "暂无网络",
	"No events yet":                  "暂无事件",
	"No logs to show.":               "暂无日志。",
	"No log output yet.":             "暂无日志输出。",
	"No running processes reported.": "暂无运行中进程。",
	"No filesystem changes in this container's writable layer.": "容器可写层暂无文件系统变更。",
	"No containers currently use this image.":                   "当前没有容器使用此镜像。",
	"No loaded containers mount this volume.":                   "当前没有容器挂载此卷。",
	"No containers are connected to this network.":              "当前没有容器连接到此网络。",
	"Select a file to preview its contents.":                    "选择左侧文件以预览内容。",
	"This directory is empty.":                                  "此目录为空。",
	"Loading containers…":                                       "正在加载容器…",
	"Loading Compose projects…":                                 "正在加载 Compose 项目…",
	"Loading images…":                                           "正在加载镜像…",
	"Loading volumes…":                                          "正在加载卷…",
	"Loading build cache…":                                      "正在加载构建缓存…",
	"Loading networks…":                                         "正在加载网络…",
	"Loading container details…":                                "正在加载容器详情…",
	"Loading image details…":                                    "正在加载镜像详情…",
	"Loading network details…":                                  "正在加载网络详情…",
	"Loading logs…":                                             "正在加载日志…",
	"Loading files…":                                            "正在加载文件…",
	"Loading file…":                                             "正在加载文件…",
	"Loading processes…":                                        "正在加载进程…",
	"Loading filesystem changes…":                               "正在加载文件系统变更…",
	"Calculating storage usage…":                                "正在计算存储占用…",
	"Collecting stats…":                                         "正在采集监控数据…",
	"Waiting for stats…":                                        "等待监控数据…",
	"Running bulk action…":                                      "正在执行批量操作…",
	"Removing selected images…":                                 "正在删除选中镜像…",
	"Removing selected volumes…":                                "正在删除选中卷…",
	"Removing selected networks…":                               "正在删除选中网络…",
	"No containers match the filter.":                           "没有符合筛选条件的容器。",
	"No Compose projects match the filter.":                     "没有符合筛选条件的 Compose 项目。",
	"No images match the filter.":                               "没有符合筛选条件的镜像。",
	"No volumes match the filter.":                              "没有符合筛选条件的卷。",
	"No build records match the filter.":                        "没有符合筛选条件的构建缓存。",
	"No networks match the filter.":                             "没有符合筛选条件的网络。",
	"No files match the filter.":                                "没有符合筛选条件的文件。",
	"Could not load containers":                                 "无法加载容器",
	"Could not load Compose projects":                           "无法加载 Compose 项目",
	"Could not load images":                                     "无法加载镜像",
	"Could not load volumes":                                    "无法加载卷",
	"Could not load build cache":                                "无法加载构建缓存",
	"Could not load networks":                                   "无法加载网络",
	"Could not load storage usage":                              "无法加载存储占用",
	"Could not inspect container":                               "无法获取容器详情",
	"Could not inspect image":                                   "无法获取镜像详情",
	"Could not inspect network":                                 "无法获取网络详情",
	"Off":                                                       "关闭",
	"On":                                                        "开启",
	"None":                                                      "无",
	"Live":                                                      "实时",
	"Time":                                                      "时间",
	"Actor":                                                     "对象",
	"Waiting for events…":                                       "等待事件…",
	"Subscribing to Docker events…":                             "正在订阅 Docker 事件…",
	"Could not subscribe to events":                             "无法订阅事件",
	"Paused. Press Resume to keep receiving events.":            "已暂停。点击“继续”以继续接收事件。",
	"No stopped containers to prune.":                           "没有可清理的已停止容器。",
	"Build cache":                                               "构建缓存",
	"Choose a discovered engine or Docker CLI context, or enter a custom endpoint.": "选择自动发现的引擎或 Docker CLI 上下文，或输入自定义地址。",
	"No local Docker sockets or contexts were detected.":                            "未检测到本地 Docker 套接字或上下文。",
	"Stack logs: ":                         "项目日志：",
	"Loading stack logs…":                  "正在加载项目日志…",
	"No log output from this stack.":       "该项目暂无日志输出。",
	"No stack log lines match the filter.": "没有符合筛选条件的项目日志。",
	"Containers started with Docker Compose appear here grouped by project.": "通过 Docker Compose 启动的容器将按项目分组显示在这里。",
	"Containers have not been loaded yet.":                                   "尚未加载容器列表。",
	"Compose projects have not been loaded yet.":                             "尚未加载 Compose 项目。",
	"Images have not been loaded yet.":                                       "尚未加载镜像列表。",
	"Volumes have not been loaded yet.":                                      "尚未加载卷列表。",
	"Build cache has not been loaded yet.":                                   "尚未加载构建缓存。",
	"Networks have not been loaded yet.":                                     "尚未加载网络列表。",
	"Events have not been loaded yet.":                                       "尚未加载事件流。",
	"Storage usage has not been loaded yet.":                                 "尚未加载存储占用。",

	// Confirmation dialogs
	"Prune stopped containers?": "清理已停止的容器？",
	"Removes all stopped containers. Running containers and volumes are kept. This cannot be undone.": "将永久删除所有已停止的容器。运行中的容器和卷会保留，此操作无法撤销。",
	"This stops the container if it is running and permanently deletes it. Its volumes are kept.":     "如果容器正在运行，将先停止并永久删除它，挂载的卷会保留。",
	"Selected containers will be stopped if running and permanently deleted. Volumes are kept.":       "选中的容器（如正在运行会先停止）将被永久删除，卷会保留。",
	"Prune unused images?": "清理未使用的镜像？",
	"Removes dangling images that no container uses. This cannot be undone.":                      "将删除所有未被容器使用的悬空镜像，此操作无法撤销。",
	"Selected images will be untagged and deleted unless used by a container.":                    "选中的镜像将被取消标签并删除（正被容器使用的除外）。",
	"The image is untagged and its layers are deleted unless another tag or container uses them.": "该镜像将被取消标签，除非有其他标签或容器引用，否则其镜像层将被删除。",
	"Prune unused volumes?": "清理未使用的卷？",
	"Permanently deletes all local volumes not used by any container. This cannot be undone.":                     "将永久删除所有未被容器使用的本地卷，此操作无法撤销。",
	"This permanently deletes the selected volumes and their data. Volumes in use cannot be removed.":             "将永久删除选中的卷及其数据，正在使用中的卷无法删除。",
	"This permanently deletes the volume and the data it holds. Volumes in use by a container cannot be removed.": "将永久删除该卷及其保存的数据，正在被容器使用的卷无法删除。",
	"Prune Docker build cache?": "清理 Docker 构建缓存？",
	"Removes unused build cache records to reclaim disk space. Existing images and containers are kept.": "将删除未使用的构建缓存以回收磁盘空间，现有镜像和容器会保留。",
	"Prune unused networks?": "清理未使用的网络？",
	"Removes all custom networks not used by any container. Predefined networks are kept.":  "将删除所有未被容器使用的自定义网络，系统预置网络会保留。",
	"Selected custom networks will be deleted. Predefined networks are never removed.":      "选中的自定义网络将被删除，系统预置网络不会被删除。",
	"This deletes the network. Networks with active container endpoints cannot be removed.": "将删除此网络，仍有容器连接的网络无法删除。",
	"Reclaim unused Docker storage?": "回收未使用的 Docker 存储空间？",
	"Prunes unused build cache, stopped containers, dangling images, and unused networks. Volumes are kept.": "将清理未使用的构建缓存、已停止容器、悬空镜像和未使用网络，卷会保留。",
}

// tr translates key using the app's current language without creating an extra
// reactive subscription (safe inside views already keyed on a.lang.Get()).
func (a *App) tr(key string) string {
	return tr(a.lang.Peek(), key)
}

// tr translates an English UI string into lang (falling back to key for "en"
// or any untranslated label).
func tr(lang, key string) string {
	if lang == langZH {
		if v, ok := zhStrings[key]; ok {
			return v
		}
	}
	return key
}

// trSelected formats "N selected" in lang.
func trSelected(lang string, n int) string {
	if lang == langZH {
		return fmt.Sprintf("已选 %d 项", n)
	}
	return fmt.Sprintf("%d selected", n)
}

// trPlural formats a count with singular/plural English or Chinese unit.
func trPlural(lang string, n int, one, many, zhUnit string) string {
	if lang == langZH {
		return fmt.Sprintf("%d %s", n, zhUnit)
	}
	return plural(n, one, many)
}

// trTotalSize formats "· 32.6 GB total" in lang.
func trTotalSize(lang string, bytes int64) string {
	if lang == langZH {
		return "· 共 " + formatBytes(bytes)
	}
	return "· " + formatBytes(bytes) + " total"
}

// translatedTabs renders UnderlineTabs using translated labels while keeping
// active synchronized to the canonical English tab keys.
func translatedTabs(label string, keys []string, active *ui.Signal[string], lang string) ui.Element {
	if lang != langZH {
		return navigation.UnderlineTabs(label, keys, active)
	}
	labels := make([]string, len(keys))
	toKey := make(map[string]string, len(keys))
	toLabel := make(map[string]string, len(keys))
	for i, k := range keys {
		l := tr(lang, k)
		labels[i] = l
		toKey[l] = k
		toLabel[k] = l
	}
	initLbl := toLabel[active.Peek()]
	if initLbl == "" && len(labels) > 0 {
		initLbl = labels[0]
	}
	disp := ui.NewSignal(initLbl)
	ui.Watch(disp.Get, func(lbl, prev string) {
		if prev == "" {
			return
		}
		if k, ok := toKey[lbl]; ok && active.Peek() != k {
			active.Set(k)
		}
	})
	ui.Watch(active.Get, func(k, prev string) {
		if prev == "" {
			return
		}
		if l, ok := toLabel[k]; ok && disp.Peek() != l {
			disp.Set(l)
		}
	})
	return navigation.UnderlineTabs(tr(lang, label), labels, disp)
}

// translatedDropdown renders a choice.Dropdown using translated option labels
// while keeping selected synchronized to canonical English keys.
func translatedDropdown(label string, keys []string, selected *ui.Signal[string], lang string, onChange func()) ui.Element {
	if lang != langZH {
		el := choice.Dropdown(label, keys, selected)
		if onChange != nil {
			el.OnChange(onChange)
		}
		return el
	}
	labels := make([]string, len(keys))
	toKey := make(map[string]string, len(keys))
	toLabel := make(map[string]string, len(keys))
	for i, k := range keys {
		l := tr(lang, k)
		labels[i] = l
		toKey[l] = k
		toLabel[k] = l
	}
	initLbl := toLabel[selected.Peek()]
	if initLbl == "" && len(labels) > 0 {
		initLbl = labels[0]
	}
	disp := ui.NewSignal(initLbl)
	el := choice.Dropdown(tr(lang, label), labels, disp)
	el.OnChange(func() {
		if k, ok := toKey[disp.Peek()]; ok && selected.Peek() != k {
			selected.Set(k)
		}
		if onChange != nil {
			onChange()
		}
	})
	ui.Watch(selected.Get, func(k, prev string) {
		if prev == "" {
			return
		}
		if l, ok := toLabel[k]; ok && disp.Peek() != l {
			disp.Set(l)
		}
	})
	return el
}

// t returns a reactive translation getter for the current language.
func (a *App) t(key string) func() string {
	return func() string {
		return tr(a.lang.Get(), key)
	}
}

// tNow translates key for the current language inside an existing reactive scope.
func (a *App) tNow(key string) string {
	return tr(a.lang.Get(), key)
}

func (a *App) toggleLang() {
	if a.lang.Get() == langZH {
		a.lang.Set(langEN)
	} else {
		a.lang.Set(langZH)
	}
	a.persistSettings()
	a.updateTrayMenu()
}
