package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingFile(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Found {
		t.Fatalf("expected Found=false for missing %s", FileName)
	}
	if len(cfg.Presets) != 0 || len(cfg.Playbooks) != 0 {
		t.Fatalf("expected empty presets and playbooks")
	}
}

func TestLoadDemoRepo(t *testing.T) {
	demoDir := filepath.Join("..", "..", "examples", "demo-repo")
	cfg, err := Load(demoDir)
	if err != nil {
		t.Fatalf("Load(demo-repo) error: %v", err)
	}
	if !cfg.Found {
		t.Fatalf("expected Found=true")
	}
	if cfg.DefaultLimit != "all" {
		t.Fatalf("DefaultLimit = %q, want %q", cfg.DefaultLimit, "all")
	}
	pb, ok := cfg.PlaybookOverride("playbooks/maintenance.yml")
	if !ok || !pb.Dangerous || pb.DefaultLimit != "staging" {
		t.Fatalf("unexpected maintenance override: ok=%v, %+v", ok, pb)
	}
	if len(cfg.Presets) != 3 {
		t.Fatalf("len(Presets) = %d, want 3", len(cfg.Presets))
	}
	if cfg.Presets[0].Source != "project" || cfg.Presets[0].ID != "project-dry-run-site" {
		t.Fatalf("unexpected preset[0]: %+v", cfg.Presets[0])
	}
	if cfg.Presets[2].Kind != "just" || cfg.Presets[2].Recipe != "diag" {
		t.Fatalf("unexpected preset[2]: %+v", cfg.Presets[2])
	}
}

func TestLoadValidationErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{
			name:    "invalid yaml",
			content: "presets: [unclosed",
		},
		{
			name:    "playbook path traversal",
			content: "playbooks:\n  ../etc/passwd:\n    dangerous: true\n",
		},
		{
			name:    "missing preset name",
			content: "presets:\n  - playbook: playbooks/site.yml\n",
		},
		{
			name:    "invalid verbosity",
			content: "presets:\n  - name: bad\n    playbook: playbooks/site.yml\n    verbosity: 5\n",
		},
		{
			name:    "invalid kind",
			content: "presets:\n  - name: bad\n    kind: shell\n",
		},
		{
			name:    "just missing recipe",
			content: "presets:\n  - name: bad\n    kind: just\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			if _, err := Load(dir); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestExportPresetYAML(t *testing.T) {
	snippet, err := ExportPresetYAML(Preset{
		Name:        "Dry-run site",
		Description: "Check site playbook",
		Kind:        "playbook",
		Playbook:    "playbooks/site.yml",
		Limit:       "webservers",
		Tags:        []string{"config"},
		Check:       true,
		Diff:        true,
		Verbosity:   1,
		ExtraVars:   map[string]string{"env": "staging"},
	})
	if err != nil {
		t.Fatalf("ExportPresetYAML error: %v", err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(snippet), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dir)
	if err != nil {
		t.Fatalf("exported YAML failed Load(): %v\n%s", err, snippet)
	}
	if len(cfg.Presets) != 1 || cfg.Presets[0].Name != "Dry-run site" || cfg.Presets[0].Playbook != "playbooks/site.yml" {
		t.Fatalf("round-trip preset mismatch: %+v", cfg.Presets)
	}
}
