package main

// Docker read-only collection over the daemon unix socket (or an optional
// TCP read-only proxy). Only whitelisted GET paths are ever requested and
// every record passes a strict field-whitelist projection before it can
// reach the API: no Env, Cmd, Entrypoint, full labels, mount source paths
// or raw Inspect JSON.
//
// Risk note: a mounted docker.sock is NOT read-only just because the
// mount says :ro — anything that can write to the socket can create a
// privileged container and own the host. This code only issues GETs, but
// a compromise of this process would inherit socket access. Prefer a
// dedicated socket-proxy sidecar (GET whitelist) and point
// DOCKER_PROXY_URL at it; direct socket access is the pragmatic option
// the owner approved for this deployment.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

var dockerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

var dockerAllowedPaths = map[string]bool{
	"/containers/json": true,
	"/images/json":     true,
	"/networks":        true,
	"/volumes":         true,
	"/version":         true,
}

// dockerGET performs one whitelisted GET and returns decoded JSON plus a
// stable error code for the data-sources page ("" on success).
func (r *RealCollector) dockerGET(path string) (any, string) {
	if strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json") {
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/containers/"), "/json")
		if !dockerIDPattern.MatchString(id) {
			return nil, "invalid_id"
		}
	} else if !dockerAllowedPaths[path] {
		return nil, "path_not_allowed"
	}
	// all=1 so stopped containers are visible too.
	requestPath := path
	if path == "/containers/json" {
		requestPath = path + "?all=1"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var client *http.Client
	url := ""
	if proxy := strings.TrimSpace(r.cfg.DockerProxyURL); proxy != "" {
		client = r.client
		url = strings.TrimRight(proxy, "/") + requestPath
	} else {
		sock := strings.TrimSpace(r.cfg.DockerSocket)
		if sock == "" || strings.EqualFold(sock, "off") || strings.EqualFold(sock, "none") {
			return nil, "not_configured"
		}
		if _, err := os.Stat(sock); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, "socket_not_found"
			}
			if errors.Is(err, os.ErrPermission) {
				return nil, "permission_denied"
			}
			return nil, "socket_unavailable"
		}
		dialer := &net.Dialer{Timeout: 3 * time.Second}
		client = &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return dialer.DialContext(ctx, "unix", sock)
				},
			},
		}
		url = "http://docker" + requestPath
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "invalid_url"
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, os.ErrPermission) || strings.Contains(err.Error(), "permission denied") {
			return nil, "permission_denied"
		}
		return nil, "request_failed"
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Sprintf("http_%d", resp.StatusCode)
	}
	var body any
	dec := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		return nil, "invalid_json"
	}
	return body, ""
}

func shortID(v any) string {
	s, _ := v.(string)
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func strField(rec map[string]any, key string) string {
	s, _ := rec[key].(string)
	return s
}

func numField(rec map[string]any, key string) float64 {
	switch v := rec[key].(type) {
	case json.Number:
		f, _ := v.Float64()
		return f
	case float64:
		return v
	}
	return 0
}

var composeLabelKeys = []string{"com.docker.compose.project", "com.docker.compose.service"}

func projectLabels(v any) map[string]string {
	labels, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	safe := map[string]string{}
	for _, key := range composeLabelKeys {
		if s, ok := labels[key].(string); ok && s != "" {
			safe[key] = s
		}
	}
	if len(safe) == 0 {
		return nil
	}
	return safe
}

// projectContainerList is the strict whitelist for /containers/json rows.
func projectContainerList(rec map[string]any, observedAt string) map[string]any {
	name := ""
	if names, ok := rec["Names"].([]any); ok && len(names) > 0 {
		name = strings.TrimPrefix(fmt.Sprint(names[0]), "/")
	}
	ports := []map[string]any{}
	if rawPorts, ok := rec["Ports"].([]any); ok {
		for _, item := range rawPorts {
			p, ok := item.(map[string]any)
			if !ok {
				continue
			}
			entry := map[string]any{
				"private_port": int(numField(p, "PrivatePort")),
				"type":         strField(p, "Type"),
			}
			if pub := int(numField(p, "PublicPort")); pub > 0 {
				entry["public_port"] = pub
				entry["host_ip"] = strField(p, "IP")
				entry["summary"] = fmt.Sprintf("%s:%d->%d/%s", strField(p, "IP"), pub, entry["private_port"], entry["type"])
			} else {
				entry["summary"] = fmt.Sprintf("%d/%s", entry["private_port"], entry["type"])
			}
			ports = append(ports, entry)
		}
	}
	networks := []string{}
	if ns, ok := rec["NetworkSettings"].(map[string]any); ok {
		if nets, ok := ns["Networks"].(map[string]any); ok {
			for n := range nets {
				networks = append(networks, n)
			}
			sort.Strings(networks)
		}
	}
	labels := projectLabels(rec["Labels"])
	out := map[string]any{
		"id":          shortID(rec["Id"]),
		"name":        name,
		"image":       strField(rec, "Image"),
		"state":       strField(rec, "State"),
		"status":      strField(rec, "Status"),
		"created":     int64(numField(rec, "Created")),
		"ports":       ports,
		"networks":    networks,
		"source":      "real",
		"observed_at": observedAt,
	}
	if labels != nil {
		out["labels"] = labels
		out["compose_project"] = labels["com.docker.compose.project"]
		out["compose_service"] = labels["com.docker.compose.service"]
	}
	if h := healthFromStatus(strField(rec, "Status")); h != "" {
		out["health"] = h
	}
	return out
}

func healthFromStatus(status string) string {
	switch {
	case strings.Contains(status, "(healthy)"):
		return "healthy"
	case strings.Contains(status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(status, "(health: starting)"):
		return "starting"
	}
	return ""
}

func projectImage(rec map[string]any, observedAt string) map[string]any {
	tags := []string{}
	if raw, ok := rec["RepoTags"].([]any); ok {
		for _, t := range raw {
			if s, ok := t.(string); ok {
				tags = append(tags, s)
			}
		}
	}
	name, tag := "", ""
	if len(tags) > 0 {
		name = tags[0]
		if i := strings.LastIndex(tags[0], ":"); i > 0 {
			name, tag = tags[0][:i], tags[0][i+1:]
		}
	}
	return map[string]any{
		"id": shortID(rec["Id"]), "name": name, "tag": tag, "repo_tags": tags,
		"size_bytes": int64(numField(rec, "Size")), "created": int64(numField(rec, "Created")),
		"source": "real", "observed_at": observedAt,
	}
}

func projectNetwork(rec map[string]any, observedAt string) map[string]any {
	return map[string]any{
		"id": shortID(rec["Id"]), "name": strField(rec, "Name"),
		"driver": strField(rec, "Driver"), "scope": strField(rec, "Scope"),
		"internal": rec["Internal"] == true,
		"source":   "real", "observed_at": observedAt,
	}
}

func projectVolume(rec map[string]any, observedAt string) map[string]any {
	// Mountpoint is a host path and deliberately omitted.
	return map[string]any{
		"id": strField(rec, "Name"), "name": strField(rec, "Name"),
		"driver": strField(rec, "Driver"), "scope": strField(rec, "Scope"),
		"source": "real", "observed_at": observedAt,
	}
}
