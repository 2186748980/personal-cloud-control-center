package main

import (
	"os"
	"strings"
)

type Config struct {
	Addr              string
	DataDir           string
	StaticDir         string
	AdminUsername     string
	AdminPassword     string
	TOTPSecret        string
	SessionSecret     string
	CollectorMode     string
	BeszelURL         string
	DockerProxyURL    string
	CaddyfilePath     string
	OperationsEnabled bool
}

func LoadConfig() Config {
	return Config{
		Addr:              envOrDefault("ADDR", envOrDefault("LISTEN_ADDR", "127.0.0.1:18090")),
		DataDir:           envOrDefault("DATA_DIR", "./data"),
		StaticDir:         os.Getenv("STATIC_DIR"),
		AdminUsername:     envOrDefault("ADMIN_USERNAME", "admin"),
		AdminPassword:     os.Getenv("ADMIN_PASSWORD"),
		TOTPSecret:        os.Getenv("TOTP_SECRET"),
		SessionSecret:     os.Getenv("SESSION_SECRET"),
		CollectorMode:     envOrDefault("COLLECTOR_MODE", "mock"),
		BeszelURL:         os.Getenv("BESZEL_URL"),
		DockerProxyURL:    os.Getenv("DOCKER_PROXY_URL"),
		CaddyfilePath:     os.Getenv("CADDYFILE_PATH"),
		OperationsEnabled: strings.EqualFold(strings.TrimSpace(os.Getenv("OPERATIONS_ENABLED")), "true"),
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
