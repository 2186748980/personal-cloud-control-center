package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	cfg   Config
	store *Store
	col   Collector
}

func NewServer(cfg Config, store *Store, col Collector) *Server {
	return &Server{cfg: cfg, store: store, col: col}
}

type apiError struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
		Retryable bool   `json:"retryable"`
	} `json:"error"`
}

func requestID(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Request-ID")); v != "" && len(v) <= 128 {
		return v
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return strconv.FormatInt(time.Now().UnixNano(), 16)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	var out apiError
	out.Error.Code = code
	out.Error.Message = message
	out.Error.RequestID = requestID(r)
	writeJSON(w, status, out)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	const p = "/api/v1"

	mux.HandleFunc("GET "+p+"/bootstrap/status", s.bootstrapStatus)
	mux.HandleFunc("POST "+p+"/auth/login", s.login)
	mux.HandleFunc("POST "+p+"/auth/logout", s.authenticated(s.logout))
	mux.HandleFunc("GET "+p+"/auth/me", s.authenticated(s.me))
	mux.HandleFunc("GET "+p+"/capabilities", s.authenticated(s.capabilities))
	mux.HandleFunc("GET "+p+"/overview", s.authenticated(s.overview))
	mux.HandleFunc("GET "+p+"/metrics", s.authenticated(s.metrics))
	mux.HandleFunc("GET "+p+"/preferences/dashboard", s.authenticated(s.getDashboard))
	mux.HandleFunc("PUT "+p+"/preferences/dashboard", s.authenticated(s.putDashboard))

	lists := []struct {
		path string
		get  func() []map[string]any
	}{
		{"/apps", func() []map[string]any { return appsAsMaps(s.col.Apps()) }},
		{"/assets", s.col.Assets},
		{"/docker/containers", s.col.Containers},
		{"/docker/projects", s.col.DockerProjects},
		{"/docker/images", s.col.DockerImages},
		{"/docker/networks", s.col.DockerNetworks},
		{"/docker/volumes", s.col.DockerVolumes},
		{"/system/units", s.col.Units},
		{"/system/timers", s.col.Timers},
		{"/network/listeners", s.col.Listeners},
		{"/network/sites", s.col.Sites},
		{"/network/certificates", s.col.Certificates},
		{"/network/exposures", s.col.Exposures},
		{"/security/findings", s.col.Findings},
		{"/security/baselines", s.col.Baselines},
		{"/tasks", s.col.Tasks},
		{"/task-runs", s.col.TaskRuns},
		{"/settings/data-sources", s.col.DataSources},
	}
	for _, item := range lists {
		get := item.get
		mux.HandleFunc("GET "+p+item.path, s.authenticated(func(w http.ResponseWriter, r *http.Request) {
			s.writeList(w, get())
		}))
	}
	mux.HandleFunc("GET "+p+"/security/audit", s.authenticated(s.auditList))
	mux.HandleFunc("GET "+p+"/apps/{id}", s.authenticated(s.getApp))
	mux.HandleFunc("GET "+p+"/system/host", s.authenticated(func(w http.ResponseWriter, r *http.Request) {
		s.writeObserved(w, s.col.Host())
	}))
	mux.HandleFunc("GET "+p+"/security/anchors", s.authenticated(s.anchors))
	mux.HandleFunc("GET "+p+"/settings", s.authenticated(s.settings))
	mux.HandleFunc("GET "+p+"/diagnostics", s.authenticated(s.diagnostics))

	mux.HandleFunc("POST "+p+"/docker/containers/{id}/actions", s.authenticated(s.disabledAction("docker.container.action")))
	mux.HandleFunc("POST "+p+"/system/units/{id}/actions", s.authenticated(s.disabledAction("system.unit.action")))
	mux.HandleFunc("POST "+p+"/tasks/{id}/runs", s.authenticated(s.disabledAction("task.run")))
	mux.HandleFunc("POST "+p+"/confirmations", s.authenticated(s.disabledAction("confirmation.create")))

	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, p) {
			writeError(w, r, http.StatusNotFound, "NOT_FOUND", "Not found")
			return
		}
		if strings.TrimSpace(s.cfg.StaticDir) == "" {
			if r.URL.Path == "/" {
				writeJSON(w, http.StatusOK, map[string]string{"service": "control-center", "api": p})
				return
			}
			http.NotFound(w, r)
			return
		}
		// Serve a real file when it exists inside STATIC_DIR; otherwise
		// fall back to the SPA entry. Directories never get a listing.
		static := http.Dir(s.cfg.StaticDir)
		name := filepath.Clean("/" + r.URL.Path)
		if f, err := static.Open(name); err == nil {
			info, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !info.IsDir() {
				http.FileServer(static).ServeHTTP(w, r)
				return
			}
		}
		index := filepath.Join(s.cfg.StaticDir, "index.html")
		if _, err := os.Stat(index); err != nil {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, index)
	})

	return s.middleware(mux, root)
}

