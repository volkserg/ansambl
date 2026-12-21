package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"ansambl/internal/config"
	"ansambl/internal/discovery"
	"ansambl/internal/runner"
	"ansambl/internal/store"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	demoDir := filepath.Join("..", "..", "examples", "demo-repo")
	svc := discovery.NewService(demoDir, nil)
	st, err := store.New(demoDir, t.TempDir())
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	assets := fstest.MapFS{
		"index.html":     {Data: []byte("<!doctype html><title>ansambl</title>")},
		"assets/app.css": {Data: []byte("body{}")},
	}
	return New(Options{
		BindHost:  "127.0.0.1",
		BindPort:  8787,
		Discovery: svc,
		Store:     st,
		Assets:    assets,
	})
}

func TestSecurityMiddlewareHostValidation(t *testing.T) {
	srv := newTestServer(t)

	// Evil DNS rebinding Host must be rejected.
	req := httptest.NewRequest(http.MethodGet, "http://evil.example:8787/api/health", nil)
	req.Host = "evil.example:8787"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}

	// Wrong port on localhost must be rejected.
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:9999/api/health", nil)
	req.Host = "127.0.0.1:9999"
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong port status = %d, want 403", rec.Code)
	}

	// Valid loopback host+port succeeds.
	req = httptest.NewRequest(http.MethodGet, "http://localhost:8787/api/health", nil)
	req.Host = "localhost:8787"
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid host status = %d, want 200", rec.Code)
	}
}

func TestSecurityMiddlewareOriginAndFetchSite(t *testing.T) {
	srv := newTestServer(t)

	tests := []struct {
		name         string
		origin       string
		secFetchSite string
		wantCode     int
	}{
		{name: "missing origin", origin: "", wantCode: http.StatusForbidden},
		{name: "cross-origin", origin: "http://evil.example", wantCode: http.StatusForbidden},
		{name: "wrong port origin", origin: "http://127.0.0.1:9000", wantCode: http.StatusForbidden},
		{name: "cross-site fetch header", origin: "http://127.0.0.1:8787", secFetchSite: "cross-site", wantCode: http.StatusForbidden},
		{name: "valid same-origin", origin: "http://127.0.0.1:8787", secFetchSite: "same-origin", wantCode: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/discovery/refresh", nil)
			req.Host = "127.0.0.1:8787"
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.secFetchSite != "" {
				req.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
			}
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestDiscoveryAndTagsEndpoints(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/discovery", nil)
	req.Host = "127.0.0.1:8787"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/discovery status = %d, want 200", rec.Code)
	}
	var snap discovery.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("decode discovery snapshot: %v", err)
	}
	if snap.Repo.Name != "demo-repo" || len(snap.Playbooks) != 3 {
		t.Fatalf("unexpected snapshot: repo=%+v playbooks=%d", snap.Repo, len(snap.Playbooks))
	}

	// Missing path on tags endpoint returns 400.
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/playbooks/tags", nil)
	req.Host = "127.0.0.1:8787"
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing path status = %d, want 400", rec.Code)
	}

	// Unknown playbook path returns 400.
	req = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/playbooks/tags?path=../etc/passwd", nil)
	req.Host = "127.0.0.1:8787"
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid path status = %d, want 400", rec.Code)
	}
}

