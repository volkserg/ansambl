package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ansambl/internal/config"
	"ansambl/internal/discovery"
	"ansambl/internal/runner"
	"ansambl/internal/store"
	"ansambl/web"
)

// Version is the application version reported by /api/health and --version.
// It can be overridden at build time with -ldflags "-X ansambl/internal/server.Version=...".
var Version = "0.1.0"

// Options configures the HTTP server.
type Options struct {
	BindHost  string
	BindPort  int
	Discovery *discovery.Service
	Runner    *runner.Manager
	Store     *store.Store
	Assets    fs.FS
}

// Server serves the ansambl HTTP API and embedded web UI.
type Server struct {
	opts         Options
	allowedHosts map[string]struct{}
	mux          *http.ServeMux
	handler      http.Handler
}

// New constructs a configured HTTP Server.
func New(opts Options) *Server {
	assetsFS := opts.Assets
	if assetsFS == nil {
		assetsFS = web.Assets
	}
	opts.Assets = assetsFS

	if opts.Runner == nil && opts.Discovery != nil {
		opts.Runner = runner.NewManager(opts.Discovery.RepoDir())
	}
	if opts.Store != nil && opts.Runner != nil {
		st := opts.Store
		opts.Runner.SetOnFinish(func(summary runner.RunSummary) {
			_ = st.AppendHistory(summary)
		})
	}

	s := &Server{
		opts:         opts,
		allowedHosts: buildAllowedHosts(opts.BindHost, opts.BindPort),
		mux:          http.NewServeMux(),
	}
	s.routes()
	s.handler = s.withSecurityHeaders(s.mux)
	return s
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.handler
}

func (s *Server) routes() {
	s.mux.Handle("GET /api/health", s.guardAPI(http.HandlerFunc(s.handleHealth)))
	s.mux.Handle("GET /api/discovery", s.guardAPI(http.HandlerFunc(s.handleDiscovery)))
	s.mux.Handle("POST /api/discovery/refresh", s.guardAPI(http.HandlerFunc(s.handleDiscoveryRefresh)))
	s.mux.Handle("GET /api/playbooks/tags", s.guardAPI(http.HandlerFunc(s.handlePlaybookTags)))
	s.mux.Handle("POST /api/preview", s.guardAPI(http.HandlerFunc(s.handlePreview)))
	s.mux.Handle("POST /api/runs", s.guardAPI(http.HandlerFunc(s.handleStartRun)))
	s.mux.Handle("GET /api/runs/active", s.guardAPI(http.HandlerFunc(s.handleActiveRun)))
	s.mux.Handle("GET /api/runs/{id}", s.guardAPI(http.HandlerFunc(s.handleGetRun)))
	s.mux.Handle("GET /api/runs/{id}/events", s.guardAPI(http.HandlerFunc(s.handleRunEvents)))
	s.mux.Handle("POST /api/runs/{id}/stop", s.guardAPI(http.HandlerFunc(s.handleStopRun)))
	s.mux.Handle("GET /api/history", s.guardAPI(http.HandlerFunc(s.handleHistory)))
	s.mux.Handle("GET /api/presets", s.guardAPI(http.HandlerFunc(s.handleListPresets)))
	s.mux.Handle("POST /api/presets", s.guardAPI(http.HandlerFunc(s.handleSavePreset)))
	s.mux.Handle("POST /api/presets/export", s.guardAPI(http.HandlerFunc(s.handleExportPresetPayload)))
	s.mux.Handle("GET /api/presets/{id}/export", s.guardAPI(http.HandlerFunc(s.handleExportPresetByID)))
	s.mux.Handle("DELETE /api/presets/{id}", s.guardAPI(http.HandlerFunc(s.handleDeletePreset)))

	fileServer := http.FileServerFS(s.opts.Assets)
	s.mux.Handle("GET /assets/", fileServer)
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(s.opts.Assets, "index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "assets_unavailable", "web UI assets unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"version":   Version,
		"repo_name": s.opts.Discovery.RepoName(),
		"repo_dir":  s.opts.Discovery.RepoDir(),
	})
}

