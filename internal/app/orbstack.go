package app

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

const (
	labelOrbStackDomains  = "dev.orbstack.domains"
	labelOrbStackHTTPPort = "dev.orbstack.http-port"
)

// isOrbStackHost reports whether the connected Docker engine is OrbStack.
func isOrbStackHost(host, daemonOS string) bool {
	h := strings.ToLower(host)
	osStr := strings.ToLower(daemonOS)
	return strings.Contains(h, "orbstack") || strings.Contains(osStr, "orbstack")
}

// friendlyDaemonName returns a short, human-friendly label for well-known
// Docker engines (e.g. "OrbStack", "Docker Desktop", "Colima", "Kiri").
func friendlyDaemonName(host, daemonOS string) string {
	h := strings.ToLower(host)
	osStr := strings.ToLower(daemonOS)
	switch {
	case strings.Contains(h, "orbstack") || strings.Contains(osStr, "orbstack"):
		return "OrbStack"
	case strings.Contains(h, ".kiri") || strings.Contains(h, "/kiri") || strings.Contains(h, "pipe/kiri") || strings.Contains(osStr, "kiri"):
		return "Kiri"
	case strings.Contains(h, ".colima"):
		return "Colima"
	case strings.Contains(h, ".rd/"):
		return "Rancher Desktop"
	case strings.Contains(h, ".docker/run") || strings.Contains(osStr, "docker desktop"):
		return "Docker Desktop"
	case strings.HasPrefix(h, "tcp://") || strings.HasPrefix(h, "ssh://"):
		return "Remote Docker"
	default:
		return ""
	}
}

// orbStackDomains returns the OrbStack domain names for a container:
// custom domains declared in dev.orbstack.domains (on any daemon), plus
// OrbStack's automatic <service>.<project>.orb.local / <container>.orb.local
// domains when connected to an OrbStack daemon.
func orbStackDomains(host, daemonOS, name string, labels map[string]string) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(dom string) {
		dom = strings.TrimSpace(dom)
		dom = strings.TrimPrefix(dom, "https://")
		dom = strings.TrimPrefix(dom, "http://")
		dom = strings.TrimSuffix(dom, "/")
		if dom == "" || seen[dom] {
			return
		}
		seen[dom] = true
		out = append(out, dom)
	}

	if labels != nil {
		if raw := strings.TrimSpace(labels[labelOrbStackDomains]); raw != "" {
			for _, part := range strings.Split(raw, ",") {
				add(part)
			}
		}
	}

	if isOrbStackHost(host, daemonOS) {
		if labels != nil {
			proj := sanitizeDNSLabel(labels[labelComposeProject])
			svc := sanitizeDNSLabel(labels[labelComposeService])
			if proj != "" && svc != "" {
				add(svc + "." + proj + ".orb.local")
			}
		}
		if clean := sanitizeDNSLabel(strings.TrimPrefix(name, "/")); clean != "" {
			add(clean + ".orb.local")
		}
	}
	return out
}

func sanitizeDNSLabel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-':
			b.WriteRune(r)
		case r == '_' || r == '.' || r == ' ':
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// orbStackDomainURL returns the clickable URL for an OrbStack domain.
func orbStackDomainURL(domain string) string {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return ""
	}
	if strings.HasPrefix(domain, "http://") || strings.HasPrefix(domain, "https://") {
		return domain
	}
	if strings.HasSuffix(domain, ".orb.local") {
		return "https://" + domain
	}
	return "http://" + domain
}

// primaryContainerIP returns the first valid IP address assigned to a
// container across its attached Docker networks.
func primaryContainerIP(ns *container.NetworkSettings) string {
	if ns == nil || len(ns.Networks) == 0 {
		return ""
	}
	names := make([]string, 0, len(ns.Networks))
	for k := range ns.Networks {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		ep := ns.Networks[name]
		if ep == nil {
			continue
		}
		if ep.IPAddress.IsValid() && !ep.IPAddress.IsUnspecified() {
			return ep.IPAddress.String()
		}
	}
	return ""
}

