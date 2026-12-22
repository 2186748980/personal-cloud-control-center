package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RealCollector reads the host directly, read-only:
//   - metrics/host: /proc + statfs (see proc.go for why not Beszel)
//   - docker: daemon unix socket, GET whitelist + field projection (docker.go)
//   - units/timers: systemctl list-units/list-timers, system + user channels
//   - listeners: ss, falling back to /proc/net/tcp{,6}
//   - sites: Caddyfile parse (CADDYFILE_PATH); certificates: TLS probe of
//     site domains, cached
//   - tasks/settings stay mock per owner decision and are labelled mock:true
//   - level-grind: browser-direct, backend only serves the bare panel URL
//
// Every source degrades to empty + a stable error_code instead of failing
// the request or fabricating values.
type RealCollector struct {
	cfg    Config
	client *http.Client
	mock   *MockCollector

	mu            sync.Mutex
	lastSuccess   time.Time
	dockerErrCode string
	procErrCode   string
	caddyErrCode  string
	prevCPU       *cpuSample
	prevNet       *netSample
	trend         []TrendPoint
	lastTrendAt   time.Time
	certCache     []map[string]any
	certCacheAt   time.Time
}

func NewRealCollector(cfg Config) *RealCollector {
	if cfg.ProcRoot == "" {
		cfg.ProcRoot = "/proc"
	}
	if cfg.DiskPath == "" {
		cfg.DiskPath = "/"
	}
	if cfg.DockerSocket == "" && cfg.DockerProxyURL == "" {
		cfg.DockerSocket = "/var/run/docker.sock"
	}
	r := &RealCollector{
		cfg:    cfg,
		client: &http.Client{Timeout: 5 * time.Second},
		mock:   NewMockCollector(),
	}
	if strings.TrimSpace(cfg.CaddyfilePath) == "" {
		r.caddyErrCode = "not_configured"
	}
	return r
}

func (r *RealCollector) Source() string { return "real" }

func (r *RealCollector) markSuccess() {
	r.mu.Lock()
	r.lastSuccess = time.Now()
	r.mu.Unlock()
}

func (r *RealCollector) Freshness() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lastSuccess.IsZero() {
		return "unknown"
	}
	if time.Since(r.lastSuccess) > 5*time.Minute {
		return "stale"
	}
	return "fresh"
}

// ListError reports the last collection error for a list path ("" = ok),
// surfaced as envelope error_code so degradation is visible, not silent.
func (r *RealCollector) ListError(path string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case strings.HasPrefix(path, "/docker"):
		return r.dockerErrCode
	case path == "/network/sites" || path == "/network/certificates":
		return r.caddyErrCode
	case path == "/apps" || path == "/assets":
		return r.dockerErrCode
	}
	return ""
}

