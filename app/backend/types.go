package main

// Shared API / collector types. Field names follow DESIGN-slim ch.7 and the
// overview contract agreed with the frontend.

type Envelope struct {
	Items      any    `json:"items"`
	ObservedAt string `json:"observed_at"`
	Source     string `json:"source"`
	Freshness  string `json:"freshness"`
}

type App struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Category    string           `json:"category"`
	Description string           `json:"description"`
	Status      string           `json:"status"`
	URL         *string          `json:"url"`
	Members     []map[string]any `json:"members"`
}

type TrendPoint struct {
	T      string  `json:"t"`
	CPU    float64 `json:"cpu"`
	Memory float64 `json:"memory"`
}

type Metrics struct {
	CPUPercent        float64      `json:"cpu_percent"`
	MemoryUsedGB      float64      `json:"memory_used_gb"`
	MemoryTotalGB     float64      `json:"memory_total_gb"`
	DiskUsedGB        float64      `json:"disk_used_gb"`
	DiskTotalGB       float64      `json:"disk_total_gb"`
	NetworkRxMbps     float64      `json:"network_rx_mbps"`
	NetworkTxMbps     float64      `json:"network_tx_mbps"`
	Uptime            string       `json:"uptime"`
	ContainersRunning int          `json:"containers_running"`
	ContainersTotal   int          `json:"containers_total"`
	ObservedAt        string       `json:"observed_at"`
	Source            string       `json:"source"`
	Freshness         string       `json:"freshness"`
	Trend             []TrendPoint `json:"trend"`
}

type LevelService struct {
	Key             string  `json:"key"`
	Name            string  `json:"name"`
	Level           int     `json:"level"`
	NextLevel       int     `json:"next_level"`
	ProgressPercent float64 `json:"progress_percent"`
	Detail          string  `json:"detail"`
	Status          string  `json:"status"`
}

// LevelGrind never carries the panel access token; PanelURL is the bare
// base entry only (empty until configured), the browser appends its local
// token itself. See DESIGN-slim 3.3.
type LevelGrind struct {
	Services []LevelService `json:"services"`
	PanelURL string         `json:"panel_url"`
}

// Collector is the read-only data source boundary. Implementations must
// not fabricate values: on failure they return empty/unknown with
// Freshness() reporting stale/unknown.
type Collector interface {
	Source() string
	Freshness() string
	Metrics() Metrics
	Apps() []App
	App(id string) (App, bool)
	Assets() []map[string]any
	Containers() []map[string]any
	DockerProjects() []map[string]any
	DockerImages() []map[string]any
	DockerNetworks() []map[string]any
	DockerVolumes() []map[string]any
	Host() map[string]any
	Units() []map[string]any
	Timers() []map[string]any
	Listeners() []map[string]any
	Sites() []map[string]any
	Certificates() []map[string]any
	Exposures() []map[string]any
	Findings() []map[string]any
	Baselines() []map[string]any
	Tasks() []map[string]any
	TaskRuns() []map[string]any
	LevelGrind() LevelGrind
	Anomalies() []map[string]any
	DataSources() []map[string]any
}
