package runner

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"ansambl/internal/config"
	"ansambl/internal/discovery"
)

func sampleSnapshot() *discovery.Snapshot {
	return &discovery.Snapshot{
		Playbooks: []discovery.Playbook{
			{Path: "playbooks/site.yml", Name: "site.yml", Hosts: []string{"webservers"}},
			{Path: "playbooks/maintenance.yml", Name: "maintenance.yml", Hosts: []string{"all"}, Dangerous: true, DefaultLimit: "staging"},
		},
		Inventory: discovery.Inventory{Available: true},
		JustRecipes: []discovery.JustRecipe{
			{Name: "diag", Doc: "Run diagnostics"},
		},
		Presets: discovery.PresetsBundle{
			Project: []config.Preset{
				{ID: "project-danger-just", Name: "Danger just", Kind: "just", Recipe: "diag", Dangerous: true},
			},
		},
	}
}

func TestBuildPreviewPlaybook(t *testing.T) {
	snap := sampleSnapshot()
	res, err := BuildPreview(RunRequest{
		Kind:      "playbook",
		Playbook:  "playbooks/site.yml",
		Limit:     "webservers:!web-02",
		Tags:      []string{"config", "verify", "config"},
		SkipTags:  []string{"slow"},
		Check:     true,
		Diff:      true,
		Verbosity: 2,
		ExtraVars: map[string]string{
			"env":     "staging",
			"release": "2026.12",
		},
	}, snap)
	if err != nil {
		t.Fatalf("BuildPreview error: %v", err)
	}

	wantArgv := []string{
		"ansible-playbook",
		"playbooks/site.yml",
		"--limit", "webservers:!web-02",
		"--tags", "config,verify",
		"--skip-tags", "slow",
		"--check",
		"--diff",
		"-vv",
		"-e", `{"env":"staging","release":"2026.12"}`,
	}
	if !reflect.DeepEqual(res.Argv, wantArgv) {
		t.Fatalf("argv = %#v, want %#v", res.Argv, wantArgv)
	}
	if res.Dangerous || res.RequiresConfirmation {
		t.Fatalf("expected non-dangerous preview, got %+v", res)
	}
	if !strings.Contains(res.Command, `-e '{"env":"staging","release":"2026.12"}'`) {
		t.Fatalf("unexpected formatted command: %s", res.Command)
	}
}

func TestBuildPreviewDangerousLogic(t *testing.T) {
	snap := sampleSnapshot()

	// Dangerous playbook without --check requires confirmation.
	res, err := BuildPreview(RunRequest{
		Playbook: "playbooks/maintenance.yml",
		Check:    false,
	}, snap)
	if err != nil {
		t.Fatalf("BuildPreview error: %v", err)
	}
	if !res.Dangerous || !res.RequiresConfirmation {
		t.Fatalf("expected Dangerous=true, RequiresConfirmation=true, got %+v", res)
	}

	// Same playbook with --check does not require confirmation.
	resCheck, err := BuildPreview(RunRequest{
		Playbook: "playbooks/maintenance.yml",
		Check:    true,
	}, snap)
	if err != nil {
		t.Fatalf("BuildPreview(--check) error: %v", err)
	}
	if !resCheck.Dangerous || resCheck.RequiresConfirmation {
		t.Fatalf("expected Dangerous=true, RequiresConfirmation=false with --check, got %+v", resCheck)
	}

	// Dangerous preset on just recipe always requires confirmation.
	resJust, err := BuildPreview(RunRequest{
		Kind:     "just",
		Recipe:   "diag",
		PresetID: "project-danger-just",
		JustArgs: []string{"staging"},
	}, snap)
	if err != nil {
		t.Fatalf("BuildPreview(just) error: %v", err)
	}
	wantArgv := []string{"just", "diag", "staging"}
	if !reflect.DeepEqual(resJust.Argv, wantArgv) {
		t.Fatalf("argv = %#v, want %#v", resJust.Argv, wantArgv)
	}
	if !resJust.Dangerous || !resJust.RequiresConfirmation {
		t.Fatalf("expected dangerous just preset confirmation, got %+v", resJust)
	}
}

func TestBuildPreviewValidationErrors(t *testing.T) {
	snap := sampleSnapshot()

	cases := []struct {
		name string
		req  RunRequest
	}{
		{
			name: "unknown kind",
			req:  RunRequest{Kind: "shell"},
		},
		{
			name: "undiscovered playbook",
			req:  RunRequest{Playbook: "playbooks/other.yml"},
		},
		{
			name: "path traversal",
			req:  RunRequest{Playbook: "../etc/passwd"},
		},
		{
			name: "leading dash playbook",
			req:  RunRequest{Playbook: "--version"},
		},
		{
			name: "leading dash limit",
			req:  RunRequest{Playbook: "playbooks/site.yml", Limit: "--extra-vars"},
		},
		{
			name: "verbosity out of bounds",
			req:  RunRequest{Playbook: "playbooks/site.yml", Verbosity: 5},
		},
		{
			name: "extra_vars leading @",
			req:  RunRequest{Playbook: "playbooks/site.yml", ExtraVars: map[string]string{"file": "@/etc/passwd"}},
		},
		{
			name: "extra_vars invalid key",
			req:  RunRequest{Playbook: "playbooks/site.yml", ExtraVars: map[string]string{"bad-key": "1"}},
		},
		{
			name: "tag with comma",
			req:  RunRequest{Playbook: "playbooks/site.yml", Tags: []string{"a,b"}},
		},
		{
			name: "undiscovered just recipe",
			req:  RunRequest{Kind: "just", Recipe: "nonexistent"},
		},
		{
			name: "just arg with NUL",
			req:  RunRequest{Kind: "just", Recipe: "diag", JustArgs: []string{"bad\x00arg"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildPreview(tc.req, snap)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			var valErr *ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("expected *ValidationError, got %T: %v", err, err)
			}
		})
	}
}

func TestFormatCommandQuoting(t *testing.T) {
	got := FormatCommand([]string{"ansible-playbook", "playbooks/site.yml", "-e", `{"msg":"it's ok"}`})
	want := `ansible-playbook playbooks/site.yml -e '{"msg":"it'\''s ok"}'`
	if got != want {
		t.Fatalf("FormatCommand = %q, want %q", got, want)
	}
}
