package main

import (
	"os"
	"strings"
)

type Config struct {
	Addr          string
	DataDir       string
	StaticDir     string
	AdminUsername string
	AdminPassword string
	// SetupToken enables the one-time POST /bootstrap/setup endpoint used to
	// create the first admin from the browser (password never leaves the
	// browser/server pair). Empty disables it; remove from env after setup.
	SetupToken string
	TOTPSecret    string
	SessionSecret string
	CollectorMode string
	// BeszelURL is retained for config compatibility only. Real metrics are
	// collected from /proc: the Beszel hub API requires an authenticated
	// session (unauthenticated record lists return empty, verified
	// 2026-12-22) and MFA is pending, so the panel must not store a Beszel
	// password to scrape it.
	BeszelURL string
	// DockerSocket is the Docker daemon unix socket, read with GET-only
	// whitelist requests. "off"/"none" disables Docker collection.
	// DockerProxyURL, when set, takes precedence (TCP read-only proxy).
	DockerSocket   string
	DockerProxyURL string
	CaddyfilePath  string
	ProcRoot       string // default /proc; a read-only host /proc mount in a container
	DiskPath       string // filesystem measured for disk usage, default /
	OSReleasePath  string // default /etc/os-release
	LevelPanelURL  string // bare level-grind panel base URL, never contains the token
	// OperationsEnabled stays false in P0; even true, executors return 403.
	OperationsEnabled bool
}

func LoadConfig() Config {
	return Config{
		Addr:              envOrDefault("ADDR", envOrDefault("LISTEN_ADDR", "127.0.0.1:18090")),
		DataDir:           envOrDefault("DATA_DIR", "./data"),
		StaticDir:         os.Getenv("STATIC_DIR"),
		AdminUsername:     envOrDefault("ADMIN_USERNAME", "admin"),
		AdminPassword:     os.Getenv("ADMIN_PASSWORD"),
		SetupToken:        strings.TrimSpace(os.Getenv("SETUP_TOKEN")),
		TOTPSecret:        os.Getenv("TOTP_SECRET"),
		SessionSecret:     os.Getenv("SESSION_SECRET"),
		CollectorMode:     envOrDefault("COLLECTOR_MODE", "mock"),
		BeszelURL:         os.Getenv("BESZEL_URL"),
		DockerSocket:      envOrDefault("DOCKER_SOCKET", "/var/run/docker.sock"),
		DockerProxyURL:    os.Getenv("DOCKER_PROXY_URL"),
		CaddyfilePath:     os.Getenv("CADDYFILE_PATH"),
		ProcRoot:          envOrDefault("PROC_ROOT", "/proc"),
		DiskPath:          envOrDefault("DISK_PATH", "/"),
		OSReleasePath:     envOrDefault("OS_RELEASE_PATH", "/etc/os-release"),
		LevelPanelURL:     strings.TrimSpace(os.Getenv("LEVEL_PANEL_URL")),
		OperationsEnabled: strings.EqualFold(strings.TrimSpace(os.Getenv("OPERATIONS_ENABLED")), "true"),
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
