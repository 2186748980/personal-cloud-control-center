package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type RealCollector struct {
	cfg    Config
	client *http.Client

	mu            sync.Mutex
	lastSuccess   time.Time
	beszelErrCode string
	dockerErrCode string
}

func NewRealCollector(cfg Config) *RealCollector {
	r := &RealCollector{
		cfg: cfg,
		client: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
	if strings.TrimSpace(cfg.BeszelURL) == "" {
		r.beszelErrCode = "not_configured"
	}
	if strings.TrimSpace(cfg.DockerProxyURL) == "" {
		r.dockerErrCode = "not_configured"
	}
	return r
}

func (r *RealCollector) Source() string { return "real" }

func (r *RealCollector) markSuccess() {
	r.mu.Lock()
	r.lastSuccess = time.Now()
	r.mu.Unlock()
}

func (r *RealCollector) setBeszelError(code string) {
	r.mu.Lock()
	r.beszelErrCode = code
	r.mu.Unlock()
}

func (r *RealCollector) setDockerError(code string) {
	r.mu.Lock()
	r.dockerErrCode = code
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

func (r *RealCollector) Metrics() Metrics {
	metrics := Metrics{
		ObservedAt: time.Now().UTC().Format(time.RFC3339),
		Source:     r.Source(),
		Trend:      []TrendPoint{},
	}
	if strings.TrimSpace(r.cfg.BeszelURL) == "" {
		r.setBeszelError("not_configured")
		metrics.Freshness = "unknown"
		return metrics
	}

	body, code, err := r.getJSON(r.cfg.BeszelURL)
	if err != nil {
		r.setBeszelError(code)
		metrics.Freshness = "stale"
		return metrics
	}
	r.setBeszelError("")
	r.markSuccess()

	if object, ok := body.(map[string]any); ok {
		metrics.CPUPercent = numberAt(object, "cpu_percent", "cpu", "cpu_usage")
		metrics.MemoryUsedGB = numberAt(object, "memory_used_gb", "memory_used")
		metrics.MemoryTotalGB = numberAt(object, "memory_total_gb", "memory_total")
		metrics.DiskUsedGB = numberAt(object, "disk_used_gb", "disk_used")
		metrics.DiskTotalGB = numberAt(object, "disk_total_gb", "disk_total")
		metrics.NetworkRxMbps = numberAt(object, "network_rx_mbps", "rx_mbps")
		metrics.NetworkTxMbps = numberAt(object, "network_tx_mbps", "tx_mbps")
		if value, ok := object["uptime"].(string); ok {
			metrics.Uptime = value
		}
	}
	metrics.Freshness = "fresh"
	return metrics
}

func numberAt(object map[string]any, keys ...string) float64 {
	for _, key := range keys {
		switch value := object[key].(type) {
		case float64:
			return value
		case json.Number:
			result, _ := value.Float64()
			return result
		case int:
			return float64(value)
		case string:
			result, _ := strconv.ParseFloat(value, 64)
			return result
		}
	}
	return 0
}

func (r *RealCollector) getJSON(rawURL string) (any, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "invalid_url", err
	}
	response, err := r.client.Do(request)
	if err != nil {
		return nil, "request_failed", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Sprintf("http_%d", response.StatusCode), fmt.Errorf("unexpected status %d", response.StatusCode)
	}
	var body any
	decoder := json.NewDecoder(io.LimitReader(response.Body, 4<<20))
	decoder.UseNumber()
	if err := decoder.Decode(&body); err != nil {
		return nil, "invalid_json", err
	}
	return body, "", nil
}

func (r *RealCollector) docker(path string) []map[string]any {
	base := strings.TrimSpace(r.cfg.DockerProxyURL)
	if base == "" {
		r.setDockerError("not_configured")
		return []map[string]any{}
	}
	allowed := map[string]bool{
		"/containers/json": true,
		"/images/json":     true,
		"/networks":        true,
		"/volumes":         true,
		"/version":         true,
	}
	if !allowed[path] {
		r.setDockerError("path_not_allowed")
		return []map[string]any{}
	}
	body, code, err := r.getJSON(strings.TrimRight(base, "/") + path)
	if err != nil {
		r.setDockerError(code)
		return []map[string]any{}
	}
	r.setDockerError("")
	r.markSuccess()
	out := records(body)
	for i, rec := range out {
		out[i] = sanitizeDockerRecord(rec)
	}
	return out
}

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
		for _, key := range []string{"items", "data", "containers", "images", "networks", "volumes"} {
			if nested, ok := items[key]; ok {
				return records(nested)
			}
		}
		return []map[string]any{items}
	default:
		return []map[string]any{}
	}
}

func (r *RealCollector) systemctl(kind string) []map[string]any {
	if kind != "list-units" && kind != "list-timers" {
		return []map[string]any{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "systemctl", kind, "--all", "--no-pager", "--output=json")
	output, err := command.Output()
	if err != nil {
		return []map[string]any{}
	}
	var value any
	if json.Unmarshal(output, &value) == nil {
		r.markSuccess()
		return records(value)
	}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	result := []map[string]any{}
	for scanner.Scan() {
		var row map[string]any
		if json.Unmarshal(scanner.Bytes(), &row) == nil {
			result = append(result, row)
		}
	}
	if len(result) > 0 {
		r.markSuccess()
	}
	return result
}

func (r *RealCollector) ssListeners() []map[string]any {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "ss", "-tlnp").Output()
	if err != nil {
		return []map[string]any{}
	}
	r.markSuccess()
	result := []map[string]any{}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 || fields[0] != "LISTEN" {
			continue
		}
		address, portText, err := net.SplitHostPort(fields[3])
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(portText)
		if err != nil {
			continue
		}
		process := ""
		if len(fields) > 5 {
			process = strings.Join(fields[5:], " ")
		}
		result = append(result, map[string]any{
			"address": address, "port": port, "process": process, "source": "real",
		})
	}
	return result
}

