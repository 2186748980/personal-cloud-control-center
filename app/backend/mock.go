package main

import "time"

type MockCollector struct {
	observedAt string
}

func NewMockCollector() *MockCollector {
	return &MockCollector{observedAt: time.Now().UTC().Format(time.RFC3339)}
}

func (*MockCollector) Source() string    { return "mock" }
func (*MockCollector) Freshness() string { return "fresh" }

func (m *MockCollector) Metrics() Metrics {
	trend := make([]TrendPoint, 0, 12)
	now := time.Now().UTC()
	cpu := []float64{18, 21, 17, 24, 31, 26, 19, 22, 28, 23, 20, 25}
	mem := []float64{42.1, 42.3, 42.2, 42.6, 43.0, 43.2, 43.1, 43.4, 43.8, 43.7, 44.0, 44.2}
	for i := range cpu {
		trend = append(trend, TrendPoint{
			T:      now.Add(time.Duration(i-11) * 5 * time.Minute).Format(time.RFC3339),
			CPU:    cpu[i],
			Memory: mem[i],
		})
	}
	return Metrics{
		CPUPercent:        24.8,
		MemoryUsedGB:      10.6,
		MemoryTotalGB:     24,
		DiskUsedGB:        38.7,
		DiskTotalGB:       96,
		NetworkRxMbps:     3.42,
		NetworkTxMbps:     1.18,
		Uptime:            "12 days, 6 hours",
		ContainersRunning: 5,
		ContainersTotal:   5,
		ObservedAt:        time.Now().UTC().Format(time.RFC3339),
		Source:            m.Source(),
		Freshness:         m.Freshness(),
		Mock:              true,
		Trend:             trend,
	}
}

func mockURL(value string) *string { return &value }

func (m *MockCollector) Apps() []App {
	return []App{
		{
			ID: "vaultwarden", Name: "Vaultwarden", Category: "password_manager",
			Description: "自托管密码管理服务", Status: "running",
			URL:     mockURL("https://vw.wanfeng2026.dpdns.org"),
			Members: []map[string]any{{"name": "vaultwarden", "type": "container", "status": "running"}},
		},
		{
			ID: "sing-box", Name: "sing-box", Category: "network",
			Description: "代理与网络服务", Status: "running", URL: nil,
			Members: []map[string]any{{"name": "sing-box", "type": "container", "status": "running"}},
		},
		{
			ID: "beszel", Name: "Beszel", Category: "monitoring",
			Description: "主机监控面板", Status: "running",
			URL: mockURL("https://beszel.wanfeng2026.dpdns.org"),
			Members: []map[string]any{
				{"name": "beszel", "type": "container", "status": "running"},
				{"name": "beszel-agent", "type": "container", "status": "running"},
			},
		},
		{
			ID: "level-grind", Name: "等级加速", Category: "automation",
			Description: "音乐与视频平台等级任务", Status: "running", URL: nil,
			Members: []map[string]any{
				{"name": "kg-api", "type": "systemd", "status": "running"},
				{"name": "kg-panel", "type": "systemd", "status": "running"},
				{"name": "wyy-panel", "type": "systemd", "status": "running"},
				{"name": "bili-panel", "type": "systemd", "status": "running"},
				{"name": "music-panel", "type": "systemd", "status": "running"},
			},
		},
	}
}

func (m *MockCollector) App(id string) (App, bool) {
	for _, app := range m.Apps() {
		if app.ID == id {
			return app, true
		}
	}
	return App{}, false
}

func (m *MockCollector) Assets() []map[string]any {
	return []map[string]any{
		{"id": "host-oci-sg-a1", "name": "OCI Singapore A1", "type": "host", "status": "online", "source": "mock"},
		{"id": "docker-engine", "name": "Docker Engine", "type": "runtime", "status": "running", "source": "mock"},
	}
}

func (m *MockCollector) Containers() []map[string]any {
	names := []string{"vaultwarden", "sing-box", "beszel", "beszel-agent", "caddy"}
	result := make([]map[string]any, 0, len(names))
	for _, name := range names {
		network := "bridge"
		if name == "caddy" {
			network = "host"
		}
		result = append(result, map[string]any{
			"id": name, "name": name, "image": name, "state": "running",
			"status": "Up", "network_mode": network, "source": "mock",
		})
	}
	return result
}

func (m *MockCollector) DockerProjects() []map[string]any {
	return []map[string]any{
		{"id": "core-services", "name": "core-services", "containers": []string{"vaultwarden", "sing-box", "beszel", "beszel-agent", "caddy"}, "status": "running", "source": "mock"},
	}
}

