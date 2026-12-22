package main

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcParsers(t *testing.T) {
	total, idle, ok := parseCPUStat("cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 1 2 3 4 5\n")
	if !ok || total != 1000 || idle != 850 {
		t.Fatalf("cpu stat: total=%d idle=%d ok=%v", total, idle, ok)
	}
	if pct := cpuPercent(cpuSample{total: 1000, idle: 850}, cpuSample{total: 2000, idle: 1650}); pct < 19.9 || pct > 20.1 {
		t.Fatalf("cpu percent=%v want 20", pct)
	}
	totalKB, availKB := parseMeminfo("MemTotal:       25165824 kB\nMemAvailable:   12582912 kB\n")
	if totalKB != 25165824 || availKB != 12582912 {
		t.Fatalf("meminfo: %d %d", totalKB, availKB)
	}
	rx, tx := parseNetDev("Inter-| Receive | Transmit\n lo: 100 1 0 0 0 0 0 0 200 2 0 0 0 0 0 0\n eth0: 1000 1 0 0 0 0 0 0 2000 2 0 0 0 0 0 0\n")
	if rx != 1000 || tx != 2000 {
		t.Fatalf("netdev rx=%d tx=%d", rx, tx)
	}
	if got := decodeProcAddr("0100007F", false); got != "127.0.0.1" {
		t.Fatalf("proc addr=%s", got)
	}
	if got := formatUptime(90061); got != "1 days, 1 hours" {
		t.Fatalf("uptime=%s", got)
	}
}

func TestDockerListProjectionWhitelist(t *testing.T) {
	rec := map[string]any{
		"Id": "0123456789abcdef0123456789abcdef", "Names": []any{"/vaultwarden"},
		"Image": "vaultwarden/server:latest", "State": "running", "Status": "Up 2 days (healthy)",
		"Created": json.Number("1700000000"),
		"Ports": []any{map[string]any{
			"IP": "127.0.0.1", "PrivatePort": json.Number("80"),
			"PublicPort": json.Number("8082"), "Type": "tcp",
		}},
		"Labels": map[string]any{
			"com.docker.compose.project": "core", "secret.label": "do-not-leak",
		},
		"NetworkSettings": map[string]any{"Networks": map[string]any{"bridge": map[string]any{"IPAddress": "172.17.0.2"}}},
		"Env":             []any{"SECRET=do-not-leak"},
		"Mounts":          []any{map[string]any{"Source": "/private/source"}},
	}
	out := projectContainerList(rec, "2026-12-22T00:00:00Z")
	raw, _ := json.Marshal(out)
	for _, leak := range []string{"do-not-leak", "/private/source", "172.17.0.2", "secret.label"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("projection leaked %q: %s", leak, raw)
		}
	}
	if out["name"] != "vaultwarden" || out["state"] != "running" || out["health"] != "healthy" {
		t.Fatalf("projection wrong: %v", out)
	}
	if out["id"] != "0123456789ab" {
		t.Fatalf("id not truncated: %v", out["id"])
	}
}

// fakeDockerSocket serves canned Docker API payloads on a unix socket.
func fakeDockerSocket(t *testing.T) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("docker request method=%s, want GET only", r.Method)
		}
		_, _ = w.Write([]byte(`[{"Id":"aaaaaaaabbbbcccc","Names":["/beszel"],"Image":"henrygd/beszel:0.21.2","State":"running","Status":"Up","Created":1700000000,"Ports":[{"IP":"127.0.0.1","PrivatePort":8090,"PublicPort":8090,"Type":"tcp"}],"Labels":{"com.docker.compose.project":"control","com.docker.compose.service":"beszel","private":"do-not-leak"}}]`))
	})
	mux.HandleFunc("/images/json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"Id":"sha256:0123456789abcdef","RepoTags":["henrygd/beszel:0.21.2"],"Size":12345678,"Created":1700000000}]`))
	})
	mux.HandleFunc("/volumes", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Volumes":[{"Name":"beszel-data","Driver":"local","Scope":"local","Mountpoint":"/private/mount"}]}`))
	})
	go func() { _ = http.Serve(ln, mux) }()
	t.Cleanup(func() { _ = ln.Close() })
	return sock
}