func (s *Server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	snap, err := s.opts.Discovery.Discover(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "discovery_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.withLocalPresets(snap))
}

func (s *Server) handleDiscoveryRefresh(w http.ResponseWriter, r *http.Request) {
	snap, err := s.opts.Discovery.Refresh(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "discovery_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.withLocalPresets(snap))
}

func (s *Server) handlePlaybookTags(w http.ResponseWriter, r *http.Request) {
	relPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if relPath == "" {
		writeError(w, http.StatusBadRequest, "missing_path", "query parameter 'path' is required")
		return
	}
	res, err := s.opts.Discovery.ListPlaybookTags(r.Context(), relPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_playbook", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var req runner.RunRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	snap, err := s.opts.Discovery.Discover(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "discovery_failed", err.Error())
		return
	}

	preview, err := runner.BuildPreview(req, s.withLocalPresets(snap))
	if err != nil {
		var valErr *runner.ValidationError
		if errors.As(err, &valErr) {
			writeError(w, http.StatusBadRequest, "invalid_request", valErr.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, "preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var req runner.RunRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	snap, err := s.opts.Discovery.Discover(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "discovery_failed", err.Error())
		return
	}

	summary, err := s.opts.Runner.Start(req, s.withLocalPresets(snap))
	if err != nil {
		var valErr *runner.ValidationError
		switch {
		case errors.As(err, &valErr):
			writeError(w, http.StatusBadRequest, "invalid_request", valErr.Message)
		case errors.Is(err, runner.ErrBusy):
			writeError(w, http.StatusConflict, "run_busy", err.Error())
		case errors.Is(err, runner.ErrDangerousUnconfirmed):
			writeError(w, http.StatusConflict, "confirmation_required", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "run_start_failed", err.Error())
		}
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"run": summary})
}

func (s *Server) handleActiveRun(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"run": s.opts.Runner.Active(),
	})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	summary, lines, ok := s.opts.Runner.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, "run_not_found", "run not found in live buffer")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":   summary,
		"lines": lines,
	})
}

func (s *Server) handleStopRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	force := strings.EqualFold(r.URL.Query().Get("force"), "true") || r.URL.Query().Get("force") == "1"

	summary, err := s.opts.Runner.Stop(id, force)
	if err != nil {
		switch {
		case errors.Is(err, runner.ErrNotFound):
			writeError(w, http.StatusNotFound, "run_not_found", err.Error())
		case errors.Is(err, runner.ErrNotRunning):
			writeError(w, http.StatusConflict, "run_not_running", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "stop_failed", err.Error())
		}
		return
	}

	sigName := "SIGINT"
	if force {
		sigName = "SIGKILL"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":    summary,
		"signal": sigName,
	})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	if s.opts.Store == nil {
		writeJSON(w, http.StatusOK, map[string]any{"runs": []runner.RunSummary{}})
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	runs, err := s.opts.Store.ListHistory(limit, s.opts.Runner.HasLiveLog)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "history_read_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleListPresets(w http.ResponseWriter, r *http.Request) {
	snap, err := s.opts.Discovery.Discover(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "discovery_failed", err.Error())
		return
	}
	enriched := s.withLocalPresets(snap)
	writeJSON(w, http.StatusOK, map[string]any{
		"project": enriched.Presets.Project,
		"local":   enriched.Presets.Local,
	})
}

func (s *Server) handleSavePreset(w http.ResponseWriter, r *http.Request) {
	if s.opts.Store == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "local storage is unavailable")
		return
	}
	var preset config.Preset
	if err := decodeJSONBody(w, r, &preset); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	saved, created, err := s.opts.Store.SavePreset(preset)
	if err != nil {
		if errors.Is(err, store.ErrSecretDetected) {
			writeError(w, http.StatusBadRequest, "secret_detected", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_preset", err.Error())
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"preset": saved})
}

func (s *Server) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	if s.opts.Store == nil {
		writeError(w, http.StatusServiceUnavailable, "store_unavailable", "local storage is unavailable")
		return
	}
	id := r.PathValue("id")
	if err := s.opts.Store.DeletePreset(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "preset_not_found", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "preset_delete_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleExportPresetByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var found *config.Preset

	if s.opts.Store != nil {
		if p, ok, err := s.opts.Store.GetPreset(id); err == nil && ok {
			found = &p
		}
	}
	if found == nil {
		if snap, err := s.opts.Discovery.Discover(r.Context()); err == nil {
			for i := range snap.Presets.Project {
				if snap.Presets.Project[i].ID == id {
					p := snap.Presets.Project[i]
					found = &p
					break
				}
			}
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "preset_not_found", "preset not found")
		return
	}
	if err := store.CheckPresetSecrets(*found); err != nil {
		writeError(w, http.StatusBadRequest, "secret_detected", err.Error())
		return
	}
	snippet, err := config.ExportPresetYAML(*found)
	if err != nil {
		writeError(w, http.StatusBadRequest, "export_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": snippet})
}

func (s *Server) handleExportPresetPayload(w http.ResponseWriter, r *http.Request) {
	var preset config.Preset
	if err := decodeJSONBody(w, r, &preset); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := store.CheckPresetSecrets(preset); err != nil {
		writeError(w, http.StatusBadRequest, "secret_detected", err.Error())
		return
	}
	snippet, err := config.ExportPresetYAML(preset)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_preset", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": snippet})
}