func (s *Server) middleware(api, root http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)

		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			if isWriteMethod(r.Method) && !sameOriginOrXHR(r) {
				writeError(w, r, http.StatusForbidden, "CSRF_REJECTED", "Request origin could not be verified")
				return
			}
			api.ServeHTTP(w, r)
			return
		}
		root.ServeHTTP(w, r)
	})
}

func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func sameOriginOrXHR(r *http.Request) bool {
	if r.Header.Get("X-Requested-With") != "" {
		return true
	}
	raw := r.Header.Get("Origin")
	if raw == "" {
		raw = r.Header.Get("Referer")
	}
	if raw == "" {
		return false
	}
	u, err := http.NewRequest(http.MethodGet, raw, nil)
	if err != nil || u.URL.Host == "" {
		return false
	}
	return strings.EqualFold(u.URL.Host, r.Host)
}

func (s *Server) authenticated(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("pccc_session")
		if err != nil || c.Value == "" {
			writeError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "Authentication required")
			return
		}
		if _, _, ok := s.store.LookupSession(c.Value); !ok {
			writeError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "Authentication required")
			return
		}
		next(w, r)
	}
}

func (s *Server) bootstrapStatus(w http.ResponseWriter, r *http.Request) {
	initialized := false
	var n int
	if s.store != nil && s.store.db != nil {
		if err := s.store.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM users").Scan(&n); err == nil {
			initialized = n > 0
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":        initialized,
		"totp_required":      s.cfg.TOTPSecret != "",
		"operations_enabled": s.cfg.OperationsEnabled,
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
	}
	if err := decodeBody(w, r, &input); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	var id, username, role, passwordHash string
	err := s.store.db.QueryRowContext(r.Context(),
		"SELECT id, username, role, password_hash FROM users WHERE username = ?", input.Username).
		Scan(&id, &username, &role, &passwordHash)
	valid := err == nil && VerifyPassword(input.Password, passwordHash)
	if valid && s.cfg.TOTPSecret != "" {
		valid = VerifyTOTP(s.cfg.TOTPSecret, input.TOTP, time.Now())
	}
	if !valid {
		_ = s.store.Audit(input.Username, "login", "session", "failure", "", "")
		writeError(w, r, http.StatusUnauthorized, "AUTH_REQUIRED", "Invalid credentials")
		return
	}
	token, err := s.store.CreateSession(id)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to create session")
		return
	}
	secure := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{
		Name: "pccc_session", Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 12 * 60 * 60, Secure: secure,
	})
	_ = s.store.Audit(username, "login", "session", "success", "", "")
	writeJSON(w, http.StatusOK, map[string]any{"username": username, "role": role})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c, _ := r.Cookie("pccc_session")
	_, username, _ := s.store.LookupSession(c.Value)
	if c.Value != "" {
		s.store.RevokeSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name: "pccc_session", Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0),
	})
	_ = s.store.Audit(username, "logout", "session", "success", "", "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	c, _ := r.Cookie("pccc_session")
	_, username, _ := s.store.LookupSession(c.Value)
	var role string
	if s.store.db != nil {
		_ = s.store.db.QueryRowContext(r.Context(), "SELECT role FROM users WHERE username = ?", username).Scan(&role)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"username": username, "role": role, "totp_required": s.cfg.TOTPSecret != "",
		"operations_enabled": s.cfg.OperationsEnabled,
	})
}

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"operations_enabled": s.cfg.OperationsEnabled, "read_only": !s.cfg.OperationsEnabled,
		"collector_mode": s.col.Source(),
		"capabilities":   []string{"read", "dashboard", "audit"},
	})
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	apps := s.col.Apps()
	cards := make([]map[string]any, 0, len(apps))
	for _, app := range apps {
		m := valueMap(app)
		cards = append(cards, m)
	}
	anomalies := s.col.Anomalies()
	if anomalies == nil {
		anomalies = []map[string]any{}
	}
	lg := valueMap(s.col.LevelGrind())
	writeJSON(w, http.StatusOK, map[string]any{
		"health":  map[string]any{"status": "ok", "label": "运行正常"},
		"metrics": s.col.Metrics(), "anomalies": anomalies, "level_grind": lg,
		"apps": cards, "tasks": s.col.Tasks(), "observed_at": time.Now().UTC().Format(time.RFC3339),
		"source": s.col.Source(), "freshness": s.col.Freshness(),
	})
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.col.Metrics())
}

func (s *Server) writeList(w http.ResponseWriter, items []map[string]any) {
	if items == nil {
		items = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items, "observed_at": time.Now().UTC().Format(time.RFC3339),
		"source": s.col.Source(), "freshness": s.col.Freshness(),
	})
}

func (s *Server) writeObserved(w http.ResponseWriter, data any) {
	m := valueMap(data)
	m["observed_at"] = time.Now().UTC().Format(time.RFC3339)
	m["source"] = s.col.Source()
	m["freshness"] = s.col.Freshness()
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	app, ok := s.col.App(r.PathValue("id"))
	if !ok {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "Application not found")
		return
	}
	s.writeObserved(w, app)
}

func (s *Server) auditList(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListAudit(100)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to read audit log")
		return
	}
	s.writeList(w, items)
}

