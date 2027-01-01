package app

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

// formatBytes renders a byte count with binary multiples, as "1.5 MB".
// Negative values, which the Docker API uses for "not available", render
// as an em dash.
func formatBytes(n int64) string {
	if n < 0 {
		return "—"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "kMGTPE"[exp])
}

// formatDuration renders a Go duration in the compact form Docker uses for
// container uptime, as "2h 5m" or "12s".
func formatDuration(d time.Duration) string {
	if d < 0 {
		return "0s"
	}
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	hours := int(d / time.Hour)
	d -= time.Duration(hours) * time.Hour
	mins := int(d / time.Minute)
	secs := int((d - time.Duration(mins)*time.Minute) / time.Second)
	var b strings.Builder
	if days > 0 {
		fmt.Fprintf(&b, "%dd ", days)
	}
	if hours > 0 || days > 0 {
		fmt.Fprintf(&b, "%dh ", hours)
	}
	if mins > 0 || hours > 0 || days > 0 {
		fmt.Fprintf(&b, "%dm ", mins)
	}
	if secs > 0 || b.Len() == 0 {
		fmt.Fprintf(&b, "%ds", secs)
	}
	return strings.TrimSpace(b.String())
}

// formatUptime renders a running container's uptime from State.StartedAt, as
// "2h 5m", or an em dash when the container is not running or the start time
// is missing or unparsable.
func formatUptime(st *container.State, now time.Time) string {
	if st == nil || !st.Running {
		return "—"
	}
	started, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(st.StartedAt))
	if err != nil {
		return "—"
	}
	return formatDuration(now.Sub(started))
}

// formatTimeRFC3339 renders an RFC 3339 timestamp from the daemon in UTC,
// or returns it unchanged when it cannot be parsed.
func formatTimeRFC3339(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "—"
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return formatTime(t)
}

// formatUnix renders a Unix timestamp in seconds in UTC.
func formatUnix(sec int64) string {
	if sec <= 0 {
		return "—"
	}
	return formatTime(time.Unix(sec, 0))
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}

// formatPorts renders a container's published ports, as "8080->80/tcp".
// It lists at most two mappings and counts the rest.
func formatPorts(ports []container.PortSummary) string {
	parts := make([]string, 0, len(ports))
	seen := make(map[string]bool, len(ports))
	for _, p := range ports {
		part := formatPort(p)
		if !seen[part] {
			seen[part] = true
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return "—"
	}
	if len(parts) > 2 {
		return strings.Join(parts[:2], ", ") + fmt.Sprintf(" +%d", len(parts)-2)
	}
	return strings.Join(parts, ", ")
}

func formatPort(p container.PortSummary) string {
	proto := p.Type
	if proto == "" {
		proto = "tcp"
	}
	private := fmt.Sprintf("%d/%s", p.PrivatePort, proto)
	if p.PublicPort == 0 {
		return private
	}
	host := fmt.Sprint(p.PublicPort)
	if p.IP.IsValid() && !p.IP.IsUnspecified() {
		host = net.JoinHostPort(p.IP.String(), host)
	}
	return host + "->" + private
}

var dockerStatusDuration = strings.NewReplacer(
	"Less than a second", "不到 1 秒",
	"About a minute", "约 1 分钟",
	"About an hour", "约 1 小时",
	"About a day", "约 1 天",
	"About a week", "约 1 周",
	"About a month", "约 1 个月",
	"About a year", "约 1 年",
	" seconds", " 秒", " second", " 秒",
	" minutes", " 分钟", " minute", " 分钟",
	" hours", " 小时", " hour", " 小时",
	" days", " 天", " day", " 天",
	" weeks", " 周", " week", " 周",
	" months", " 个月", " month", " 个月",
	" years", " 年", " year", " 年",
	" ago", "前",
	"(health: starting)", "（健康检查启动中）",
	"(healthy)", "（健康）",
	"(unhealthy)", "（异常）",
	"(Paused)", "（已暂停）",
)

func localizedContainerStatus(lang string, ct container.Summary) string {
	if lang != langZH {
		return ct.Status
	}
	for _, prefix := range []struct{ english, chinese string }{
		{"Up", "已运行"},
		{"Exited", "已退出"},
		{"Restarting", "重启中"},
	} {
		if ct.Status == prefix.english || strings.HasPrefix(ct.Status, prefix.english+" ") {
			return prefix.chinese + dockerStatusDuration.Replace(strings.TrimPrefix(ct.Status, prefix.english))
		}
	}
	return tr(lang, string(ct.State))
}

// formatInspectPorts renders the port bindings of an inspect response,
// sorted for a stable display.
func formatInspectPorts(ns *container.NetworkSettings) string {
	if ns == nil || len(ns.Ports) == 0 {
		return "—"
	}
	keys := make([]network.Port, 0, len(ns.Ports))
	for p := range ns.Ports {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
	var parts []string
	seen := make(map[string]bool)
	add := func(s string) {
		if seen[s] {
			return
		}
		seen[s] = true
		parts = append(parts, s)
	}
	for _, p := range keys {
		bindings := ns.Ports[p]
		if len(bindings) == 0 {
			add(p.String())
			continue
		}
		for _, b := range bindings {
			if b.HostPort == "" {
				add(p.String())
				continue
			}
			host := b.HostPort
			if b.HostIP.IsValid() && !b.HostIP.IsUnspecified() {
				host = b.HostIP.String() + ":" + host
			}
			add(host + "->" + p.String())
		}
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, ", ")
}

// formatMounts renders each mount as "type source → destination".
func formatMounts(mounts []container.MountPoint) []string {
	out := make([]string, 0, len(mounts))
	for _, m := range mounts {
		src := m.Source
		if m.Name != "" {
			src = m.Name
		}
		typ := string(m.Type)
		line := ""
		switch {
		case typ != "" && src != "":
			line = fmt.Sprintf("%s %s → %s", typ, src, m.Destination)
		case src != "":
			line = fmt.Sprintf("%s → %s", src, m.Destination)
		default:
			line = m.Destination
		}
		out = append(out, line)
	}
	return out
}

// socketPath returns the filesystem path of a unix:// endpoint, or host
// itself for other endpoints (tcp://..., npipe://...).
func socketPath(host string) string {
	if rest, ok := strings.CutPrefix(host, "unix://"); ok {
		return rest
	}
	return host
}

// plural formats "1 container" / "2 containers".
func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// shortImageID returns the first 12 hex characters of an image ID, without
// the "sha256:" prefix.
func shortImageID(id string) string {
	return shortID(strings.TrimPrefix(id, "sha256:"))
}

// imageRef renders repository and tag as "repo:tag".
func imageRef(repo, tag string) string {
	if tag == "" || tag == "<none>" {
		return repo
	}
	return repo + ":" + tag
}