func (r *RealCollector) setDockerError(code string) {
	r.mu.Lock()
	r.dockerErrCode = code
	r.mu.Unlock()
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// --- metrics / host -------------------------------------------------------

func (r *RealCollector) sampleCPU() (float64, bool) {
	content, err := readProcFile(r.cfg.ProcRoot, "stat")
	if err != nil {
		return 0, false
	}
	total, idle, ok := parseCPUStat(content)
	if !ok {
		return 0, false
	}
	cur := cpuSample{total: total, idle: idle, at: time.Now()}
	r.mu.Lock()
	prev := r.prevCPU
	r.prevCPU = &cur
	r.mu.Unlock()
	if prev == nil || time.Since(prev.at) > 10*time.Minute {
		// First sample: take a short second reading so the first page
		// load already shows a real percentage instead of 0.
		time.Sleep(150 * time.Millisecond)
		content2, err := readProcFile(r.cfg.ProcRoot, "stat")
		if err != nil {
			return 0, true
		}
		total2, idle2, ok2 := parseCPUStat(content2)
		if !ok2 {
			return 0, true
		}
		cur2 := cpuSample{total: total2, idle: idle2, at: time.Now()}
		r.mu.Lock()
		r.prevCPU = &cur2
		r.mu.Unlock()
		return cpuPercent(cur, cur2), true
	}
	return cpuPercent(*prev, cur), true
}

func (r *RealCollector) sampleNet() (rxMbps, txMbps float64) {
	content, err := readProcFile(r.cfg.ProcRoot, filepath.Join("net", "dev"))
	if err != nil {
		return 0, 0
	}
	rx, tx := parseNetDev(content)
	cur := netSample{rxBytes: rx, txBytes: tx, at: time.Now()}
	r.mu.Lock()
	prev := r.prevNet
	r.prevNet = &cur
	r.mu.Unlock()
	if prev == nil {
		return 0, 0
	}
	dt := cur.at.Sub(prev.at).Seconds()
	if dt <= 0 || cur.rxBytes < prev.rxBytes || cur.txBytes < prev.txBytes {
		return 0, 0
	}
	return float64(cur.rxBytes-prev.rxBytes) * 8 / 1e6 / dt,
		float64(cur.txBytes-prev.txBytes) * 8 / 1e6 / dt
}

func (r *RealCollector) Metrics() Metrics {
	m := Metrics{
		ObservedAt: nowRFC3339(),
		Source:     r.Source(),
		Freshness:  "unknown",
		Trend:      []TrendPoint{},
	}
	cpu, cpuOK := r.sampleCPU()
	m.CPUPercent = cpu

	memOK := false
	if content, err := readProcFile(r.cfg.ProcRoot, "meminfo"); err == nil {
		totalKB, availKB := parseMeminfo(content)
		if totalKB > 0 {
			memOK = true
			m.MemoryTotalGB = float64(totalKB) * 1024 / gib
			m.MemoryUsedGB = float64(totalKB-availKB) * 1024 / gib
		}
	}
	if used, total, err := diskUsage(r.cfg.DiskPath); err == nil {
		m.DiskUsedGB, m.DiskTotalGB = used, total
	}
	m.NetworkRxMbps, m.NetworkTxMbps = r.sampleNet()
	if content, err := readProcFile(r.cfg.ProcRoot, "uptime"); err == nil {
		m.UptimeSeconds = parseUptime(content)
		m.Uptime = formatUptime(m.UptimeSeconds)
	}
	if content, err := readProcFile(r.cfg.ProcRoot, "loadavg"); err == nil {
		m.Load1 = parseLoad1(content)
	}

	containers := r.Containers()
	m.ContainersTotal = len(containers)
	for _, c := range containers {
		if c["state"] == "running" {
			m.ContainersRunning++
		}
	}

	if cpuOK || memOK {
		m.Freshness = "fresh"
		r.markSuccess()
		r.mu.Lock()
		r.procErrCode = ""
		if time.Since(r.lastTrendAt) >= 5*time.Second {
			memPct := 0.0
			if m.MemoryTotalGB > 0 {
				memPct = m.MemoryUsedGB / m.MemoryTotalGB * 100
			}
			r.trend = append(r.trend, TrendPoint{T: m.ObservedAt, CPU: m.CPUPercent, Memory: memPct})
			if len(r.trend) > 60 {
				r.trend = r.trend[len(r.trend)-60:]
			}
			r.lastTrendAt = time.Now()
		}
		m.Trend = append([]TrendPoint{}, r.trend...)
		r.mu.Unlock()
	} else {
		m.ErrorCode = "proc_unavailable"
		r.mu.Lock()
		r.procErrCode = "proc_unavailable"
		r.mu.Unlock()
	}
	return m
}

func (r *RealCollector) Host() map[string]any {
	hostname, _ := os.Hostname()
	if content, err := readProcFile(r.cfg.ProcRoot, filepath.Join("sys", "kernel", "hostname")); err == nil {
		if h := strings.TrimSpace(content); h != "" {
			hostname = h
		}
	}
	kernel := ""
	if content, err := readProcFile(r.cfg.ProcRoot, filepath.Join("sys", "kernel", "osrelease")); err == nil {
		kernel = strings.TrimSpace(content)
	}
	osName := ""
	if r.cfg.OSReleasePath != "" {
		if b, err := os.ReadFile(r.cfg.OSReleasePath); err == nil {
			osName = parseOSRelease(string(b))
		}
	}
	uptime := 0.0
	if content, err := readProcFile(r.cfg.ProcRoot, "uptime"); err == nil {
		uptime = parseUptime(content)
	}
	memGB := 0.0
	if content, err := readProcFile(r.cfg.ProcRoot, "meminfo"); err == nil {
		totalKB, _ := parseMeminfo(content)
		memGB = float64(totalKB) * 1024 / gib
	}
	r.markSuccess()
	return map[string]any{
		"hostname": hostname, "os": osName, "kernel": kernel,
		"architecture": runtime.GOARCH, "vcpus": runtime.NumCPU(),
		"memory_gb": memGB, "uptime_seconds": uptime, "uptime": formatUptime(uptime),
		"source": "real", "freshness": "fresh", "observed_at": nowRFC3339(), "mock": false,
	}
}

// --- docker ---------------------------------------------------------------

func records(value any) []map[string]any {
	switch items := value.(type) {
	case []any:
		result := make([]map[string]any, 0, len(items))
		for _, item := range items {
			if object, ok := item.(map[string]any); ok {
				result = append(result, object)
			}
		}
		return result
	case map[string]any:
		for _, key := range []string{"items", "data", "containers", "images", "networks", "Volumes", "volumes"} {
			if nested, ok := items[key]; ok {
				return records(nested)
			}
		}
		return []map[string]any{items}
	default:
		return []map[string]any{}
	}
}

func (r *RealCollector) dockerList(path string, project func(map[string]any, string) map[string]any) []map[string]any {
	body, code := r.dockerGET(path)
	if code != "" {
		r.setDockerError(code)
		return []map[string]any{}
	}
	r.setDockerError("")
	r.markSuccess()
	observedAt := nowRFC3339()
	out := []map[string]any{}
	for _, rec := range records(body) {
		out = append(out, project(rec, observedAt))
	}
	sort.Slice(out, func(i, j int) bool {
		return fmt.Sprint(out[i]["name"]) < fmt.Sprint(out[j]["name"])
	})
	return out
}

func (r *RealCollector) Containers() []map[string]any {
	return r.dockerList("/containers/json", projectContainerList)
}

func (r *RealCollector) ContainerDetail(id string) (map[string]any, string) {
	body, code := r.dockerGET("/containers/" + id + "/json")
	if code != "" {
		r.setDockerError(code)
		return nil, code
	}
	rec, ok := body.(map[string]any)
	if !ok {
		return nil, "invalid_json"
	}
	r.setDockerError("")
	r.markSuccess()
	out := ProjectDockerInspect(rec)
	out["source"] = "real"
	out["observed_at"] = nowRFC3339()
	out["mock"] = false
	return out, ""
}

func (r *RealCollector) DockerImages() []map[string]any {
	return r.dockerList("/images/json", projectImage)
}

func (r *RealCollector) DockerNetworks() []map[string]any {
	return r.dockerList("/networks", projectNetwork)
}

func (r *RealCollector) DockerVolumes() []map[string]any {
	return r.dockerList("/volumes", projectVolume)
}

func (r *RealCollector) DockerProjects() []map[string]any {
	containers := r.Containers()
	projects := map[string][]map[string]any{}
	for _, c := range containers {
		project, _ := c["compose_project"].(string)
		if project == "" {
			continue
		}
		projects[project] = append(projects[project], c)
	}
	out := []map[string]any{}
	for name, members := range projects {
		running := 0
		services := []string{}
		for _, m := range members {
			if m["state"] == "running" {
				running++
			}
			if s, _ := m["compose_service"].(string); s != "" {
				services = append(services, s)
			}
		}
		status := "stopped"
		if running == len(members) {
			status = "running"
		} else if running > 0 {
			status = "degraded"
		}
		sort.Strings(services)
		out = append(out, map[string]any{
			"id": name, "name": name, "status": status,
			"service_count": len(members), "services": services,
			"containers_running": running, "containers_total": len(members),
			"source": "real", "observed_at": nowRFC3339(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]["name"]) < fmt.Sprint(out[j]["name"]) })
	return out
}

// --- apps / assets --------------------------------------------------------

type knownApp struct {
	id, name, category, description, url string
	containerHints                       []string
}

var knownApps = []knownApp{
	{"vaultwarden", "Vaultwarden", "password_manager", "自托管密码管理服务", "https://vw.wanfeng2026.dpdns.org", []string{"vaultwarden"}},
	{"sing-box", "sing-box", "network", "代理与网络服务", "", []string{"sing-box", "singbox"}},
	{"beszel", "Beszel", "monitoring", "主机监控面板", "https://beszel.wanfeng2026.dpdns.org", []string{"beszel"}},
	{"caddy", "Caddy", "web_server", "反向代理与 HTTPS", "", []string{"caddy"}},
	{"level-grind", "等级加速", "automation", "音乐与视频平台等级任务", "", nil},
}

func (r *RealCollector) Apps() []App {
	containers := r.Containers()
	units := r.Units()
	apps := []App{}
	for _, known := range knownApps {
		members := []map[string]any{}
		running, total := 0, 0
		for _, c := range containers {
			name, _ := c["name"].(string)
			for _, hint := range known.containerHints {
				if strings.Contains(strings.ToLower(name), hint) {
					total++
					status, _ := c["state"].(string)
					if status == "running" {
						running++
					}
					members = append(members, map[string]any{"name": name, "type": "container", "status": status})
					break
				}
			}
		}
		if known.id == "level-grind" {
			for _, u := range units {
				name, _ := u["name"].(string)
				if u["channel"] == "user" && (strings.Contains(name, "panel") || strings.HasPrefix(name, "kg-")) {
					total++
					status, _ := u["active"].(string)
					if status == "active" {
						running++
						status = "running"
					}
					members = append(members, map[string]any{"name": name, "type": "systemd", "status": status})
				}
			}
		}
		if total == 0 {
			continue // not present on this host; do not fabricate
		}
		status := "stopped"
		if running == total {
			status = "running"
		} else if running > 0 {
			status = "degraded"
		}
		var url *string
		if known.url != "" {
			u := known.url
			url = &u
		}
		apps = append(apps, App{
			ID: known.id, Name: known.name, Category: known.category,
			Description: known.description, Status: status, URL: url, Members: members,
		})
	}
	return apps
}

func (r *RealCollector) App(id string) (App, bool) {
	for _, app := range r.Apps() {
		if app.ID == id {
			return app, true
		}
	}
	return App{}, false
}

func (r *RealCollector) Assets() []map[string]any {
	host := r.Host()
	out := []map[string]any{
		{"id": "host", "name": host["hostname"], "type": "host", "status": "online", "source": "real", "observed_at": nowRFC3339()},
	}
	for _, c := range r.Containers() {
		out = append(out, map[string]any{
			"id": "container-" + fmt.Sprint(c["name"]), "name": c["name"], "type": "container",
			"status": c["state"], "image": c["image"], "source": "real", "observed_at": nowRFC3339(),
		})
	}
	return out
}

// --- systemd --------------------------------------------------------------

func (r *RealCollector) systemctl(kind string, user bool) ([]map[string]any, string) {
	if kind != "list-units" && kind != "list-timers" {
		return nil, "invalid_kind"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	args := []string{}
	if user {
		args = append(args, "--user")
	}
	args = append(args, kind, "--all", "--no-pager", "--output=json")
	if kind == "list-units" {
		args = append(args, "--type=service")
	}
	output, err := exec.CommandContext(ctx, "systemctl", args...).Output()
	if err != nil {
		return nil, "systemctl_failed"
	}
	var value any
	if json.Unmarshal(output, &value) != nil {
		return nil, "invalid_json"
	}
	r.markSuccess()
	return records(value), ""
}

func (r *RealCollector) Units() []map[string]any {
	out := []map[string]any{}
	for _, channel := range []struct {
		name string
		user bool
	}{{"system", false}, {"user", true}} {
		rows, code := r.systemctl("list-units", channel.user)
		if code != "" {
			continue
		}
		for _, row := range rows {
			out = append(out, map[string]any{
				"name": strField(row, "unit"), "load": strField(row, "load"),
				"active": strField(row, "active"), "sub": strField(row, "sub"),
				"description": strField(row, "description"), "channel": channel.name,
				"source": "real", "observed_at": nowRFC3339(),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i]["channel"] != out[j]["channel"] {
			return fmt.Sprint(out[i]["channel"]) < fmt.Sprint(out[j]["channel"])
		}
		return fmt.Sprint(out[i]["name"]) < fmt.Sprint(out[j]["name"])
	})
	return out
}

func usecToRFC3339(v any) string {
	usec := int64(numField(map[string]any{"v": v}, "v"))
	if usec <= 0 {
		return ""
	}
	return time.UnixMicro(usec).UTC().Format(time.RFC3339)
}

func (r *RealCollector) Timers() []map[string]any {
	out := []map[string]any{}
	for _, channel := range []struct {
		name string
		user bool
	}{{"system", false}, {"user", true}} {
		rows, code := r.systemctl("list-timers", channel.user)
		if code != "" {
			continue
		}
		for _, row := range rows {
			out = append(out, map[string]any{
				"name": strField(row, "unit"), "unit": strField(row, "activates"),
				"next": usecToRFC3339(row["next"]), "next_run_at": usecToRFC3339(row["next"]),
				"last": usecToRFC3339(row["last"]), "channel": channel.name,
				"timezone": time.Now().Location().String(),
				"source":   "real", "observed_at": nowRFC3339(),
			})
		}
	}
	return out
}

// --- listeners ------------------------------------------------------------

func exposureOf(address string) string {
	switch address {
	case "127.0.0.1", "::1":
		return "loopback"
	case "0.0.0.0", "::", "*":
		return "all_interfaces"
	default:
		return "specific"
	}
}

func (r *RealCollector) Listeners() []map[string]any {
	if out, ok := r.ssListeners(); ok {
		return out
	}
	return r.procNetListeners()
}

func (r *RealCollector) ssListeners() ([]map[string]any, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "ss", "-tulnp").Output()
	if err != nil {
		return nil, false
	}
	r.markSuccess()
	result := []map[string]any{}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 || (fields[0] != "tcp" && fields[0] != "udp") {
			continue
		}
		// tcp LISTEN 0 4096 addr:port peer [users:(("name",pid=1,fd=2))]
		// udp UNCONN 0 0 addr:port peer [...]
		address, portText, err := net.SplitHostPort(fields[4])
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(portText)
		if err != nil {
			continue
		}
		process := ""
		joined := strings.Join(fields[5:], " ")
		if i := strings.Index(joined, `("`); i >= 0 {
			rest := joined[i+2:]
			if j := strings.Index(rest, `"`); j >= 0 {
				process = rest[:j]
			}
		}
		result = append(result, map[string]any{
			"address": address, "port": port, "protocol": fields[0],
			"process": process, "exposure": exposureOf(address),
			"source": "real", "observed_at": nowRFC3339(),
		})
	}
	sortListeners(result)
	return result, true
}

// procNetListeners parses /proc/net/{tcp,tcp6,udp,udp6} listening sockets.
// No process names (would need /proc/*/fd scanning); used when ss is absent.
func (r *RealCollector) procNetListeners() []map[string]any {
	result := []map[string]any{}
	for _, spec := range []struct {
		file, proto string
		v6          bool
	}{
		{"tcp", "tcp", false}, {"tcp6", "tcp", true},
		{"udp", "udp", false}, {"udp6", "udp", true},
	} {
		content, err := readProcFile(r.cfg.ProcRoot, filepath.Join("net", spec.file))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(content, "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) < 4 {
				continue
			}
			state := fields[3]
			if spec.proto == "tcp" && state != "0A" { // LISTEN
				continue
			}
			if spec.proto == "udp" && state != "07" { // unconnected bound
				continue
			}
			addrHex, portHex, found := strings.Cut(fields[1], ":")
			if !found {
				continue
			}
			port, err := strconv.ParseInt(portHex, 16, 32)
			if err != nil || port == 0 {
				continue
			}
			address := decodeProcAddr(addrHex, spec.v6)
			result = append(result, map[string]any{
				"address": address, "port": int(port), "protocol": spec.proto,
				"process": "", "exposure": exposureOf(address),
				"source": "real", "observed_at": nowRFC3339(),
			})
		}
	}
	if len(result) > 0 {
		r.markSuccess()
	}
	sortListeners(result)
	return result
}