func TestRealCollectorDockerSocket(t *testing.T) {
	cfg := Config{
		CollectorMode: "real", DockerSocket: fakeDockerSocket(t),
		ProcRoot: "/proc", DiskPath: "/", LevelPanelURL: "https://panel.example.invalid/grind",
	}
	col := NewRealCollector(cfg)
	containers := col.Containers()
	if len(containers) != 1 || containers[0]["name"] != "beszel" {
		t.Fatalf("containers=%v", containers)
	}
	raw, _ := json.Marshal(containers)
	if strings.Contains(string(raw), "do-not-leak") {
		t.Fatalf("labels leaked: %s", raw)
	}
	projects := col.DockerProjects()
	if len(projects) != 1 || projects[0]["name"] != "control" || projects[0]["status"] != "running" {
		t.Fatalf("projects=%v", projects)
	}
	volumes := col.DockerVolumes()
	vraw, _ := json.Marshal(volumes)
	if strings.Contains(string(vraw), "/private/mount") {
		t.Fatalf("mountpoint leaked: %s", vraw)
	}
	if col.ListError("/docker/containers") != "" {
		t.Fatalf("unexpected docker error %q", col.ListError("/docker/containers"))
	}
	// Non-whitelisted paths and bad ids are refused before any request.
	if _, code := col.dockerGET("/containers/abc/restart"); code != "path_not_allowed" {
		t.Fatalf("restart path code=%q", code)
	}
	if _, code := col.dockerGET("/containers/../json"); code != "invalid_id" {
		t.Fatalf("traversal id code=%q", code)
	}
	// Level grind: bare URL only, no token anywhere, browser-direct.
	lg := col.LevelGrind()
	if lg.Mode != "browser_direct" || lg.Mock || len(lg.Services) != 0 {
		t.Fatalf("level grind=%+v", lg)
	}
	if strings.Contains(lg.PanelURL, "token") {
		t.Fatalf("panel url carries token: %s", lg.PanelURL)
	}
	// Tasks stay mock and labelled.
	for _, row := range col.Tasks() {
		if row["mock"] != true {
			t.Fatalf("task not labelled mock: %v", row)
		}
	}
}

func TestRealCollectorDegradesWithoutDocker(t *testing.T) {
	cfg := Config{
		CollectorMode: "real",
		DockerSocket:  filepath.Join(t.TempDir(), "missing.sock"),
		ProcRoot:      "/proc", DiskPath: "/",
	}
	col := NewRealCollector(cfg)
	if got := col.Containers(); len(got) != 0 {
		t.Fatalf("containers=%v want empty", got)
	}
	if code := col.ListError("/docker/containers"); code != "socket_not_found" {
		t.Fatalf("error code=%q want socket_not_found", code)
	}
	// Metrics still real from /proc on this machine.
	m := col.Metrics()
	if m.Mock || m.Source != "real" || m.MemoryTotalGB <= 0 || m.DiskTotalGB <= 0 {
		t.Fatalf("metrics=%+v", m)
	}
	if m.Freshness != "fresh" {
		t.Fatalf("freshness=%q", m.Freshness)
	}
	// Sites unconfigured -> empty + not_configured, no crash.
	if got := col.Sites(); len(got) != 0 || col.ListError("/network/sites") != "not_configured" {
		t.Fatalf("sites=%v err=%q", got, col.ListError("/network/sites"))
	}
	// Data sources explain beszel not_used and tasks mock.
	found := map[string]bool{}
	for _, row := range col.DataSources() {
		found[row["name"].(string)] = true
	}
	for _, name := range []string{"proc", "docker_socket", "beszel", "level_grind", "tasks"} {
		if !found[name] {
			t.Fatalf("data source %q missing", name)
		}
	}
}

func TestRealCollectorCaddyfile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Caddyfile")
	content := "beszel.example.invalid {\n\treverse_proxy 127.0.0.1:8090\n}\n\nvw.example.invalid {\n\treverse_proxy vaultwarden:80\n}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	col := NewRealCollector(Config{CollectorMode: "real", CaddyfilePath: path, DockerSocket: "off"})
	sites := col.Sites()
	if len(sites) != 2 || sites[0]["domain"] != "beszel.example.invalid" || sites[0]["upstream"] != "127.0.0.1:8090" {
		t.Fatalf("sites=%v", sites)
	}
	if got := col.Containers(); len(got) != 0 || col.ListError("/docker/containers") != "not_configured" {
		t.Fatalf("docker off: %v %q", got, col.ListError("/docker/containers"))
	}
}