// portForwardRow is one entry in the OrbStack-style Port Forwards table.
type portForwardRow struct {
	HostIP        string
	HostPort      string
	ContainerPort string
	Protocol      string
	URL           string
}

// containerPortForwards extracts structured port forward rows from inspect data.
func containerPortForwards(ns *container.NetworkSettings) []portForwardRow {
	if ns == nil || len(ns.Ports) == 0 {
		return nil
	}
	keys := make([]network.Port, 0, len(ns.Ports))
	for p := range ns.Ports {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })

	var out []portForwardRow
	seen := make(map[string]bool)
	for _, p := range keys {
		proto := strings.ToUpper(string(p.Proto()))
		if proto == "" {
			proto = "TCP"
		}
		cport := fmt.Sprintf("%d", p.Num())
		bindings := ns.Ports[p]
		if len(bindings) == 0 {
			continue
		}
		for _, b := range bindings {
			if b.HostPort == "" {
				continue
			}
			hostIP := ""
			if b.HostIP.IsValid() && !b.HostIP.IsUnspecified() {
				hostIP = b.HostIP.String()
			}
			dedup := hostIP + ":" + b.HostPort + "->" + cport + "/" + proto
			if seen[dedup] {
				continue
			}
			seen[dedup] = true

			u := ""
			if proto == "TCP" {
				h := "localhost"
				if hostIP != "" {
					h = hostIP
				}
				scheme := "http"
				if b.HostPort == "443" || b.HostPort == "8443" {
					scheme = "https"
				}
				u = fmt.Sprintf("%s://%s:%s", scheme, h, b.HostPort)
			}
			out = append(out, portForwardRow{
				HostIP:        hostIP,
				HostPort:      b.HostPort,
				ContainerPort: cport,
				Protocol:      proto,
				URL:           u,
			})
		}
	}
	return out
}

// containerSummaryURL returns the primary clickable URL for a container list
// row: its first published TCP port, or its OrbStack domain when running on OrbStack.
func containerSummaryURL(host, daemonOS string, ct container.Summary) string {
	for _, p := range ct.Ports {
		if target := publishedSummaryPortURL(p); target != "" {
			return target
		}
	}
	if ct.State == container.StateRunning {
		if doms := orbStackDomains(host, daemonOS, containerName(ct), ct.Labels); len(doms) > 0 {
			return orbStackDomainURL(doms[0])
		}
	}
	return ""
}