func decodeProcAddr(hexAddr string, v6 bool) string {
	raw, err := hex.DecodeString(hexAddr)
	if err != nil {
		return hexAddr
	}
	if !v6 && len(raw) == 4 {
		return net.IPv4(raw[3], raw[2], raw[1], raw[0]).String()
	}
	if v6 && len(raw) == 16 {
		// /proc stores each 32-bit word little-endian.
		out := make([]byte, 16)
		for w := 0; w < 4; w++ {
			for b := 0; b < 4; b++ {
				out[w*4+b] = raw[w*4+3-b]
			}
		}
		return net.IP(out).String()
	}
	return hexAddr
}

func sortListeners(rows []map[string]any) {
	sort.Slice(rows, func(i, j int) bool {
		pi, _ := rows[i]["port"].(int)
		pj, _ := rows[j]["port"].(int)
		if pi != pj {
			return pi < pj
		}
		return fmt.Sprint(rows[i]["address"]) < fmt.Sprint(rows[j]["address"])
	})
}

// --- sites / certificates -------------------------------------------------

func (r *RealCollector) Sites() []map[string]any {
	if strings.TrimSpace(r.cfg.CaddyfilePath) == "" {
		r.mu.Lock()
		r.caddyErrCode = "not_configured"
		r.mu.Unlock()
		return []map[string]any{}
	}
	file, err := openFile(r.cfg.CaddyfilePath)
	if err != nil {
		r.mu.Lock()
		r.caddyErrCode = "caddyfile_unreadable"
		r.mu.Unlock()
		return []map[string]any{}
	}
	defer file.Close()

	type site struct {
		domain   string
		upstream []string
		depth    int
	}
	result := []map[string]any{}
	var current *site
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if current == nil {
			if strings.HasSuffix(line, "{") {
				domain := strings.TrimSpace(strings.TrimSuffix(line, "{"))
				// Skip global options block and snippet definitions.
				if domain != "" && !strings.HasPrefix(domain, "(") {
					current = &site{domain: domain, depth: 1}
				}
			}
			continue
		}
		current.depth += strings.Count(line, "{") - strings.Count(line, "}")
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "reverse_proxy" {
			for _, upstream := range fields[1:] {
				if upstream == "{" || upstream == "}" {
					continue
				}
				current.upstream = append(current.upstream, upstream)
			}
		}
		if current.depth <= 0 {
			result = append(result, siteRow(current.domain, current.upstream))
			current = nil
		}
	}
	if current != nil {
		result = append(result, siteRow(current.domain, current.upstream))
	}
	r.mu.Lock()
	r.caddyErrCode = ""
	r.mu.Unlock()
	r.markSuccess()
	return result
}

