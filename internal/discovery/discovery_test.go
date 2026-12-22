package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fakeRunner struct {
	lookPathErr map[string]error
	responses   map[string]fakeResponse
	calls       []string
}

type fakeResponse struct {
	stdout []byte
	stderr []byte
	err    error
}

func (f *fakeRunner) Run(_ context.Context, _ string, name string, args ...string) ([]byte, []byte, error) {
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, key)
	if resp, ok := f.responses[key]; ok {
		return resp.stdout, resp.stderr, resp.err
	}
	return nil, nil, exec.ErrNotFound
}

func (f *fakeRunner) LookPath(file string) (string, error) {
	if err, ok := f.lookPathErr[file]; ok {
		return "", err
	}
	return "/usr/bin/" + file, nil
}

func TestParseInventoryAllowlist(t *testing.T) {
	raw := `{
		"_meta": {
			"hostvars": {
				"web-01": {
					"ansible_host": "127.0.0.1",
					"ansible_port": 2222,
					"ansible_user": "deploy",
					"ansible_connection": "local",
					"vault_secret": "TOP_SECRET",
					"db_password": "SHOULD_NOT_APPEAR"
				}
			}
		},
		"webservers": {"hosts": ["web-01"]},
		"all": {"children": ["webservers"]}
	}`

	inv, err := parseInventoryJSON([]byte(raw))
	if err != nil {
		t.Fatalf("parseInventoryJSON error: %v", err)
	}
	if !inv.Available || len(inv.Hosts) != 1 {
		t.Fatalf("unexpected inventory: %+v", inv)
	}
	h := inv.Hosts[0]
	if h.Name != "web-01" || h.AnsibleHost != "127.0.0.1" || h.AnsiblePort != "2222" || h.AnsibleUser != "deploy" || h.AnsibleConnection != "local" {
		t.Fatalf("unexpected host metadata: %+v", h)
	}
	encoded, err := json.Marshal(inv)
	if err != nil {
		t.Fatalf("marshal inventory: %v", err)
	}
	if strings.Contains(string(encoded), "TOP_SECRET") || strings.Contains(string(encoded), "SHOULD_NOT_APPEAR") {
		t.Fatalf("secret leaked into serialized inventory: %s", string(encoded))
	}
}

func TestParseInventoryAnsible222SecretMasking(t *testing.T) {
	// ansible-core 2.22+ Secret Masking can replace unquoted numbers/booleans
	// with bare $REDACTED$ (or partial tokens like 80$REDACTED$), breaking JSON.
	raw := `{
		"_meta": {
			"hostvars": {
				"web-01": {
					"ansible_host": "{{ inventory_hostname }}.example.com",
					"ansible_port": $REDACTED$,
					"ansible_user": "deploy",
					"ansible_become_pas$REDACTED$ord": "$REDACTED$",
					"partial_port": 80$REDACTED$,
					"double_redacted": $REDACTED$$REDACTED$,
					"flag": true,
					"empty": null
				},
				"deb13$REDACTED$": {
					"ansible_host": "192.0.2.10",
					"ansible_port": 22
				}
			}
		},
		"webservers": {"hosts": ["web-01", "deb13$REDACTED$"]},
		"all": {"children": ["webservers"]}
	}`

	inv, err := parseInventoryJSON([]byte(raw))
	if err != nil {
		t.Fatalf("parseInventoryJSON failed on redacted JSON: %v", err)
	}
	if !inv.Available || len(inv.Hosts) != 2 {
		t.Fatalf("unexpected inventory: %+v", inv)
	}

	byName := make(map[string]InventoryHost, len(inv.Hosts))
	for _, h := range inv.Hosts {
		byName[h.Name] = h
	}

	web := byName["web-01"]
	if web.AnsiblePort != "$REDACTED$" || web.AnsibleUser != "deploy" {
		t.Fatalf("unexpected web-01 metadata: %+v", web)
	}
	deb := byName["deb13$REDACTED$"]
	if deb.AnsibleHost != "192.0.2.10" || deb.AnsiblePort != "22" {
		t.Fatalf("unexpected deb13 metadata: %+v", deb)
	}
}

func TestParseInventoryInvalidJSONStillErrors(t *testing.T) {
	if _, err := parseInventoryJSON([]byte("not json at all")); err == nil {
		t.Fatalf("expected error for non-JSON input")
	}
	if _, err := parseInventoryJSON([]byte(`{"broken": $REDACTED$`)); err == nil {
		t.Fatalf("expected error for truncated JSON even with $REDACTED$")
	}
}

func TestParseListTagsOutput(t *testing.T) {
	sample := `
playbook: playbooks/site.yml

  play #1 (webservers): Configure webservers	TAGS: [base]
      TASK TAGS: [config, packages, slow, verify]

  play #2 (databases): Verify DB	TAGS: []
      TASK TAGS: [config, verify]
`
	got := parseListTagsOutput(sample)
	want := []string{"base", "config", "packages", "slow", "verify"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseListTagsOutput = %v, want %v", got, want)
	}
}

