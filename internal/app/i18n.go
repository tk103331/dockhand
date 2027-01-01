package app

import (
	"fmt"
	"strings"

	"github.com/ELY-Open-Source/CrychicUI/choice"
	"github.com/ELY-Open-Source/CrychicUI/navigation"
	"github.com/egoist/mygo/ui"
)

const (
	langEN = "en"
	langZH = "zh"
)

var zhStrings = map[string]string{
	"%s · %d succeeded, %d failed":  "%s · 成功 %d 项，失败 %d 项",
	"%s in %s":                      "%[2]s 中的 %[1]s",
	"Could not %s %s: %s":           "无法%s %s，%s",
	"Operation details":             "操作详情",
	"Copy details":                  "复制详情",
	"Switched Docker daemon to %s.": "已切换到 Docker 守护进程 %s。",

	"Docker is not configured: no engine is available.":                                     "未配置 Docker，没有可用的引擎。",
	"A container name is required.":                                                         "请输入容器名称。",
	"A network name is required.":                                                           "请输入网络名称。",
	"A target tag (e.g. repo:tag) is required.":                                             "请输入目标标签（例如 repo:tag）。",
	"An image is required.":                                                                 "请选择或输入镜像。",
	"An image reference (e.g. myimage:latest) is required.":                                 "请输入镜像引用（例如 myimage:latest）。",
	"CPU limit must be a positive number (e.g. 0.5 or 2).":                                  "CPU 限制必须是正数（例如 0.5 或 2）。",
	"Enter a Docker daemon endpoint (e.g. unix:///var/run/docker.sock or tcp://host:2375).": "请输入 Docker 守护进程地址（例如 unix:///var/run/docker.sock 或 tcp://host:2375）。",
	"Enter a search term (e.g. nginx, postgres, redis).":                                    "请输入搜索关键词（例如 nginx、postgres、redis）。",
	"Enter a search term or image name first.":                                              "请先输入搜索关键词或镜像名称。",
	"Enter an image reference to pull.":                                                     "请输入要拉取的镜像引用。",
	"Memory limit must be a positive integer in MiB.":                                       "内存限制必须是正整数（单位 MiB）。",
	"Start the container to browse its files.":                                              "启动容器后才能浏览其文件。",
	"Start the container to inspect its running processes.":                                 "启动容器后才能查看其运行中的进程。",
	"Could not list %s (exit code %d).":                                                     "无法列出 %s（退出码 %d）。",
	"Starting":                                                                              "启动中",
	"Stopping":                                                                              "停止中",
	"Restarting":                                                                            "重启中",
	"Pausing":                                                                               "暂停中",
	"Resuming":                                                                              "恢复中",
	"Removing":                                                                              "删除中",
	"The log stream failed: %s":                                                             "日志流失败：%s",
	"Could not open save dialog: %s":                                                        "无法打开保存对话框：%s",
	"Could not open file dialog: %s":                                                        "无法打开文件选择对话框：%s",
	"Could not open %s: %s":                                                                 "无法打开 %s：%s",
	"Could not download %s: %s":                                                             "无法下载 %s：%s",
	"Could not save %s: %s":                                                                 "无法保存 %s：%s",
	"Downloaded %s (%s) to %s.":                                                             "已下载 %s（%s）到 %s。",
	"Could not export image: %s":                                                            "无法导出镜像：%s",
	"Could not save image archive: %s":                                                      "无法保存镜像归档：%s",
	"Saved %s (%s) to %s.":                                                                  "已保存 %s（%s）到 %s。",
	"Could not open archive: %s":                                                            "无法打开归档文件：%s",
	"Could not load image archive: %s":                                                      "无法导入镜像归档：%s",
	"Loaded image archive.":                                                                 "已导入镜像归档。",
	"Could not save logs: %s":                                                               "无法保存日志：%s",
	"Exported %s to %s.":                                                                    "已导出 %s 到 %s。",
	"Could not read %s: %s":                                                                 "无法读取 %s：%s",
	"Could not prepare upload archive: %s":                                                  "无法准备上传归档：%s",
	"Could not upload %s: %s":                                                               "无法上传 %s：%s",
	"Uploaded %s to %s.":                                                                    "已上传 %s 到 %s。",
	"Could not expand %s: %s":                                                               "无法展开 %s：%s",
	"Could not remove network %s: %s":                                                       "无法删除网络 %s：%s",
	"Removed network %s.":                                                                   "已删除网络 %s。",
	"Could not prune networks: %s":                                                          "无法清理网络：%s",
	"No unused networks to prune.":                                                          "没有可清理的未使用网络。",
	"Pruned %s.":                                                                            "已清理 %s。",
	"Created network %s.":                                                                   "已创建网络 %s。",
	"Enter a container name or ID to connect.":                                              "请输入要连接的容器名称或 ID。",
	"Could not connect %s: %s":                                                              "无法连接 %s：%s",
	"Connected %s to network.":                                                              "已将 %s 连接到网络。",
	"Could not disconnect %s: %s":                                                           "无法断开 %s：%s",
	"Disconnected %s from network.":                                                         "已将 %s 从网络断开。",
	"Could not remove image %s: %s":                                                         "无法删除镜像 %s：%s",
	"Removed image %s.":                                                                     "已删除镜像 %s。",
	"Could not prune images: %s":                                                            "无法清理镜像：%s",
	"No unused images to prune.":                                                            "没有可清理的未使用镜像。",
	"Pruned %s, reclaimed %s.":                                                              "已清理 %s，回收 %s。",
	"Tagged %s as %s.":                                                                      "已将 %s 标记为 %s。",
	"Pulled %s (%s).":                                                                       "已拉取 %s（%s）。",
	"Pulled %s.":                                                                            "已拉取 %s。",
	"Could not prune containers: %s":                                                        "无法清理容器：%s",
	"Renamed container to %s.":                                                              "已将容器重命名为 %s。",
	"Committed image %s (%s).":                                                              "已提交镜像 %s（%s）。",
	"Updated container limits.":                                                             "已更新容器资源限制。",
	"Could not prune build cache: %s":                                                       "无法清理构建缓存：%s",
	"No unused build cache to prune.":                                                       "没有可清理的未使用构建缓存。",
	"Could not remove volume %s: %s":                                                        "无法删除存储卷 %s：%s",
	"Removed volume %s.":                                                                    "已删除存储卷 %s。",
	"Could not prune volumes: %s":                                                           "无法清理存储卷：%s",
	"No unused volumes to prune.":                                                           "没有可清理的未使用存储卷。",
	"Created volume %s.":                                                                    "已创建存储卷 %s。",
	"Could not reclaim storage: %s":                                                         "无法回收存储空间：%s",
	"Nothing unused to reclaim.":                                                            "没有可回收的未使用空间。",
	"Created container %s.":                                                                 "已创建容器 %s。",

	"List filters and selections do not limit cleanup.": "清理范围不受列表筛选或勾选结果限制。",
	"No logs to export.":         "没有可导出的日志。",
	"Export container logs":      "导出容器日志",
	"Remove container %q?":       "删除容器 %q？",
	"Remove image %q?":           "删除镜像 %q？",
	"Remove volume %q?":          "删除存储卷 %q？",
	"Remove network %q?":         "删除网络 %q？",
	"Remove Compose project %q?": "删除 Compose 项目 %q？",
	"Remove %s?":                 "删除 %s？",
	"This stops and permanently deletes all %s in this project. Volumes are kept.": "将停止并永久删除该项目中的全部 %s，保留存储卷。",
	"Copy matching lines":                                     "复制筛选后的日志",
	"Export matching lines":                                   "导出筛选后的日志",
	"Filter events":                                           "筛选事件",
	"No events match the filter.":                             "没有符合筛选条件的事件。",
	"The volume no longer exists.":                            "该存储卷已不存在。",
	"Theme: Light (click for Dark)":                           "浅色主题，点击切换到深色",
	"Theme: Dark (click for System)":                          "深色主题，点击跟随系统",
	"Theme: System (click for Light)":                         "跟随系统，点击切换到浅色",
	"Choose an image to create your first container.":         "选择镜像，创建并运行第一个容器。",
	"Browse images":                                           "浏览镜像",
	"Pull an image or load a local archive.":                  "拉取镜像或载入本地归档文件。",
	"BuildKit layers and image build steps will appear here.": "这里会显示 BuildKit 缓存层和镜像构建步骤。",
	// Navigation & sidebar
	"Containers":          "容器",
	"Compose":             "Compose",
	"Images":              "镜像",
	"Volumes":             "存储卷",
	"Builds":              "构建缓存",
	"Networks":            "网络",
	"Events":              "事件",
	"Update %s available": "可更新至 %s",
	"System":              "系统",
	"Storage":             "存储",
	"Quick Jump":          "快速跳转",
	"Views":               "视图",
	"Light":               "浅色",
	"Dark":                "深色",
	"Auto":                "跟随系统",
	"Toggle theme":        "切换主题",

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
	"Refresh":                   "刷新",
	"Prune":                     "清理",
	"Back":                      "返回",
	"Dismiss":                   "关闭",
	"Close":                     "关闭",
	"Retry":                     "重试",
	"Cancel":                    "取消",
	"Remove":                    "删除",
	"Start":                     "启动",
	"Stop":                      "停止",
	"Restart":                   "重启",
	"Pause":                     "暂停",
	"Unpause":                   "恢复",
	"Resume":                    "继续",
	"Rename":                    "重命名",
	"Commit":                    "提交镜像",
	"Limits":                    "资源限制",
	"Clone":                     "克隆",
	"Create":                    "创建",
	"Save":                      "保存",
	"Apply":                     "应用",
	"Connect":                   "连接",
	"Disconnect":                "断开",
	"Clear":                     "清空",
	"Clear filter":              "清除筛选",
	"Export":                    "导出",
	"Copy":                      "复制",
	"Copy ID":                   "复制 ID",
	"Copy JSON":                 "复制 JSON",
	"Copy name":                 "复制名称",
	"Expand":                    "展开",
	"Collapse":                  "折叠",
	"Copy path":                 "复制路径",
	"Copy step":                 "复制步骤",
	"Copy docker run":           "复制 docker run",
	"Copy exec":                 "复制 exec",
	"Raw JSON":                  "原始 JSON",
	"Summary":                   "摘要视图",
	"Details":                   "详情",
	"Search":                    "搜索",
	"Upload":                    "上传",
	"Download":                  "下载",
	"Root":                      "根目录",
	"Up":                        "上一级",
	"Select all":                "全选",
	"Deselect all":              "取消全选",
	"Start selected":            "启动选中",
	"Stop selected":             "停止选中",
	"Restart selected":          "重启选中",
	"Remove selected":           "删除选中",
	"Run":                       "运行",
	"Run container":             "运行容器",
	"Create container":          "创建容器",
	"Create volume":             "创建存储卷",
	"Create network":            "创建网络",
	"Reclaim space":             "回收空间",
	"Reclaim":                   "回收",
	"Load .tar":                 "导入 .tar",
	"Save .tar":                 "导出 .tar",
	"Tag":                       "标签",
	"Add tag":                   "添加标签",
	"Inspect %s":                "查看 %s 详情",
	"Select %s":                 "选择 %s",
	"Open %s":                   "打开 %s",
	"Open %s: details and logs": "查看 %s 的详情和日志",
	"The daemon did not report a size for this volume": "Docker 未返回该存储卷的大小",
	" · %s reclaimable":                                " · 可回收 %s",
	"· %s known":                                       "· 已知大小 %s",
	"Clear selection":                                  "取消选择",
	"Pull":                                             "拉取",
	"Pull image":                                       "拉取镜像",
	"Enter an image name to pull it, or search Docker Hub by keyword.": "输入镜像名称直接拉取，或输入关键词搜索 Docker Hub。",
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
	"removing":   "删除中",
	"Show ports": "查看端口",
	"healthy":    "健康",
	"unhealthy":  "异常",
	"starting":   "启动中",
	"Added":      "新增",
	"Modified":   "修改",
	"Deleted":    "删除",

	// Filter placeholders
	"Filter containers": "筛选容器",
	"Filter images":     "筛选镜像",
	"Filter volumes":    "筛选存储卷",
	"Filter networks":   "筛选网络",
	"Filter compose":    "筛选 Compose",
	"Hide Compose":      "隐藏 Compose",
	"Filter builds":     "筛选构建缓存",
	"Stream":            "输出流",
	"Level":             "级别",
	"Lines":             "行数",
	"Log options":       "日志选项",
	"Copied":            "已复制",
	"Filter logs":       "筛选日志",
	"Filter stack logs": "筛选项目日志",
	"Filter files":      "筛选文件",

	// Table columns
	"Name":                      "名称",
	"Image":                     "镜像",
	"State":                     "状态",
	"Status":                    "状态",
	"Ports":                     "端口",
	"Actions":                   "操作",
	"Repository":                "仓库",
	"Size":                      "大小",
	"Created":                   "创建时间",
	"Driver":                    "驱动",
	"Scope":                     "作用域",
	"Subnet":                    "子网",
	"Step / Description":        "步骤 / 描述",
	"Type":                      "类型",
	"Used":                      "复用",
	"Resource":                  "资源",
	"Total":                     "总数",
	"Active count":              "活跃",
	"Reclaimable":               "可回收",
	"Date Modified":             "修改时间",
	"Kind":                      "类型",
	"Folder":                    "文件夹",
	"File":                      "文件",
	"Symlink":                   "符号链接",
	"Change":                    "变更",
	"Path":                      "路径",
	"Host Port":                 "主机端口",
	"Container Port":            "容器端口",
	"Protocol":                  "协议",
	"Service":                   "服务",
	"Services":                  "服务",
	"Project":                   "项目",
	"Config files":              "配置文件",
	"Compose sections":          "Compose 标签页",
	"Compose services":          "Compose 服务",
	"Open folder":               "打开目录",
	"Compose project not found": "未找到该 Compose 项目",
	"This Compose project has no containers on this daemon.": "当前守护进程上没有该 Compose 项目的容器。",
	"Start this service to open an interactive shell.":       "启动该服务容器以打开交互式终端。",
	"No services available in this Compose project.":         "该 Compose 项目下暂无可用服务。",

	// Detail tabs & sections
	"Overview":              "概览",
	"Logs":                  "日志",
	"Stats":                 "监控",
	"Shell":                 "终端",
	"Files":                 "文件",
	"Processes":             "进程",
	"Changes":               "变更",
	"Layers":                "镜像层",
	"Inspect":               "详情概览",
	"Port Forwards":         "端口转发",
	"Domain":                "域名",
	"Environment variables": "环境变量",
	"Environment":           "环境变量",
	"Mounts":                "挂载",
	"Labels":                "标签",
	"Entrypoint":            "入口点",
	"Command":               "命令",
	"Working dir":           "工作目录",
	"Uptime":                "运行时间",
	"Exit code":             "退出码",
	"Restarts":              "重启次数",
	"Read-only":             "只读",
	"Read-write":            "读写",
	"Start the container to monitor its resource usage.": "启动容器以查看实时资源监控。",
	"Health":                             "健康状态",
	"Health log":                         "健康日志",
	"User":                               "用户",
	"Platform":                           "平台",
	"Tags":                               "标签",
	"Exposed":                            "暴露端口",
	"Used by":                            "关联容器",
	"Image details":                      "镜像详情",
	"Volume details":                     "存储卷详情",
	"Mode":                               "权限",
	"Network details":                    "网络详情",
	"Mountpoint":                         "挂载点",
	"Gateway":                            "网关",
	"IP Range":                           "IP 范围",
	"Internal":                           "仅内部",
	"Attachable":                         "可附加",
	"Options":                            "选项",
	"Connected containers":               "已连接容器",
	"Added in this image":                "此镜像中添加",
	"added in this image":                "此镜像中添加",
	"From base image":                    "来自基础镜像",
	"How it runs":                        "运行方式",
	"Image settings":                     "镜像的设置",
	"Config":                             "设置",
	"layers":                             "层",
	"Disk usage":                         "磁盘占用",
	"Daemon name":                        "守护进程名称",
	"Daemon ID":                          "守护进程 ID",
	"Host environment":                   "宿主环境",
	"OS version":                         "系统版本",
	"System time":                        "系统时间",
	"Docker details":                     "Docker 详细信息",
	"Daemon details":                     "守护进程详情",
	"Docker storage":                     "Docker 存储",
	"Storage driver":                     "存储驱动",
	"Docker root directory":              "Docker 根目录",
	"Container runtime":                  "容器运行时",
	"Default runtime":                    "默认运行时",
	"Available runtimes":                 "可用运行时",
	"Cgroup driver":                      "Cgroup 驱动",
	"Cgroup version":                     "Cgroup 版本",
	"Logging driver":                     "日志驱动",
	"Init binary":                        "Init 程序",
	"Containerd version":                 "Containerd 版本",
	"runc version":                       "runc 版本",
	"Container isolation":                "容器隔离",
	"Live restore":                       "实时恢复",
	"Debug mode":                         "调试模式",
	"Experimental features":              "实验功能",
	"Enabled":                            "已启用",
	"Disabled":                           "已禁用",
	"Docker plugins":                     "Docker 插件",
	"Volume plugins":                     "存储卷插件",
	"Network plugins":                    "网络插件",
	"Logging plugins":                    "日志插件",
	"Authorization plugins":              "授权插件",
	"Network and security":               "网络和安全",
	"Swarm state":                        "Swarm 状态",
	"Default address pools":              "默认地址池",
	"Security options":                   "安全选项",
	"Daemon warnings":                    "守护进程警告",
	"inactive":                           "未启用",
	"active":                             "已启用",
	"pending":                            "等待中",
	"locked":                             "已锁定",
	"error":                              "错误",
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
	"Volume mounts (optional)":                        "存储卷挂载（可选）",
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
	"No volume mounts added.":                         "暂未添加存储卷挂载。",
	"Leave empty for a generated name":                "留空则自动生成名称",
	"Leave empty for generated name":                  "留空则自动生成名称",
	"Arguments for entrypoint":                        "传递给入口点的参数",
	"e.g. alpine:latest or pick Local / Hub":          "如 alpine:latest，或选择本地/搜索 Hub",
	"Search Docker Hub (e.g. nginx, postgres)":        "搜索 Docker Hub（如 nginx、postgres）",
	"Host port (e.g. 8080)":                           "主机端口（如 8080）",
	"Container port (e.g. 80)":                        "容器端口（如 80）",
	"Host path or volume name":                        "宿主机路径或存储卷名称",
	"Container path (e.g. /data)":                     "容器路径（如 /data）",
	"Image to pull, e.g. alpine:latest":               "输入镜像名称，如 alpine:latest",
	"Container name or ID to connect":                 "输入要连接的容器名称或 ID",
	"Container name":                                  "容器名称",
	"Snapshot message":                                "快照备注",
	"Choose host folder":                              "选择宿主机目录",
	"Choose host folder to mount":                     "选择要挂载的宿主机目录",
	"Download file":                                   "保存文件",
	"Download file from container":                    "从容器下载文件",
	"Save image archive":                              "保存镜像归档",
	"Load image archive (.tar)":                       "导入镜像归档（.tar）",
	"Upload file to %s":                               "上传文件到 %s",
	"Browse folder":                                   "选择目录",
	"Rename container":                                "重命名容器",
	"New name":                                        "新名称",
	"Commit container to image":                       "提交容器为镜像",
	"Image reference":                                 "镜像名称",
	"Comment (optional)":                              "备注（可选）",
	"Update container limits":                         "修改容器资源限制",
	"Memory limit in MiB (optional)":                  "内存限制（MiB，可选）",
	"CPU limit (optional)":                            "CPU 限制（可选）",
	"Volume name (optional)":                          "存储卷名称（可选）",
	"Network name":                                    "网络名称",
	"Internal (restrict external access)":             "内部网络（禁止外部访问）",
	"Tag image":                                       "给镜像打标签",
	"Target repository:tag":                           "目标 仓库:标签",
	"Mount":                                           "挂载路径",
	"Enter an image reference above and choose Pull.": "点击右上角“拉取镜像”拉取或搜索镜像。",
	"There are no volumes on this Docker daemon.":     "当前 Docker 守护进程暂无存储卷。",
	"There are no networks on this Docker daemon.":    "当前 Docker 守护进程暂无网络。",
	"No running container for this image":             "暂无运行此镜像的容器",
	"Start a container using this image to browse its live filesystem.":         "启动一个使用此镜像的容器以浏览实时文件系统。",
	"Cannot browse volume files":                                                "无法浏览存储卷文件",
	"Start a container mounting this volume to inspect and download its files.": "启动一个挂载此存储卷的容器以查看和下载文件。",
	"No layer history": "暂无镜像层历史",
	"The daemon did not report history for this image.":      "守护进程未返回该镜像的历史记录。",
	"Waiting for the container details before loading logs…": "等待加载容器详情后再获取日志…",
	"Retry logs":   "重试日志",
	"Retry files":  "重试文件",
	"(empty file)": "（空文件）",

	// Quick Jump categories & actions
	"Container":                          "容器",
	"Volume":                             "存储卷",
	"Action":                             "操作",
	"Navigate":                           "导航",
	"Go to Containers":                   "前往容器",
	"Go to Compose":                      "前往 Compose",
	"Go to Images":                       "前往镜像",
	"Go to Volumes":                      "前往存储卷",
	"Go to Builds":                       "前往构建缓存",
	"Go to Networks":                     "前往网络",
	"Go to Events":                       "前往事件",
	"Go to System":                       "前往系统",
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
	"Search containers, logs, shells, images, volumes, commands…": "搜索容器、日志、终端、镜像、存储卷或命令…",

	// Loading / empty states
	"No containers":                  "暂无容器",
	"No Compose projects":            "暂无 Compose 项目",
	"No images":                      "暂无镜像",
	"No volumes":                     "暂无存储卷",
	"No build cache records":         "暂无构建缓存记录",
	"No networks":                    "暂无网络",
	"No events yet":                  "暂无事件",
	"No logs to show.":               "暂无日志。",
	"No log output yet.":             "暂无日志输出。",
	"No running processes reported.": "暂无运行中进程。",
	"No filesystem changes in this container's writable layer.": "容器可写层暂无文件系统变更。",
	"No containers currently use this image.":                   "当前没有容器使用此镜像。",
	"No loaded containers mount this volume.":                   "当前没有容器挂载此存储卷。",
	"No containers are connected to this network.":              "当前没有容器连接到此网络。",
	"Select a file to preview its contents.":                    "选择左侧文件以预览内容。",
	"This directory is empty.":                                  "此目录为空。",
	"Loading containers…":                                       "正在加载容器…",
	"Loading Compose projects…":                                 "正在加载 Compose 项目…",
	"Loading images…":                                           "正在加载镜像…",
	"Loading volumes…":                                          "正在加载存储卷…",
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
	"Removing selected volumes…":                                "正在删除选中存储卷…",
	"Removing selected networks…":                               "正在删除选中网络…",
	"No containers match the filter.":                           "没有符合筛选条件的容器。",
	"No Compose projects match the filter.":                     "没有符合筛选条件的 Compose 项目。",
	"No images match the filter.":                               "没有符合筛选条件的镜像。",
	"No volumes match the filter.":                              "没有符合筛选条件的存储卷。",
	"No build records match the filter.":                        "没有符合筛选条件的构建缓存。",
	"No networks match the filter.":                             "没有符合筛选条件的网络。",
	"No files match the filter.":                                "没有符合筛选条件的文件。",
	"Could not load containers":                                 "无法加载容器",
	"Could not load Compose projects":                           "无法加载 Compose 项目",
	"Could not load images":                                     "无法加载镜像",
	"Could not load volumes":                                    "无法加载存储卷",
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
	"Volumes have not been loaded yet.":                                      "尚未加载存储卷列表。",
	"Build cache has not been loaded yet.":                                   "尚未加载构建缓存。",
	"Networks have not been loaded yet.":                                     "尚未加载网络列表。",
	"Events have not been loaded yet.":                                       "尚未加载事件流。",
	"Storage usage has not been loaded yet.":                                 "尚未加载存储占用。",

	// Confirmation dialogs
	"Prune stopped containers?": "清理已停止的容器？",
	"Removes all stopped containers. Running containers and volumes are kept. This cannot be undone.": "将永久删除所有已停止的容器。运行中的容器和存储卷会保留，此操作无法撤销。",
	"This stops the container if it is running and permanently deletes it. Its volumes are kept.":     "如果容器正在运行，将先停止并永久删除它，挂载的存储卷会保留。",
	"Selected containers will be stopped if running and permanently deleted. Volumes are kept.":       "选中的容器（如正在运行会先停止）将被永久删除，存储卷会保留。",
	"Prune unused images?": "清理未使用的镜像？",
	"Removes dangling images that no container uses. This cannot be undone.":                      "将删除所有未被容器使用的悬空镜像，此操作无法撤销。",
	"Selected images will be untagged and deleted unless used by a container.":                    "选中的镜像将被取消标签并删除（正被容器使用的除外）。",
	"The image is untagged and its layers are deleted unless another tag or container uses them.": "该镜像将被取消标签，除非有其他标签或容器引用，否则其镜像层将被删除。",
	"Prune unused volumes?": "清理未使用的存储卷？",
	"Permanently deletes all local volumes not used by any container. This cannot be undone.":                     "将永久删除所有未被容器使用的本地存储卷，此操作无法撤销。",
	"This permanently deletes the selected volumes and their data. Volumes in use cannot be removed.":             "将永久删除选中的存储卷及其数据，正在使用中的存储卷无法删除。",
	"This permanently deletes the volume and the data it holds. Volumes in use by a container cannot be removed.": "将永久删除该存储卷及其保存的数据，正在被容器使用的存储卷无法删除。",
	"Prune Docker build cache?": "清理 Docker 构建缓存？",
	"Removes unused build cache records to reclaim disk space. Existing images and containers are kept.": "将删除未使用的构建缓存以回收磁盘空间，现有镜像和容器会保留。",
	"Prune unused networks?": "清理未使用的网络？",
	"Removes all custom networks not used by any container. Predefined networks are kept.":  "将删除所有未被容器使用的自定义网络，系统预置网络会保留。",
	"Selected custom networks will be deleted. Predefined networks are never removed.":      "选中的自定义网络将被删除，系统预置网络不会被删除。",
	"This deletes the network. Networks with active container endpoints cannot be removed.": "将删除此网络，仍有容器连接的网络无法删除。",
	"Reclaim unused Docker storage?": "回收未使用的 Docker 存储空间？",
	"Prunes unused build cache, stopped containers, dangling images, and unused networks. Volumes are kept.": "将清理未使用的构建缓存、已停止容器、悬空镜像和未使用网络，存储卷会保留。",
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

// trf translates a format string and applies its arguments.
func trf(lang, key string, args ...any) string {
	return fmt.Sprintf(tr(lang, key), args...)
}

// trf translates a format string in the app's current language.
func (a *App) trf(key string, args ...any) string {
	return trf(a.lang.Peek(), key, args...)
}

// trPreviewNote translates a file-preview placeholder note into lang.
func trPreviewNote(lang, note string) string {
	if lang != langZH {
		return note
	}
	switch {
	case note == "File archive contained no readable file.":
		return "归档中没有可预览的文件。"
	case note == "Selected path is a directory.":
		return "所选路径是一个目录。"
	case strings.HasPrefix(note, "Symlink to "):
		return "符号链接指向 " + strings.TrimPrefix(note, "Symlink to ")
	case strings.HasPrefix(note, "Binary file (") && strings.HasSuffix(note, ") cannot be previewed as text."):
		size := strings.TrimSuffix(strings.TrimPrefix(note, "Binary file ("), ") cannot be previewed as text.")
		return "二进制文件（" + size + "）无法以文本形式预览。"
	case strings.HasPrefix(note, "File is too large to preview (") && strings.HasSuffix(note, ")."):
		inner := strings.TrimSuffix(strings.TrimPrefix(note, "File is too large to preview ("), ").")
		if size, limit, ok := strings.Cut(inner, "; limit "); ok {
			return "文件过大，无法预览（" + size + "；上限 " + limit + "）。"
		}
		if limit, ok := strings.CutPrefix(inner, "limit "); ok {
			return "文件过大，无法预览（上限 " + limit + "）。"
		}
	}
	return note
}

// trPreviewError translates preview read errors produced by readTarFilePreview.
func trPreviewError(lang, msg string) string {
	if lang != langZH {
		return msg
	}
	if rest, ok := strings.CutPrefix(msg, "could not read file archive: "); ok {
		return "无法读取文件归档：" + rest
	}
	if rest, ok := strings.CutPrefix(msg, "could not read file contents: "); ok {
		return "无法读取文件内容：" + rest
	}
	return tr(lang, msg)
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