func (s *Server) withLocalPresets(snap *discovery.Snapshot) *discovery.Snapshot {
	if snap == nil {
		return nil
	}
	copySnap := *snap
	copySnap.Presets = discovery.PresetsBundle{
		Project: snap.Presets.Project,
		Local:   []config.Preset{},
	}
	if s.opts.Store != nil {
		if local, err := s.opts.Store.ListPresets(); err == nil && local != nil {
			copySnap.Presets.Local = local
		}
	}
	return &copySnap
}

func (s *Server) handleRunEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	afterSeq := parseAfterSeq(r)

	backlog, recap, terminal, ch, cancel, err := s.opts.Runner.Subscribe(id, afterSeq)
	if err != nil {
		if errors.Is(err, runner.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run_not_found", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "subscribe_failed", err.Error())
		return
	}
	defer cancel()

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	for _, line := range backlog {
		if err := writeSSEEvent(w, "line", line.Seq, line); err != nil {
			return
		}
	}
	if recap != nil {
		if err := writeSSEEvent(w, "recap", 0, recap); err != nil {
			return
		}
	}
	if terminal != nil {
		_ = writeSSEEvent(w, "status", 0, terminal)
		_ = rc.Flush()
		return
	}
	_ = rc.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			_ = rc.Flush()
		case evt, ok := <-ch:
			if !ok {
				return
			}
			if err := writeSSEEvent(w, evt.Type, evt.ID, evt.Payload); err != nil {
				return
			}
			_ = rc.Flush()
			if evt.Type == "status" {
				return
			}
		}
	}
}

func parseAfterSeq(r *http.Request) int64 {
	var after int64
	if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > after {
			after = n
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > after {
			after = n
		}
	}
	return after
}

func writeSSEEvent(w io.Writer, eventName string, id int64, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\n", eventName); err != nil {
		return err
	}
	if id > 0 {
		if _, err := fmt.Fprintf(w, "id: %d\n", id); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", data)
	return err
}

const maxJSONBodyBytes = 1 << 20

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func (s *Server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; img-src 'self' data:; connect-src 'self'")
		next.ServeHTTP(w, r)
	})
}

// guardAPI enforces Host, Origin, Referer, and Sec-Fetch-Site checks on /api/* endpoints.
func (s *Server) guardAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isAllowedHost(r.Host) {
			writeError(w, http.StatusForbidden, "invalid_host", "request Host header is not allowed")
			return
		}

		isMutating := r.Method == http.MethodPost ||
			r.Method == http.MethodPut ||
			r.Method == http.MethodPatch ||
			r.Method == http.MethodDelete
		isSSE := strings.HasSuffix(r.URL.Path, "/events")

		if isMutating {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin == "" || !s.isAllowedOrigin(origin) {
				writeError(w, http.StatusForbidden, "invalid_origin", "valid local Origin header is required")
				return
			}
			if secSite := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); secSite != "" && secSite != "same-origin" {
				writeError(w, http.StatusForbidden, "invalid_fetch_site", "cross-origin requests are not allowed")
				return
			}
		} else if isSSE {
			if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
				if !s.isAllowedOrigin(origin) {
					writeError(w, http.StatusForbidden, "invalid_origin", "Origin header is not allowed")
					return
				}
			} else if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
				if !s.isAllowedOrigin(ref) {
					writeError(w, http.StatusForbidden, "invalid_referer", "Referer header is not allowed")
					return
				}
			}
			if secSite := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); secSite != "" && secSite != "same-origin" {
				writeError(w, http.StatusForbidden, "invalid_fetch_site", "cross-origin SSE requests are not allowed")
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) isAllowedHost(host string) bool {
	normalized := strings.ToLower(strings.TrimSpace(host))
	if normalized == "" {
		return false
	}
	_, ok := s.allowedHosts[normalized]
	return ok
}

func (s *Server) isAllowedOrigin(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return s.isAllowedHost(u.Host)
}

func buildAllowedHosts(bindHost string, bindPort int) map[string]struct{} {
	allowed := make(map[string]struct{})
	portStr := strconv.Itoa(bindPort)

	add := func(host string) {
		h := strings.ToLower(strings.TrimSpace(host))
		if h == "" {
			return
		}
		allowed[strings.ToLower(net.JoinHostPort(h, portStr))] = struct{}{}
		if bindPort == 80 || bindPort == 443 {
			allowed[h] = struct{}{}
		}
	}

	add(bindHost)
	if IsLoopbackAddr(bindHost) || bindHost == "0.0.0.0" || bindHost == "::" || bindHost == "" {
		add("127.0.0.1")
		add("localhost")
		add("::1")
	}

	return allowed
}

// IsLoopbackAddr reports whether addr resolves to a loopback literal or localhost.
func IsLoopbackAddr(addr string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(addr))
	if trimmed == "localhost" {
		return true
	}
	ip := net.ParseIP(trimmed)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{
		"error": message,
		"code":  code,
	})
}