func (r *RealCollector) caddySites() []map[string]any {
	if strings.TrimSpace(r.cfg.CaddyfilePath) == "" {
		return []map[string]any{}
	}
	file, err := osOpen(r.cfg.CaddyfilePath)
	if err != nil {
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
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if current == nil {
			if strings.HasSuffix(line, "{") && !strings.HasPrefix(line, "http") {
				domain := strings.TrimSpace(strings.TrimSuffix(line, "{"))
				if domain != "" {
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
			result = append(result, map[string]any{
				"domain":        current.domain,
				"upstream":      strings.Join(current.upstream, ", "),
				"proxy_summary": "reverse_proxy 上游摘要",
				"source":        "real",
			})
			current = nil
		}
	}
	if current != nil {
		result = append(result, map[string]any{
			"domain": current.domain, "upstream": strings.Join(current.upstream, ", "),
			"proxy_summary": "reverse_proxy 上游摘要", "source": "real",
		})
	}
	if len(result) > 0 {
		r.markSuccess()
	}
	return result
}

func osOpen(path string) (fileHandle, error) {
	return openFile(path)
}

func (r *RealCollector) Apps() []App { return []App{} }

func (r *RealCollector) App(id string) (App, bool) {
	for _, app := range r.Apps() {
		if app.ID == id {
			return app, true
		}
	}
	return App{}, false
}

func (r *RealCollector) Assets() []map[string]any { return []map[string]any{} }

func (r *RealCollector) Containers() []map[string]any {
	return r.docker("/containers/json")
}

func (r *RealCollector) DockerProjects() []map[string]any { return []map[string]any{} }

func (r *RealCollector) DockerImages() []map[string]any { return r.docker("/images/json") }

func (r *RealCollector) DockerNetworks() []map[string]any { return r.docker("/networks") }

func (r *RealCollector) DockerVolumes() []map[string]any { return r.docker("/volumes") }

func (r *RealCollector) Host() map[string]any {
	return map[string]any{"source": r.Source(), "freshness": r.Freshness()}
}

func (r *RealCollector) Units() []map[string]any { return r.systemctl("list-units") }

func (r *RealCollector) Timers() []map[string]any { return r.systemctl("list-timers") }

func (r *RealCollector) Listeners() []map[string]any { return r.ssListeners() }

func (r *RealCollector) Sites() []map[string]any { return r.caddySites() }

func (r *RealCollector) Certificates() []map[string]any { return []map[string]any{} }

func (r *RealCollector) Exposures() []map[string]any { return []map[string]any{} }

func (r *RealCollector) Findings() []map[string]any { return []map[string]any{} }

func (r *RealCollector) Baselines() []map[string]any { return []map[string]any{} }

func (r *RealCollector) Tasks() []map[string]any { return []map[string]any{} }

func (r *RealCollector) TaskRuns() []map[string]any { return []map[string]any{} }

func (r *RealCollector) LevelGrind() LevelGrind {
	return LevelGrind{Services: []LevelService{}, PanelURL: ""}
}

func (r *RealCollector) Anomalies() []map[string]any { return []map[string]any{} }

func (r *RealCollector) DataSources() []map[string]any {
	r.mu.Lock()
	beszelErr, dockerErr := r.beszelErrCode, r.dockerErrCode
	r.mu.Unlock()
	result := []map[string]any{
		{"name": "beszel", "status": sourceStatus(beszelErr), "freshness": r.Freshness(), "source": "real"},
		{"name": "docker_proxy", "status": sourceStatus(dockerErr), "freshness": r.Freshness(), "source": "real"},
		{"name": "systemd", "status": "read_on_demand", "freshness": r.Freshness(), "source": "real"},
		{"name": "ss", "status": "read_on_demand", "freshness": r.Freshness(), "source": "real"},
		{"name": "caddyfile", "status": "read_on_demand", "freshness": r.Freshness(), "source": "real"},
	}
	for _, row := range result {
		if code, ok := map[string]string{
			"beszel":       beszelErr,
			"docker_proxy": dockerErr,
		}[row["name"].(string)]; ok && code != "" {
			row["error_code"] = code
		}
	}
	return result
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

// sanitizeDockerRecord strips fields that must never reach the frontend
// from Docker list/inspect payloads (DESIGN-slim 5.8): environment,
// commands, unaudited labels and raw mount source paths. Inspect-shaped
// records go through the full whitelist projection.
func sanitizeDockerRecord(rec map[string]any) map[string]any {
	if _, isInspect := rec["Config"]; isInspect {
		return ProjectDockerInspect(rec)
	}
	out := make(map[string]any, len(rec))
	for k, v := range rec {
		switch k {
		case "Env", "Cmd", "Entrypoint", "Mounts":
			continue
		case "Labels":
			if labels, ok := v.(map[string]any); ok {
				safe := map[string]string{}
				for _, key := range []string{"com.docker.compose.project", "com.docker.compose.service"} {
					if s, ok := labels[key].(string); ok {
						safe[key] = s
					}
				}
				if len(safe) > 0 {
					out[k] = safe
				}
			}
		case "Id", "ID":
			if s, ok := v.(string); ok && len(s) > 12 {
				out[k] = s[:12] + "…"
			} else {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}
	return out
}