func TestDiscoverGracefulDegradationAndCaching(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "playbooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	pbContent := "# Deploy app\n# Second line\n---\n- hosts: webservers\n  tasks: []\n"
	if err := os.WriteFile(filepath.Join(dir, "playbooks", "deploy.yml"), []byte(pbContent), 0o600); err != nil {
		t.Fatal(err)
	}
	// Non-playbook YAML should be ignored.
	if err := os.WriteFile(filepath.Join(dir, "requirements.yml"), []byte("- hosts: ignored\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ansible.cfg"), []byte("[defaults]\ninventory = inv.ini\nremote_user = ops\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	runner := &fakeRunner{
		lookPathErr: map[string]error{"ansible-playbook": exec.ErrNotFound},
		responses: map[string]fakeResponse{
			"ansible-inventory --list": {err: exec.ErrNotFound},
			"ansible-playbook --list-tags playbooks/deploy.yml": {
				stdout: []byte("  play #1: demo\tTAGS: []\n      TASK TAGS: [deploy, smoke]\n"),
			},
		},
	}

	svc := NewService(dir, runner)
	snap, err := svc.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover error: %v", err)
	}
	if !snap.Repo.AnsibleCfg.Found || snap.Repo.AnsibleCfg.Inventory != "inv.ini" || snap.Repo.AnsibleCfg.RemoteUser != "ops" {
		t.Fatalf("unexpected ansible.cfg parse: %+v", snap.Repo.AnsibleCfg)
	}
	if len(snap.Playbooks) != 1 || snap.Playbooks[0].Path != "playbooks/deploy.yml" {
		t.Fatalf("unexpected playbooks: %+v", snap.Playbooks)
	}
	if snap.Playbooks[0].Description != "Deploy app Second line" {
		t.Fatalf("description = %q", snap.Playbooks[0].Description)
	}
	if snap.Inventory.Available {
		t.Fatalf("expected Inventory.Available=false when binary missing")
	}
	if len(snap.Diagnostics) < 2 {
		t.Fatalf("expected diagnostics for missing tools, got %+v", snap.Diagnostics)
	}

	// Tags lookup should execute once, then hit cache.
	res1, err := svc.ListPlaybookTags(context.Background(), "playbooks/deploy.yml")
	if err != nil {
		t.Fatalf("ListPlaybookTags #1 error: %v", err)
	}
	if res1.Source != "ansible-playbook" || !reflect.DeepEqual(res1.Tags, []string{"deploy", "smoke"}) {
		t.Fatalf("unexpected tags #1: %+v", res1)
	}

	res2, err := svc.ListPlaybookTags(context.Background(), "playbooks/deploy.yml")
	if err != nil {
		t.Fatalf("ListPlaybookTags #2 error: %v", err)
	}
	if res2.Source != "cache" {
		t.Fatalf("expected cache hit on #2, got source=%q", res2.Source)
	}

	// Unknown playbook path must be rejected.
	if _, err := svc.ListPlaybookTags(context.Background(), "../etc/passwd"); err == nil {
		t.Fatalf("expected error for path traversal")
	}
}

func TestDiscoverDemoRepoRealTools(t *testing.T) {
	if _, err := exec.LookPath("ansible-inventory"); err != nil {
		t.Skip("ansible-inventory not installed")
	}
	demoDir := filepath.Join("..", "..", "examples", "demo-repo")
	svc := NewService(demoDir, nil)
	snap, err := svc.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover(demo-repo) error: %v", err)
	}
	if len(snap.Playbooks) != 3 {
		t.Fatalf("len(Playbooks) = %d, want 3", len(snap.Playbooks))
	}
	if !snap.Inventory.Available || len(snap.Inventory.Hosts) != 3 {
		t.Fatalf("unexpected demo inventory: %+v", snap.Inventory)
	}
	if snap.Repo.Justfile != "justfile" {
		t.Fatalf("Justfile = %q, want justfile", snap.Repo.Justfile)
	}
	if _, err := exec.LookPath("just"); err == nil && len(snap.JustRecipes) < 2 {
		t.Fatalf("expected demo just recipes, got %+v", snap.JustRecipes)
	}
	if _, err := exec.LookPath("ansible-playbook"); err == nil {
		tagsRes, err := svc.ListPlaybookTags(context.Background(), "playbooks/site.yml")
		if err != nil {
			t.Fatalf("ListPlaybookTags(site.yml) error: %v", err)
		}
		if tagsRes.Error != "" {
			t.Fatalf("unexpected tags error: %s", tagsRes.Error)
		}
		want := []string{"config", "packages", "slow", "verify"}
		if !reflect.DeepEqual(tagsRes.Tags, want) {
			t.Fatalf("tags = %v, want %v", tagsRes.Tags, want)
		}
	}
}

func TestFormatToolError(t *testing.T) {
	msg := formatToolError("just", errors.New("exit status 1"), []byte("line1\nline2"))
	if !strings.Contains(msg, "line1") || strings.Contains(msg, "line2") {
		t.Fatalf("unexpected formatted message: %q", msg)
	}
}
