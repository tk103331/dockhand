package app

const (
	langEN = "en"
	langZH = "zh"
)

var zhStrings = map[string]string{
	"Containers":              "容器",
	"Compose":                 "Compose 项目",
	"Images":                  "镜像",
	"Volumes":                 "卷",
	"Networks":                "网络",
	"Events":                  "事件",
	"Storage":                 "存储与系统",
	"Refresh":                 "刷新",
	"Prune":                   "清理",
	"Run container":           "运行容器",
	"Create volume":           "创建卷",
	"Create network":          "创建网络",
	"Reclaim space":           "回收空间",
	"Load .tar":               "导入 .tar",
	"Auto-refresh":            "自动刷新",
	"Connected":               "已连接",
	"Connecting…":             "正在连接…",
	"Daemon unreachable":      "守护进程不可达",
	"Back":                    "返回",
	"Dismiss":                 "关闭",
	"Retry":                   "重试",
	"Cancel":                  "取消",
	"Remove":                  "删除",
	"Start":                   "启动",
	"Stop":                    "停止",
	"Restart":                 "重启",
	"Pause":                   "暂停",
	"Unpause":                 "恢复",
	"Rename":                  "重命名",
	"Commit":                  "提交为镜像",
	"Limits":                  "资源限制",
	"Pull":                    "拉取",
	"Search Hub":              "搜索 Hub",
	"Cancel pull":             "取消拉取",
	"Run":                     "运行",
	"Tag":                     "打标签",
	"Save .tar":               "导出 .tar",
	"Overview":                "概览",
	"Logs":                    "日志",
	"Stats":                   "监控",
	"Shell":                   "终端",
	"Files":                   "文件",
	"Processes":               "进程",
	"Changes":                 "变更",
	"Disk usage":              "磁盘占用",
	"Docker daemon":           "Docker 守护进程",
	"Switch Docker daemon":    "切换 Docker 守护进程",
	"Update container limits": "修改容器资源限制",
	"Filter containers":       "筛选容器",
	"Filter images":           "筛选镜像",
	"Filter volumes":          "筛选卷",
	"Filter networks":         "筛选网络",
	"Filter compose":          "筛选 Compose",
	"Clear":                   "清空",
	"Export":                  "导出",
	"Upload":                  "上传",
	"Download":                "下载",
	"Connect":                 "连接",
	"Disconnect":              "断开",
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
}