func (m *MockCollector) DockerImages() []map[string]any {
	return []map[string]any{
		{"id": "vaultwarden:latest", "name": "vaultwarden", "tag": "latest", "source": "mock"},
		{"id": "ghcr.io/sagernet/sing-box:latest", "name": "sing-box", "tag": "latest", "source": "mock"},
		{"id": "henrygd/beszel:latest", "name": "beszel", "tag": "latest", "source": "mock"},
		{"id": "henrygd/beszel-agent:latest", "name": "beszel-agent", "tag": "latest", "source": "mock"},
		{"id": "caddy:latest", "name": "caddy", "tag": "latest", "source": "mock"},
	}
}

func (m *MockCollector) DockerNetworks() []map[string]any {
	return []map[string]any{
		{"id": "bridge", "name": "bridge", "driver": "bridge", "source": "mock"},
		{"id": "host", "name": "host", "driver": "host", "source": "mock"},
	}
}

func (m *MockCollector) DockerVolumes() []map[string]any {
	return []map[string]any{
		{"id": "vaultwarden-data", "name": "vaultwarden-data", "driver": "local", "source": "mock"},
		{"id": "beszel-data", "name": "beszel-data", "driver": "local", "source": "mock"},
	}
}

func (m *MockCollector) Host() map[string]any {
	return map[string]any{
		"hostname": "oci-sg-a1", "provider": "Oracle Cloud Infrastructure",
		"region": "Singapore", "shape": "A1.Flex", "architecture": "ARM64",
		"os": "Ubuntu 24.04", "vcpus": 4, "memory_gb": 24,
		"source": m.Source(), "freshness": m.Freshness(), "observed_at": m.observedAt,
	}
}

func (m *MockCollector) Units() []map[string]any {
	active := []string{"kg-api.service", "kg-panel.service", "wyy-panel.service", "bili-panel.service", "music-panel.service", "kg-hang.service", "level-daily.service", "caddy.service"}
	result := make([]map[string]any, 0, len(active)+1)
	for _, name := range active {
		result = append(result, map[string]any{"name": name, "load": "loaded", "active": "active", "sub": "running", "source": "mock"})
	}
	result = append(result, map[string]any{
		"name": "rpcbind.service", "load": "loaded", "active": "inactive",
		"sub": "dead", "enabled": false, "source": "mock",
	})
	return result
}

func (m *MockCollector) Timers() []map[string]any {
	return []map[string]any{
		{"name": "level-daily.timer", "active": "active", "next": "每日 00:00 Asia/Shanghai", "unit": "level-daily.service", "source": "mock"},
	}
}

func (m *MockCollector) Listeners() []map[string]any {
	return []map[string]any{
		{"address": "127.0.0.1", "port": 18090, "process": "control-center", "exposure": "loopback", "source": "mock"},
		{"address": "127.0.0.1", "port": 8090, "process": "beszel", "exposure": "loopback", "source": "mock"},
		{"address": "0.0.0.0", "port": 80, "process": "caddy", "exposure": "all_interfaces", "source": "mock"},
		{"address": "0.0.0.0", "port": 443, "process": "caddy", "exposure": "all_interfaces", "source": "mock"},
		{"address": "0.0.0.0", "port": 2080, "process": "sing-box", "exposure": "all_interfaces", "source": "mock"},
	}
}

func (m *MockCollector) Sites() []map[string]any {
	return []map[string]any{
		{"domain": "beszel.wanfeng2026.dpdns.org", "upstream": "127.0.0.1:8090", "proxy_summary": "反向代理至本机 Beszel", "source": "mock"},
		{"domain": "vw.wanfeng2026.dpdns.org", "upstream": "vaultwarden:80", "proxy_summary": "反向代理至 Vaultwarden 容器", "source": "mock"},
	}
}

func (m *MockCollector) Certificates() []map[string]any {
	expires := time.Now().UTC().Add(91 * 24 * time.Hour).Format(time.RFC3339)
	return []map[string]any{
		{"domain": "beszel.wanfeng2026.dpdns.org", "issuer": "Let's Encrypt", "expires_at": expires, "days_remaining": 91, "status": "valid", "source": "mock"},
		{"domain": "vw.wanfeng2026.dpdns.org", "issuer": "Let's Encrypt", "expires_at": expires, "days_remaining": 91, "status": "valid", "source": "mock"},
	}
}