func siteRow(domain string, upstream []string) map[string]any {
	return map[string]any{
		"domain": domain, "upstream": strings.Join(upstream, ", "),
		"proxy_summary": "reverse_proxy 上游摘要",
		"source":        "real", "observed_at": nowRFC3339(),
	}
}

// Certificates TLS-probes each site domain (cached 1h). Domains that do
// not resolve/connect report status unknown instead of a fabricated date.
func (r *RealCollector) Certificates() []map[string]any {
	r.mu.Lock()
	if time.Since(r.certCacheAt) < time.Hour && r.certCache != nil {
		cached := r.certCache
		r.mu.Unlock()
		return cached
	}
	r.mu.Unlock()

	out := []map[string]any{}
	for _, site := range r.Sites() {
		domain, _ := site["domain"].(string)
		// Site keys may list several hosts or include a scheme/port.
		for _, host := range strings.FieldsFunc(domain, func(c rune) bool { return c == ',' || c == ' ' }) {
			host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			if host == "" || strings.Contains(host, "*") || strings.HasPrefix(host, ":") {
				continue
			}
			out = append(out, probeCertificate(host))
		}
	}
	r.mu.Lock()
	r.certCache = out
	r.certCacheAt = time.Now()
	r.mu.Unlock()
	return out
}

