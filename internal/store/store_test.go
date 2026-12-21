package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ansambl/internal/config"
	"ansambl/internal/runner"
)

func TestStorePresetsCRUDAndSecretRejection(t *testing.T) {
	xdg := t.TempDir()
	repo := t.TempDir()

	st, err := New(repo, xdg)
	if err != nil {
		t.Fatalf("New store: %v", err)
	}

	// Secret key in extra_vars must be rejected.
	_, _, err = st.SavePreset(config.Preset{
		Name:      "Leak attempt",
		Kind:      "playbook",
		Playbook:  "playbooks/site.yml",
		ExtraVars: map[string]string{"db_password": "secret-value"},
	})
	if !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected for password key, got %v", err)
	}

	// $ANSIBLE_VAULT payload must be rejected.
	_, _, err = st.SavePreset(config.Preset{
		Name:      "Vault attempt",
		Kind:      "playbook",
		Playbook:  "playbooks/site.yml",
		ExtraVars: map[string]string{"payload": "$ANSIBLE_VAULT;1.1;AES256\ndeadbeef"},
	})
	if !errors.Is(err, ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected for vault payload, got %v", err)
	}

	// Valid preset saves and updates cleanly.
	saved, created, err := st.SavePreset(config.Preset{
		Name:      "Web check",
		Kind:      "playbook",
		Playbook:  "playbooks/site.yml",
		Limit:     "webservers",
		Check:     true,
		ExtraVars: map[string]string{"env": "staging"},
	})
	if err != nil {
		t.Fatalf("SavePreset error: %v", err)
	}
	if !created || !strings.HasPrefix(saved.ID, "local-web-check-") || saved.Source != "local" {
		t.Fatalf("unexpected saved preset: created=%v %+v", created, saved)
	}

	saved.Limit = "production"
	updated, created, err := st.SavePreset(saved)
	if err != nil {
		t.Fatalf("update SavePreset error: %v", err)
	}
	if created || updated.Limit != "production" {
		t.Fatalf("expected updated preset, got created=%v %+v", created, updated)
	}

	list, err := st.ListPresets()
	if err != nil || len(list) != 1 || list[0].Limit != "production" {
		t.Fatalf("ListPresets = %+v, err=%v", list, err)
	}

	if err := st.DeletePreset(saved.ID); err != nil {
		t.Fatalf("DeletePreset error: %v", err)
	}
	if err := st.DeletePreset(saved.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}
}

func TestStoreHistoryAppendListAndRedaction(t *testing.T) {
	xdg := t.TempDir()
	repo := t.TempDir()

	st, err := New(repo, xdg)
	if err != nil {
		t.Fatalf("New store: %v", err)
	}

	exitZero := 0
	now := time.Now().UTC()
	run1 := runner.RunSummary{
		ID:      "run-1",
		Kind:    "playbook",
		Target:  "playbooks/site.yml",
		Command: `ansible-playbook playbooks/site.yml -e '{"api_token":"DO_NOT_LEAK","env":"staging"}'`,
		Argv:    []string{"ansible-playbook", "playbooks/site.yml", "-e", `{"api_token":"DO_NOT_LEAK","env":"staging"}`},
		Request: runner.RunRequest{
			Kind:     "playbook",
			Playbook: "playbooks/site.yml",
			ExtraVars: map[string]string{
				"api_token": "DO_NOT_LEAK",
				"env":       "staging",
			},
		},
		Status:     "succeeded",
		ExitCode:   &exitZero,
		StartedAt:  now.Add(-2 * time.Second),
		DurationMs: 1200,
	}
	run2 := runner.RunSummary{
		ID:         "run-2",
		Kind:       "just",
		Target:     "diag",
		Command:    "just diag staging",
		Argv:       []string{"just", "diag", "staging"},
		Request:    runner.RunRequest{Kind: "just", Recipe: "diag", JustArgs: []string{"staging"}},
		Status:     "succeeded",
		ExitCode:   &exitZero,
		StartedAt:  now,
		DurationMs: 300,
	}

	if err := st.AppendHistory(run1); err != nil {
		t.Fatalf("AppendHistory(run1): %v", err)
	}
	if err := st.AppendHistory(run2); err != nil {
		t.Fatalf("AppendHistory(run2): %v", err)
	}

	// Verify raw file on disk contains zero occurrences of the secret.
	rawBytes, err := os.ReadFile(filepath.Join(st.Dir(), historyFileName))
	if err != nil {
		t.Fatalf("read history.jsonl: %v", err)
	}
	if strings.Contains(string(rawBytes), "DO_NOT_LEAK") {
		t.Fatalf("secret leaked to history.jsonl:\n%s", string(rawBytes))
	}
	if !strings.Contains(string(rawBytes), redactedValue) {
		t.Fatalf("expected [REDACTED] placeholder in history.jsonl:\n%s", string(rawBytes))
	}

	// Verify newest-first ordering and live log callback.
	items, err := st.ListHistory(10, func(id string) bool { return id == "run-2" })
	if err != nil {
		t.Fatalf("ListHistory: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].ID != "run-2" || !items[0].HasLiveLog {
		t.Fatalf("expected run-2 first with HasLiveLog=true, got %+v", items[0])
	}
	if items[1].ID != "run-1" || items[1].HasLiveLog {
		t.Fatalf("expected run-1 second with HasLiveLog=false, got %+v", items[1])
	}
	if items[1].Request.ExtraVars["api_token"] != redactedValue || items[1].Request.ExtraVars["env"] != "staging" {
		t.Fatalf("unexpected redacted extra_vars: %+v", items[1].Request.ExtraVars)
	}
}