func (m *MockCollector) Exposures() []map[string]any {
	return []map[string]any{
		{"port": 80, "protocol": "tcp", "layer": "host", "status": "listening", "evidence": "caddy 监听 0.0.0.0:80", "source": "mock"},
		{"port": 80, "protocol": "tcp", "layer": "host_firewall", "status": "unknown", "evidence": "未采集主机防火墙规则", "source": "mock"},
		{"port": 80, "protocol": "tcp", "layer": "docker", "status": "not_applicable", "evidence": "Caddy 使用 host 网络", "source": "mock"},
		{"port": 80, "protocol": "tcp", "layer": "oci", "status": "allowed", "evidence": "OCI 安全列表允许 Web 流量", "source": "mock"},
		{"port": 80, "protocol": "tcp", "layer": "external", "status": "unknown", "evidence": "未执行外部探测", "source": "mock"},
		{"port": 443, "protocol": "tcp", "layer": "host", "status": "listening", "evidence": "caddy 监听 0.0.0.0:443", "source": "mock"},
		{"port": 443, "protocol": "tcp", "layer": "host_firewall", "status": "unknown", "evidence": "未采集主机防火墙规则", "source": "mock"},
		{"port": 443, "protocol": "tcp", "layer": "docker", "status": "not_applicable", "evidence": "Caddy 使用 host 网络", "source": "mock"},
		{"port": 443, "protocol": "tcp", "layer": "oci", "status": "allowed", "evidence": "OCI 安全列表允许 Web 流量", "source": "mock"},
		{"port": 443, "protocol": "tcp", "layer": "external", "status": "unknown", "evidence": "未执行外部探测", "source": "mock"},
		{"port": 2080, "protocol": "tcp", "layer": "host", "status": "listening", "evidence": "sing-box 监听端口", "source": "mock"},
		{"port": 2080, "protocol": "tcp", "layer": "host_firewall", "status": "unknown", "evidence": "未采集主机防火墙规则", "source": "mock"},
		{"port": 2080, "protocol": "tcp", "layer": "docker", "status": "not_applicable", "evidence": "服务直接监听主机网络", "source": "mock"},
		{"port": 2080, "protocol": "tcp", "layer": "oci", "status": "unknown", "evidence": "未确认 OCI 入站规则", "source": "mock"},
		{"port": 2080, "protocol": "tcp", "layer": "external", "status": "unknown", "evidence": "未执行外部探测", "source": "mock"},
	}
}

func (m *MockCollector) Findings() []map[string]any {
	return []map[string]any{
		{
			"id": "iptables-input-open", "title": "iptables INPUT 链默认放行",
			"severity": "high", "status": "known_risk", "classification": "known",
			"detail": "主机 iptables INPUT 链全放行，当前主要依赖 OCI 安全列表限制入站流量。",
			"source": "mock",
		},
	}
}

func (m *MockCollector) Baselines() []map[string]any {
	return []map[string]any{
		{"port": 22, "protocol": "tcp", "purpose": "SSH", "expected": "restricted", "observed": "unknown", "source": "mock"},
		{"port": 80, "protocol": "tcp", "purpose": "HTTP", "expected": "public", "observed": "listening", "source": "mock"},
		{"port": 443, "protocol": "tcp", "purpose": "HTTPS", "expected": "public", "observed": "listening", "source": "mock"},
		{"port": 8090, "protocol": "tcp", "purpose": "Beszel", "expected": "loopback_only", "observed": "127.0.0.1", "source": "mock"},
		{"port": 18090, "protocol": "tcp", "purpose": "控制中心", "expected": "loopback_only", "observed": "127.0.0.1", "source": "mock"},
		{"port": 2080, "protocol": "tcp", "purpose": "sing-box", "expected": "review", "observed": "listening", "source": "mock"},
	}
}

func (m *MockCollector) Tasks() []map[string]any {
	return []map[string]any{
		{"id": "level-daily", "name": "每日等级任务", "schedule": "每日 00:00 Asia/Shanghai", "unit": "level-daily.service", "status": "scheduled", "source": "mock"},
	}
}

func (m *MockCollector) TaskRuns() []map[string]any {
	return []map[string]any{
		{"id": "run-2026-06-16", "task_id": "level-daily", "started_at": "2026-06-16T00:00:00+08:00", "status": "succeeded", "detail": "任务执行完成", "source": "mock"},
		{"id": "run-2026-06-15-skipped", "task_id": "level-daily", "started_at": "2026-06-15T00:00:00+08:00", "status": "skipped_locked", "detail": "已有任务持有运行锁，本次跳过", "source": "mock"},
	}
}

func (m *MockCollector) LevelGrind() LevelGrind {
	return LevelGrind{
		PanelURL: "",
		Mock:     true,
		Mode:     "mock",
		Services: []LevelService{
			{Key: "kg", Name: "酷狗音乐", Level: 10, NextLevel: 11, ProgressPercent: 80, Detail: "距 11 级还需约 39,707 分钟", Status: "running"},
			{Key: "wyy", Name: "网易云音乐", Level: 7, NextLevel: 8, ProgressPercent: 56, Detail: "本级进度正常", Status: "running"},
			{Key: "bili", Name: "哔哩哔哩", Level: 4, NextLevel: 5, ProgressPercent: 32, Detail: "本级进度正常", Status: "running"},
		},
	}
}

func (m *MockCollector) Anomalies() []map[string]any { return []map[string]any{} }

func (m *MockCollector) DataSources() []map[string]any {
	return []map[string]any{
		{"name": "mock", "status": "ok", "freshness": "fresh", "observed_at": m.observedAt, "source": "mock", "mock": true},
	}
}