func (s *Server) anchors(w http.ResponseWriter, r *http.Request) {
	valid, count, head, err := s.store.VerifyAuditChain()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to verify audit chain")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chain_valid": valid, "count": count, "head_hash": head,
		"anchored": false, "anchor_status": "unanchored",
	})
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"collector_mode": s.col.Source(), "operations_enabled": s.cfg.OperationsEnabled,
		"read_only": !s.cfg.OperationsEnabled, "totp_required": s.cfg.TOTPSecret != "",
		"addr": s.cfg.Addr,
	})
}

func (s *Server) diagnostics(w http.ResponseWriter, r *http.Request) {
	dbOK := s.store != nil && s.store.db != nil && s.store.db.PingContext(r.Context()) == nil
	writeJSON(w, http.StatusOK, map[string]any{
		"version": "0.1.0", "collector_mode": s.col.Source(),
		"source": s.col.Source(), "freshness": s.col.Freshness(),
		"db_ok": dbOK, "operations_enabled": s.cfg.OperationsEnabled,
	})
}

func (s *Server) disabledAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie("pccc_session")
		_, actor, _ := s.store.LookupSession(c.Value)
		_ = s.store.Audit(actor, action, r.PathValue("id"), "permission_denied", "", "")
		writeJSON(w, http.StatusForbidden, map[string]string{
			"code": "CAPABILITY_DISABLED",
			"message": func() string {
				if !s.cfg.OperationsEnabled {
					return "Operations are disabled"
				}
				return "Action executors are not implemented"
			}(),
		})
	}
}

var defaultDashboardModules = []string{"metrics", "host", "level_grind", "apps", "tasks", "changes"}

func (s *Server) getDashboard(w http.ResponseWriter, r *http.Request) {
	var schemaVersion, revision int
	var raw string
	err := s.store.db.QueryRowContext(r.Context(),
		"SELECT schema_version, revision, modules_json FROM dashboard_layouts WHERE user_id = ?", s.userID(r)).
		Scan(&schemaVersion, &revision, &raw)
	modules := defaultDashboardModules
	if err == nil {
		_ = json.Unmarshal([]byte(raw), &modules)
		if modules == nil {
			modules = defaultDashboardModules
		}
	} else {
		schemaVersion = 1
	}
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": schemaVersion, "revision": revision, "modules": modules})
}

func (s *Server) putDashboard(w http.ResponseWriter, r *http.Request) {
	var input struct {
		SchemaVersion int      `json:"schema_version"`
		Revision      int      `json:"revision"`
		Modules       []string `json:"modules"`
	}
	if err := decodeBody(w, r, &input); err != nil {
		writeDecodeError(w, r, err)
		return
	}
	if input.SchemaVersion != 1 || input.Modules == nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Invalid dashboard layout")
		return
	}
	userID := s.userID(r)
	data, _ := json.Marshal(input.Modules)
	now := time.Now().Unix()
	var next int
	if input.Revision == 0 {
		// First save: insert only; an existing row means the client is stale.
		_, err := s.store.db.ExecContext(r.Context(),
			"INSERT INTO dashboard_layouts(user_id, schema_version, revision, modules_json, updated_at) VALUES(?, ?, 1, ?, ?)",
			userID, input.SchemaVersion, string(data), now)
		if err != nil {
			writeError(w, r, http.StatusConflict, "VERSION_CONFLICT", "Dashboard revision conflict")
			return
		}
		next = 1
	} else {
		// Atomic compare-and-swap on revision.
		res, err := s.store.db.ExecContext(r.Context(),
			"UPDATE dashboard_layouts SET schema_version=?, revision=revision+1, modules_json=?, updated_at=? WHERE user_id=? AND revision=?",
			input.SchemaVersion, string(data), now, userID, input.Revision)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "Unable to save dashboard")
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			writeError(w, r, http.StatusConflict, "VERSION_CONFLICT", "Dashboard revision conflict")
			return
		}
		next = input.Revision + 1
	}
	c, _ := r.Cookie("pccc_session")
	_, actor, _ := s.store.LookupSession(c.Value)
	_ = s.store.Audit(actor, "dashboard.update", "dashboard", "success", "", "")
	writeJSON(w, http.StatusOK, map[string]any{"schema_version": input.SchemaVersion, "revision": next, "modules": input.Modules})
}

func (s *Server) userID(r *http.Request) string {
	c, _ := r.Cookie("pccc_session")
	id, _, _ := s.store.LookupSession(c.Value)
	return id
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("trailing request data")
	}
	return nil
}

func appsAsMaps(apps []App) []map[string]any {
	out := make([]map[string]any, 0, len(apps))
	for _, app := range apps {
		out = append(out, valueMap(app))
	}
	return out
}

func valueMap(v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(b, &out) != nil || out == nil {
		out = map[string]any{}
	}
	return out
}

func writeDecodeError(w http.ResponseWriter, r *http.Request, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeError(w, r, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "Request body exceeds 64KiB")
		return
	}
	writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request body")
}