func TestPreviewEndpoint(t *testing.T) {
	srv := newTestServer(t)

	// Valid dangerous playbook without --check returns requires_confirmation=true.
	body := `{"kind":"playbook","playbook":"playbooks/maintenance.yml","limit":"staging","check":false}`
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/preview", strings.NewReader(body))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	var preview runner.PreviewResult
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if !preview.Dangerous || !preview.RequiresConfirmation {
		t.Fatalf("expected dangerous confirmation, got %+v", preview)
	}
	if preview.Command != "ansible-playbook playbooks/maintenance.yml --limit staging" {
		t.Fatalf("command = %q", preview.Command)
	}

	// Disallowed @file extra_var returns 400.
	badBody := `{"kind":"playbook","playbook":"playbooks/site.yml","extra_vars":{"f":"@/etc/passwd"}}`
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/preview", strings.NewReader(badBody))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad extra_var status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestRunLifecycleAndSSEEndpoint(t *testing.T) {
	if _, err := exec.LookPath("ansible-playbook"); err != nil {
		t.Skip("ansible-playbook not installed")
	}

	srv := newTestServer(t)

	// Unconfirmed dangerous run returns 409 Conflict.
	dangerBody := `{"kind":"playbook","playbook":"playbooks/maintenance.yml","check":false}`
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/runs", strings.NewReader(dangerBody))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("unconfirmed dangerous status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	// Start a check-mode run of site.yml.
	runBody := `{"kind":"playbook","playbook":"playbooks/site.yml","limit":"webservers","tags":["config"],"check":true}`
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/runs", strings.NewReader(runBody))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/runs status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	var startResp struct {
		Run runner.RunSummary `json:"run"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &startResp); err != nil {
		t.Fatalf("decode start response: %v", err)
	}
	if startResp.Run.ID == "" {
		t.Fatalf("expected non-empty run ID")
	}

	// Cross-origin SSE must be rejected.
	badSSE := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/runs/"+startResp.Run.ID+"/events", nil)
	badSSE.Host = "127.0.0.1:8787"
	badSSE.Header.Set("Origin", "http://evil.example")
	badRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badRec, badSSE)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin SSE status = %d, want 403", badRec.Code)
	}

	// Valid SSE streams lines, recap, and terminal status event.
	sseReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/runs/"+startResp.Run.ID+"/events", nil)
	sseReq.Host = "127.0.0.1:8787"
	sseReq.Header.Set("Referer", "http://127.0.0.1:8787/")
	sseReq.Header.Set("Sec-Fetch-Site", "same-origin")
	sseRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK {
		t.Fatalf("SSE status = %d, want 200", sseRec.Code)
	}
	stream := sseRec.Body.String()
	if !strings.Contains(stream, "event: line\n") {
		t.Fatalf("expected line events in SSE stream:\n%s", stream)
	}
	if !strings.Contains(stream, "event: recap\n") {
		t.Fatalf("expected recap event in SSE stream:\n%s", stream)
	}
	if !strings.Contains(stream, "event: status\n") || !strings.Contains(stream, `"status":"succeeded"`) {
		t.Fatalf("expected succeeded status event in SSE stream:\n%s", stream)
	}

	// Finished run must be persisted to XDG history with has_live_log=true.
	histReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/history?limit=10", nil)
	histReq.Host = "127.0.0.1:8787"
	histRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(histRec, histReq)
	if histRec.Code != http.StatusOK {
		t.Fatalf("GET /api/history status = %d, want 200", histRec.Code)
	}
	var histResp struct {
		Runs []runner.RunSummary `json:"runs"`
	}
	if err := json.Unmarshal(histRec.Body.Bytes(), &histResp); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if len(histResp.Runs) != 1 || histResp.Runs[0].ID != startResp.Run.ID || !histResp.Runs[0].HasLiveLog {
		t.Fatalf("unexpected history runs: %+v", histResp.Runs)
	}

	// Stopping an already-finished run returns 409 Conflict.
	stopReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/runs/"+startResp.Run.ID+"/stop", nil)
	stopReq.Host = "127.0.0.1:8787"
	stopReq.Header.Set("Origin", "http://127.0.0.1:8787")
	stopRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(stopRec, stopReq)
	if stopRec.Code != http.StatusConflict {
		t.Fatalf("stop finished run status = %d, want 409", stopRec.Code)
	}

	// Replay SSE with ?after=999999 returns terminal status without duplicating earlier lines.
	replayReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/runs/"+startResp.Run.ID+"/events?after=999999", nil)
	replayReq.Host = "127.0.0.1:8787"
	replayRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(replayRec, replayReq)
	if replayRec.Code != http.StatusOK {
		t.Fatalf("replay SSE status = %d, want 200", replayRec.Code)
	}
	if strings.Contains(replayRec.Body.String(), "event: line\n") {
		t.Fatalf("expected zero line events when after=999999")
	}
	if !strings.Contains(replayRec.Body.String(), "event: status\n") {
		t.Fatalf("expected terminal status event on replay")
	}

	// Unknown run ID returns 404.
	missingReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/runs/does-not-exist", nil)
	missingReq.Host = "127.0.0.1:8787"
	missingRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("missing run status = %d, want 404", missingRec.Code)
	}
}

func TestPresetsAndExportEndpoints(t *testing.T) {
	srv := newTestServer(t)

	// Saving a preset with a secret key returns 400.
	secretBody := `{"name":"Bad","kind":"playbook","playbook":"playbooks/site.yml","extra_vars":{"vault_password":"abc"}}`
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/presets", strings.NewReader(secretBody))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("secret preset status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}

	// Save valid local preset.
	validBody := `{"name":"Local check","kind":"playbook","playbook":"playbooks/site.yml","limit":"webservers","check":true}`
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8787/api/presets", strings.NewReader(validBody))
	req.Host = "127.0.0.1:8787"
	req.Header.Set("Origin", "http://127.0.0.1:8787")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("save preset status = %d, want 201 (body=%s)", rec.Code, rec.Body.String())
	}
	var saveResp struct {
		Preset config.Preset `json:"preset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saveResp); err != nil {
		t.Fatalf("decode saved preset: %v", err)
	}

	// Export saved preset by ID.
	expReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/presets/"+saveResp.Preset.ID+"/export", nil)
	expReq.Host = "127.0.0.1:8787"
	expRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK || !strings.Contains(expRec.Body.String(), "Local check") {
		t.Fatalf("export preset failed: status=%d body=%s", expRec.Code, expRec.Body.String())
	}

	// Delete local preset.
	delReq := httptest.NewRequest(http.MethodDelete, "http://127.0.0.1:8787/api/presets/"+saveResp.Preset.ID, nil)
	delReq.Host = "127.0.0.1:8787"
	delReq.Header.Set("Origin", "http://127.0.0.1:8787")
	delRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete preset status = %d, want 200 (body=%s)", delRec.Code, delRec.Body.String())
	}
}