func publishedSummaryPortURL(p container.PortSummary) string {
	if p.PublicPort == 0 || (p.Type != "" && p.Type != "tcp") {
		return ""
	}
	host := "localhost"
	if p.IP.IsValid() && !p.IP.IsUnspecified() {
		host = p.IP.String()
	}
	scheme := "http"
	if p.PublicPort == 443 || p.PublicPort == 8443 {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(host, strconv.Itoa(int(p.PublicPort)))
}

// containerHealthInfo extracts Docker healthcheck state from container inspect.
func containerHealthInfo(st *container.State) (status string, failingStreak int, lastOutput string) {
	if st == nil || st.Health == nil {
		return "", 0, ""
	}
	status = string(st.Health.Status)
	failingStreak = st.Health.FailingStreak
	if n := len(st.Health.Log); n > 0 {
		lastOutput = strings.TrimSpace(st.Health.Log[n-1].Output)
	}
	return status, failingStreak, lastOutput
}

// shellQuote quotes a CLI argument for display in a copied docker command.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	needs := false
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' || r == '@') {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// buildDockerRunCommand reconstructs an equivalent `docker run` CLI command
// from a container's InspectResponse.
func buildDockerRunCommand(ins container.InspectResponse) string {
	parts := []string{"docker run -d"}
	if name := strings.TrimPrefix(ins.Name, "/"); name != "" {
		parts = append(parts, "--name "+shellQuote(name))
	}
	if ins.HostConfig != nil && ins.HostConfig.RestartPolicy.Name != "" && ins.HostConfig.RestartPolicy.Name != container.RestartPolicyDisabled {
		rp := string(ins.HostConfig.RestartPolicy.Name)
		if ins.HostConfig.RestartPolicy.MaximumRetryCount > 0 {
			rp = fmt.Sprintf("%s:%d", rp, ins.HostConfig.RestartPolicy.MaximumRetryCount)
		}
		parts = append(parts, "--restart "+shellQuote(rp))
	}
	if ins.Config != nil && ins.Config.WorkingDir != "" {
		parts = append(parts, "-w "+shellQuote(ins.Config.WorkingDir))
	}
	for _, pf := range containerPortForwards(ins.NetworkSettings) {
		binding := pf.HostPort + ":" + pf.ContainerPort
		if pf.HostIP != "" {
			binding = pf.HostIP + ":" + binding
		}
		if pf.Protocol != "" && pf.Protocol != "TCP" {
			binding += "/" + strings.ToLower(pf.Protocol)
		}
		parts = append(parts, "-p "+shellQuote(binding))
	}
	for _, m := range ins.Mounts {
		src := m.Source
		if m.Name != "" {
			src = m.Name
		}
		if src == "" || m.Destination == "" {
			continue
		}
		spec := src + ":" + m.Destination
		if !m.RW {
			spec += ":ro"
		}
		parts = append(parts, "-v "+shellQuote(spec))
	}
	if ins.Config != nil {
		envs := append([]string(nil), ins.Config.Env...)
		sort.Strings(envs)
		for _, kv := range envs {
			parts = append(parts, "-e "+shellQuote(kv))
		}
	}
	img := ins.Image
	if ins.Config != nil && ins.Config.Image != "" {
		img = ins.Config.Image
	}
	if img != "" {
		parts = append(parts, shellQuote(img))
	}
	if ins.Config != nil {
		for _, arg := range ins.Config.Cmd {
			parts = append(parts, shellQuote(arg))
		}
	}
	return strings.Join(parts, " ")
}

// buildDockerExecCommand returns a copyable `docker exec -it` command for name.
func buildDockerExecCommand(name, shell string) string {
	name = strings.TrimPrefix(strings.TrimSpace(name), "/")
	if shell == "" {
		shell = "/bin/sh"
	}
	return fmt.Sprintf("docker exec -it %s %s", shellQuote(name), shellQuote(shell))
}

// formatRateBytes formats a bytes-per-second throughput value, matching
// OrbStack's Network/Disk stats header ("0 kB/s", "33 kB/s", "1.4 MB/s").
func formatRateBytes(bps float64) string {
	if bps < 0 {
		bps = 0
	}
	switch {
	case bps < 1024:
		if bps == 0 {
			return "0 kB/s"
		}
		return fmt.Sprintf("%.0f B/s", bps)
	case bps < 1024*1024:
		return fmt.Sprintf("%.0f kB/s", bps/1024)
	case bps < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB/s", bps/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB/s", bps/(1024*1024*1024))
	}
}

// formatRelativeTime renders a human-friendly relative age such as "2 hours ago",
// "3 weeks ago", or "1 year ago", as shown in OrbStack's Images and Builds lists.
func formatRelativeTime(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := now.Sub(t)
	if d < 0 {
		return "just now"
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d / time.Minute)
		return plural(m, "minute", "minutes") + " ago"
	case d < 24*time.Hour:
		h := int(d / time.Hour)
		return plural(h, "hour", "hours") + " ago"
	case d < 14*24*time.Hour:
		days := int(d / (24 * time.Hour))
		return plural(days, "day", "days") + " ago"
	case d < 60*24*time.Hour:
		weeks := int(d / (7 * 24 * time.Hour))
		return plural(weeks, "week", "weeks") + " ago"
	case d < 365*24*time.Hour:
		months := int(d / (30 * 24 * time.Hour))
		if months < 1 {
			months = 1
		}
		return plural(months, "month", "months") + " ago"
	default:
		years := int(d / (365 * 24 * time.Hour))
		return plural(years, "year", "years") + " ago"
	}
}