func probeCertificate(host string) map[string]any {
	row := map[string]any{
		"domain": host, "status": "unknown", "source": "real", "observed_at": nowRFC3339(),
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(host, "443"),
		&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err != nil {
		row["error_code"] = "tls_probe_failed"
		return row
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		row["error_code"] = "no_certificate"
		return row
	}
	leaf := certs[0]
	days := int(time.Until(leaf.NotAfter).Hours() / 24)
	row["issuer"] = leaf.Issuer.CommonName
	row["expires_at"] = leaf.NotAfter.UTC().Format(time.RFC3339)
	row["days_remaining"] = days
	switch {
	case days < 0:
		row["status"] = "expired"
	case days <= 7:
		row["status"] = "critical"
	case days <= 14:
		row["status"] = "warning"
	default:
		row["status"] = "valid"
	}
	return row
}

// --- exposures / findings / baselines -------------------------------------

func (r *RealCollector) Exposures() []map[string]any {
	out := []map[string]any{}
	for _, l := range r.Listeners() {
		// Only the host-listener layer is observed here. Firewall / OCI /
		// external reachability stay unknown: listening != publicly reachable.
		out = append(out, map[string]any{
			"port": l["port"], "protocol": l["protocol"], "layer": "host",
			"status": "listening", "address": l["address"], "exposure": l["exposure"],
			"evidence": fmt.Sprintf("%v 监听 %v:%v", l["process"], l["address"], l["port"]),
			"source":   "real", "observed_at": nowRFC3339(),
		})
	}
	return out
}

func (r *RealCollector) Anomalies() []map[string]any {
	out := []map[string]any{}
	for _, u := range r.Units() {
		if u["active"] == "failed" {
			out = append(out, map[string]any{
				"id":    "unit-failed-" + fmt.Sprint(u["channel"]) + "-" + fmt.Sprint(u["name"]),
				"title": "服务失败：" + fmt.Sprint(u["name"]), "severity": "warning",
				"summary":       fmt.Sprintf("%v 通道 unit 处于 failed 状态", u["channel"]),
				"first_seen_at": nowRFC3339(), "last_seen_at": nowRFC3339(), "source": "real",
			})
		}
	}
	for _, c := range r.Containers() {
		if c["state"] == "exited" || c["state"] == "dead" {
			out = append(out, map[string]any{
				"id":    "container-" + fmt.Sprint(c["name"]),
				"title": "容器未运行：" + fmt.Sprint(c["name"]), "severity": "warning",
				"summary":       fmt.Sprintf("状态 %v（%v）", c["state"], c["status"]),
				"first_seen_at": nowRFC3339(), "last_seen_at": nowRFC3339(), "source": "real",
			})
		}
	}
	return out
}

func (r *RealCollector) Findings() []map[string]any {
	out := []map[string]any{}
	for _, l := range r.Listeners() {
		if l["port"] == 111 {
			out = append(out, map[string]any{
				"id": "rpcbind-listening", "title": "rpcbind 端口 111 正在监听",
				"severity": "high", "status": "active", "classification": "new",
				"detail": "期望 rpcbind 已停止禁用；111 监听重新出现需处理。",
				"source": "real", "observed_at": nowRFC3339(),
			})
			break
		}
	}
	for _, a := range r.Anomalies() {
		out = append(out, map[string]any{
			"id": a["id"], "title": a["title"], "severity": a["severity"],
			"status": "active", "classification": "new", "detail": a["summary"],
			"source": "real", "observed_at": nowRFC3339(),
		})
	}
	for _, cert := range r.Certificates() {
		if cert["status"] == "warning" || cert["status"] == "critical" || cert["status"] == "expired" {
			out = append(out, map[string]any{
				"id":       "cert-" + fmt.Sprint(cert["domain"]),
				"title":    "证书即将过期：" + fmt.Sprint(cert["domain"]),
				"severity": "warning", "status": "active", "classification": "new",
				"detail": fmt.Sprintf("剩余 %v 天", cert["days_remaining"]),
				"source": "real", "observed_at": nowRFC3339(),
			})
		}
	}
	// The known iptables-INPUT-open risk is intentionally not asserted
	// here: it cannot be verified without root, and real mode must not
	// fabricate findings. It remains documented in the security audit.
	return out
}

var baselinePorts = []struct {
	port     int
	purpose  string
	expected string
}{
	{22, "SSH", "restricted"},
	{80, "HTTP", "public"},
	{443, "HTTPS", "public"},
	{8090, "Beszel", "loopback_only"},
	{18090, "个人面板", "loopback_only"},
}

func (r *RealCollector) Baselines() []map[string]any {
	listeners := r.Listeners()
	out := []map[string]any{}
	for _, b := range baselinePorts {
		observed := "not_listening"
		for _, l := range listeners {
			if l["port"] == b.port && l["protocol"] == "tcp" {
				observed = fmt.Sprint(l["address"])
				break
			}
		}
		out = append(out, map[string]any{
			"port": b.port, "protocol": "tcp", "purpose": b.purpose,
			"expected": b.expected, "observed": observed,
			"source": "real", "observed_at": nowRFC3339(),
		})
	}
	return out
}

// --- tasks / level-grind / data sources -----------------------------------

// Tasks and TaskRuns stay mock by owner decision; every row and the
// envelope are labelled mock:true so they are never mistaken for real runs.
func (r *RealCollector) Tasks() []map[string]any {
	rows := r.mock.Tasks()
	for _, row := range rows {
		row["mock"] = true
	}
	return rows
}

func (r *RealCollector) TaskRuns() []map[string]any {
	rows := r.mock.TaskRuns()
	for _, row := range rows {
		row["mock"] = true
	}
	return rows
}

// LevelGrind is browser-direct: the backend holds no grind token and does
// not proxy grind data. It only serves the bare panel base URL from
// LEVEL_PANEL_URL; the browser appends its locally stored token.
func (r *RealCollector) LevelGrind() LevelGrind {
	return LevelGrind{
		Services: []LevelService{},
		PanelURL: r.cfg.LevelPanelURL,
		Mock:     false,
		Mode:     "browser_direct",
		Note:     "等级数据由浏览器直连挂机面板（令牌只存浏览器本地），后端不存令牌、不代理",
	}
}

func (r *RealCollector) DataSources() []map[string]any {
	r.mu.Lock()
	dockerErr, procErr, caddyErr := r.dockerErrCode, r.procErrCode, r.caddyErrCode
	r.mu.Unlock()
	dockerName := "docker_socket"
	if strings.TrimSpace(r.cfg.DockerProxyURL) != "" {
		dockerName = "docker_proxy"
	}
	rows := []map[string]any{
		{"name": "proc", "status": sourceStatus(procErr), "freshness": r.Freshness(), "source": "real", "mock": false, "detail": "系统指标读 /proc + statfs，不存 Beszel 密码"},
		{"name": dockerName, "status": sourceStatus(dockerErr), "freshness": r.Freshness(), "source": "real", "mock": false, "detail": "Docker 只读 GET 白名单 + 字段投影"},
		{"name": "systemd", "status": "read_on_demand", "freshness": r.Freshness(), "source": "real", "mock": false, "detail": "system + user 双通道 list-units/list-timers"},
		{"name": "listeners", "status": "read_on_demand", "freshness": r.Freshness(), "source": "real", "mock": false, "detail": "ss，缺失时回退 /proc/net"},
		{"name": "caddyfile", "status": sourceStatus(caddyErr), "freshness": r.Freshness(), "source": "real", "mock": false, "detail": "CADDYFILE_PATH 只读解析；证书 TLS 探测"},
		{"name": "beszel", "status": "not_used", "freshness": "unknown", "source": "real", "mock": false, "detail": "Beszel API 需登录且 MFA 待绑，指标改走 /proc，Beszel 保留历史查看"},
		{"name": "level_grind", "status": "browser_direct", "freshness": "unknown", "source": "real", "mock": false, "detail": "浏览器直连挂机面板，后端不存令牌"},
		{"name": "tasks", "status": "mock", "freshness": "unknown", "source": "mock", "mock": true, "detail": "任务/设置保持 mock"},
	}
	for _, row := range rows {
		switch row["name"] {
		case dockerName:
			if dockerErr != "" {
				row["error_code"] = dockerErr
			}
		case "proc":
			if procErr != "" {
				row["error_code"] = procErr
			}
		case "caddyfile":
			if caddyErr != "" {
				row["error_code"] = caddyErr
			}
		}
	}
	return rows
}

func sourceStatus(code string) string {
	if code == "" {
		return "ok"
	}
	if code == "not_configured" {
		return "not_configured"
	}
	return "error"
}

func NewCollector(cfg Config) Collector {
	if strings.EqualFold(strings.TrimSpace(cfg.CollectorMode), "real") {
		return NewRealCollector(cfg)
	}
	return NewMockCollector()
}

// sanitizeDockerRecord is retained for compatibility with older payloads;
// list endpoints now use the strict whitelist projections in docker.go.
func sanitizeDockerRecord(rec map[string]any) map[string]any {
	if _, isInspect := rec["Config"]; isInspect {
		return ProjectDockerInspect(rec)
	}
	return projectContainerList(rec, nowRFC3339())
}
