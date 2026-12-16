package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

func ProjectDockerInspect(raw map[string]any) map[string]any {
	out := make(map[string]any)
	if raw == nil {
		return out
	}

	if id, ok := raw["Id"].(string); ok && id != "" {
		if len(id) > 12 {
			out["Id"] = id[:12] + "…"
		} else {
			out["Id"] = id
		}
		sum := sha256.Sum256([]byte(id))
		out["id_summary"] = hex.EncodeToString(sum[:8])
	}
	if name, ok := raw["Name"].(string); ok {
		out["Name"] = strings.TrimPrefix(name, "/")
	}
	if state, ok := raw["State"].(map[string]any); ok {
		projected := make(map[string]any)
		if status, ok := state["Status"].(string); ok {
			projected["Status"] = status
		}
		if health, ok := state["Health"].(map[string]any); ok {
			if status, ok := health["Status"].(string); ok {
				projected["Health"] = map[string]any{"Status": status}
			}
		}
		if len(projected) > 0 {
			out["State"] = projected
		}
	}
	if image, ok := raw["Image"].(string); ok {
		out["Image"] = image
	}
	if config, ok := raw["Config"].(map[string]any); ok {
		projected := make(map[string]any)
		if image, ok := config["Image"].(string); ok {
			projected["Image"] = image
		}
		if labels, ok := config["Labels"].(map[string]any); ok {
			safe := make(map[string]string)
			for _, key := range []string{"com.docker.compose.project", "com.docker.compose.service"} {
				if value, ok := labels[key].(string); ok {
					safe[key] = value
				}
			}
			if len(safe) > 0 {
				projected["Labels"] = safe
			}
		}
		if len(projected) > 0 {
			out["Config"] = projected
		}
	}
	if ports, ok := projectDockerPorts(raw); ok {
		out["NetworkSettings"] = map[string]any{"Ports": ports}
	}
	if hostConfig, ok := raw["HostConfig"].(map[string]any); ok {
		if mode, ok := hostConfig["NetworkMode"].(string); ok {
			out["HostConfig"] = map[string]any{"NetworkMode": mode}
		}
	}
	if mounts, ok := raw["Mounts"].([]any); ok {
		projected := make([]map[string]any, 0, len(mounts))
		for _, item := range mounts {
			mount, ok := item.(map[string]any)
			if !ok {
				continue
			}
			entry := make(map[string]any)
			if value, ok := mount["Type"].(string); ok {
				entry["Type"] = value
			}
			if value, ok := mount["Destination"].(string); ok {
				entry["Destination"] = value
			}
			if value, ok := mount["RW"].(bool); ok {
				entry["RW"] = value
			}
			if len(entry) > 0 {
				projected = append(projected, entry)
			}
		}
		out["Mounts"] = projected
	}
	if value, ok := raw["Created"].(string); ok {
		out["Created"] = value
	}
	if value, ok := raw["RestartCount"].(float64); ok {
		out["RestartCount"] = value
	} else if value, ok := raw["RestartCount"].(int); ok {
		out["RestartCount"] = value
	}
	return out
}

func projectDockerPorts(raw map[string]any) ([]string, bool) {
	network, ok := raw["NetworkSettings"].(map[string]any)
	if !ok {
		return nil, false
	}
	ports, ok := network["Ports"].(map[string]any)
	if !ok {
		return nil, false
	}
	summary := make([]string, 0)
	for containerPort, value := range ports {
		if value == nil {
			continue
		}
		bindings, ok := value.([]any)
		if !ok {
			continue
		}
		for _, item := range bindings {
			binding, ok := item.(map[string]any)
			if !ok {
				continue
			}
			hostPort, ok := binding["HostPort"].(string)
			if !ok || hostPort == "" {
				continue
			}
			summary = append(summary, fmt.Sprintf("%s=>%s", containerPort, hostPort))
		}
	}
	sort.Strings(summary)
	return summary, true
}
