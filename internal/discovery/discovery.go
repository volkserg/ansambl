package discovery

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.yaml.in/yaml/v4"

	"ansambl/internal/config"
)

const defaultCommandTimeout = 20 * time.Second

// CmdRunner executes external binaries with explicit argv slices.
type CmdRunner interface {
	Run(ctx context.Context, dir string, name string, args ...string) (stdout, stderr []byte, err error)
	LookPath(file string) (string, error)
}

// ExecRunner is the default CmdRunner backed by os/exec.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func (ExecRunner) LookPath(file string) (string, error) {
	return exec.LookPath(file)
}

// RepoInfo summarizes the inspected repository and ansible.cfg metadata.
type RepoInfo struct {
	Name       string     `json:"name"`
	Dir        string     `json:"dir"`
	AnsibleCfg AnsibleCfg `json:"ansible_cfg"`
	Justfile   string     `json:"justfile,omitempty"`
}

// AnsibleCfg holds selected [defaults] values parsed from ansible.cfg.
type AnsibleCfg struct {
	Found      bool   `json:"found"`
	Path       string `json:"path,omitempty"`
	Inventory  string `json:"inventory,omitempty"`
	RolesPath  string `json:"roles_path,omitempty"`
	RemoteUser string `json:"remote_user,omitempty"`
}

// Playbook represents a discovered Ansible playbook file.
type Playbook struct {
	Path         string   `json:"path"`
	Name         string   `json:"name"`
	Description  string   `json:"description,omitempty"`
	Hosts        []string `json:"hosts"`
	Dangerous    bool     `json:"dangerous"`
	DefaultLimit string   `json:"default_limit,omitempty"`
}

// Inventory represents the sanitized live Ansible inventory.
type Inventory struct {
	Available bool             `json:"available"`
	Groups    []InventoryGroup `json:"groups"`
	Hosts     []InventoryHost  `json:"hosts"`
}

// InventoryGroup describes a group from ansible-inventory --list.
type InventoryGroup struct {
	Name     string   `json:"name"`
	Hosts    []string `json:"hosts"`
	Children []string `json:"children"`
}

// InventoryHost contains strictly allowlisted metadata for an inventory host.
type InventoryHost struct {
	Name              string   `json:"name"`
	Groups            []string `json:"groups"`
	AnsibleHost       string   `json:"ansible_host,omitempty"`
	AnsiblePort       string   `json:"ansible_port,omitempty"`
	AnsibleUser       string   `json:"ansible_user,omitempty"`
	AnsibleConnection string   `json:"ansible_connection,omitempty"`
}

// JustRecipe describes a recipe parsed from just --dump --dump-format json.
type JustRecipe struct {
	Name       string          `json:"name"`
	Doc        string          `json:"doc,omitempty"`
	Private    bool            `json:"private"`
	Parameters []JustParameter `json:"parameters"`
}

// JustParameter describes a single parameter of a just recipe.
type JustParameter struct {
	Name    string `json:"name"`
	Default string `json:"default,omitempty"`
	Kind    string `json:"kind"`
}

// PresetsBundle groups project presets (.ansambl.yml) and local XDG presets.
type PresetsBundle struct {
	Project []config.Preset `json:"project"`
	Local   []config.Preset `json:"local"`
}

// Diagnostic reports non-fatal warnings or errors encountered during discovery.
type Diagnostic struct {
	Level   string `json:"level"` // "info" | "warning" | "error"
	Source  string `json:"source"`
	Message string `json:"message"`
}

// Snapshot is the JSON response payload for GET /api/discovery.
type Snapshot struct {
	Repo        RepoInfo       `json:"repo"`
	Config      *config.Config `json:"config"`
	Playbooks   []Playbook     `json:"playbooks"`
	Inventory   Inventory      `json:"inventory"`
	JustRecipes []JustRecipe   `json:"just_recipes"`
	Presets     PresetsBundle  `json:"presets"`
	Diagnostics []Diagnostic   `json:"diagnostics"`
}

// TagsResult is the JSON response payload for GET /api/playbooks/tags.
type TagsResult struct {
	Path   string   `json:"path"`
	Tags   []string `json:"tags"`
	Source string   `json:"source"` // "cache" | "ansible-playbook"
	Error  string   `json:"error,omitempty"`
}

type tagsCacheKey struct {
	path            string
	playbookMtime   int64
	ansibleCfgMtime int64
}

// Service performs zero-config discovery and caches lazy tag lookups.
type Service struct {
	repoDir string
	runner  CmdRunner
	timeout time.Duration

	mu        sync.RWMutex
	snapshot  *Snapshot
	tagsCache map[tagsCacheKey][]string
}

// NewService constructs a discovery Service for repoDir.
func NewService(repoDir string, runner CmdRunner) *Service {
	if runner == nil {
		runner = ExecRunner{}
	}
	absDir, err := filepath.Abs(repoDir)
	if err == nil {
		repoDir = absDir
	}
	return &Service{
		repoDir:   repoDir,
		runner:    runner,
		timeout:   defaultCommandTimeout,
		tagsCache: make(map[tagsCacheKey][]string),
	}
}

// RepoDir returns the normalized repository directory path.
func (s *Service) RepoDir() string {
	return s.repoDir
}

// RepoName returns the display name of the repository.
func (s *Service) RepoName() string {
	return filepath.Base(s.repoDir)
}

// Discover returns a cached snapshot when available, or performs discovery.
func (s *Service) Discover(ctx context.Context) (*Snapshot, error) {
	s.mu.RLock()
	cached := s.snapshot
	s.mu.RUnlock()
	if cached != nil {
		return cached, nil
	}
	return s.Refresh(ctx)
}

// Refresh clears in-memory caches and runs a full discovery pass.
func (s *Service) Refresh(ctx context.Context) (*Snapshot, error) {
	s.mu.Lock()
	s.snapshot = nil
	s.tagsCache = make(map[tagsCacheKey][]string)
	s.mu.Unlock()

	snap := s.collect(ctx)

	s.mu.Lock()
	s.snapshot = snap
	s.mu.Unlock()

	return snap, nil
}

// ListPlaybookTags lazily queries `ansible-playbook --list-tags` with mtime-based caching.
func (s *Service) ListPlaybookTags(ctx context.Context, relPath string) (*TagsResult, error) {
	clean, err := sanitizeRelPath(relPath)
	if err != nil {
		return nil, err
	}

	snap, err := s.Discover(ctx)
	if err != nil {
		return nil, err
	}
	if !hasPlaybook(snap.Playbooks, clean) {
		return nil, fmt.Errorf("playbook %q is not in discovered playbooks", clean)
	}

	pbMtime := fileMtimeNano(filepath.Join(s.repoDir, filepath.FromSlash(clean)))
	cfgMtime := fileMtimeNano(filepath.Join(s.repoDir, "ansible.cfg"))
	key := tagsCacheKey{
		path:            clean,
		playbookMtime:   pbMtime,
		ansibleCfgMtime: cfgMtime,
	}

	s.mu.RLock()
	if tags, ok := s.tagsCache[key]; ok {
		s.mu.RUnlock()
		return &TagsResult{
			Path:   clean,
			Tags:   append([]string{}, tags...),
			Source: "cache",
		}, nil
	}
	s.mu.RUnlock()

	runCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	stdout, stderr, runErr := s.runner.Run(runCtx, s.repoDir, "ansible-playbook", "--list-tags", clean)
	if runErr != nil {
		msg := formatToolError("ansible-playbook --list-tags", runErr, stderr)
		return &TagsResult{
			Path:   clean,
			Tags:   []string{},
			Source: "ansible-playbook",
			Error:  msg,
		}, nil
	}

	tags := parseListTagsOutput(string(stdout))

	s.mu.Lock()
	s.tagsCache[key] = tags
	s.mu.Unlock()

	return &TagsResult{
		Path:   clean,
		Tags:   append([]string{}, tags...),
		Source: "ansible-playbook",
	}, nil
}

func (s *Service) collect(ctx context.Context) *Snapshot {
	diags := make([]Diagnostic, 0)

	ansibleCfg := parseAnsibleCfg(s.repoDir)

	cfg, cfgErr := config.Load(s.repoDir)
	if cfgErr != nil {
		diags = append(diags, Diagnostic{
			Level:   "error",
			Source:  config.FileName,
			Message: cfgErr.Error(),
		})
		cfg = &config.Config{
			Playbooks: map[string]config.PlaybookConfig{},
			Presets:   []config.Preset{},
		}
	}

	if _, err := s.runner.LookPath("ansible-playbook"); err != nil {
		diags = append(diags, Diagnostic{
			Level:   "warning",
			Source:  "ansible-playbook",
			Message: "ansible-playbook binary not found in PATH; tag discovery and playbook runs will be unavailable.",
		})
	}

	playbooks, pbDiags := scanPlaybooks(s.repoDir, cfg)
	diags = append(diags, pbDiags...)

	inv, invDiag := s.loadInventory(ctx)
	if invDiag != nil {
		diags = append(diags, *invDiag)
	}

	justfileName := detectJustfile(s.repoDir)
	justRecipes, justDiag := s.loadJustRecipes(ctx, justfileName)
	if justDiag != nil {
		diags = append(diags, *justDiag)
	}

	projectPresets := make([]config.Preset, len(cfg.Presets))
	copy(projectPresets, cfg.Presets)

	return &Snapshot{
		Repo: RepoInfo{
			Name:       s.RepoName(),
			Dir:        s.repoDir,
			AnsibleCfg: ansibleCfg,
			Justfile:   justfileName,
		},
		Config:      cfg,
		Playbooks:   playbooks,
		Inventory:   inv,
		JustRecipes: justRecipes,
		Presets: PresetsBundle{
			Project: projectPresets,
			Local:   []config.Preset{},
		},
		Diagnostics: diags,
	}
}

func parseAnsibleCfg(repoDir string) AnsibleCfg {
	fullPath := filepath.Join(repoDir, "ansible.cfg")
	f, err := os.Open(fullPath)
	if err != nil {
		return AnsibleCfg{}
	}
	defer f.Close()

	res := AnsibleCfg{
		Found: true,
		Path:  "ansible.cfg",
	}

	inDefaults := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			inDefaults = section == "defaults"
			continue
		}
		if !inDefaults {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(stripInlineComment(v))
		switch key {
		case "inventory":
			res.Inventory = val
		case "roles_path":
			res.RolesPath = val
		case "remote_user":
			res.RemoteUser = val
		}
	}
	return res
}

func stripInlineComment(s string) string {
	for i := 0; i < len(s); i++ {
		if (s[i] == '#' || s[i] == ';') && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

func scanPlaybooks(repoDir string, cfg *config.Config) ([]Playbook, []Diagnostic) {
	candidates := make([]string, 0)
	diags := make([]Diagnostic, 0)

	addYAMLFiles := func(subDir string) {
		dirPath := repoDir
		if subDir != "" {
			dirPath = filepath.Join(repoDir, subDir)
		}
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !isYAMLFile(name) {
				continue
			}
			if subDir == "" && isExcludedRootYAML(name) {
				continue
			}
			rel := name
			if subDir != "" {
				rel = path.Join(subDir, name)
			}
			candidates = append(candidates, rel)
		}
	}

	addYAMLFiles("playbooks")
	addYAMLFiles("")

	sort.Strings(candidates)

	playbooks := make([]Playbook, 0, len(candidates))
	for _, rel := range candidates {
		fullPath := filepath.Join(repoDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(fullPath)
		if err != nil {
			diags = append(diags, Diagnostic{
				Level:   "warning",
				Source:  rel,
				Message: fmt.Sprintf("unable to read %s: %v", rel, err),
			})
			continue
		}

		hosts, ok := extractPlaybookHosts(data)
		if !ok {
			continue
		}

		pb := Playbook{
			Path:        rel,
			Name:        path.Base(rel),
			Description: extractLeadingComments(data),
			Hosts:       hosts,
		}
		if override, exists := cfg.PlaybookOverride(rel); exists {
			pb.Dangerous = override.Dangerous
			pb.DefaultLimit = override.DefaultLimit
		}
		playbooks = append(playbooks, pb)
	}

	return playbooks, diags
}

func isYAMLFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml")
}

func isExcludedRootYAML(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case ".ansambl.yml", ".ansambl.yaml",
		"requirements.yml", "requirements.yaml",
		"galaxy.yml", "galaxy.yaml":
		return true
	}
	return strings.HasPrefix(lower, "docker-compose")
}

func extractPlaybookHosts(data []byte) ([]string, bool) {
	var doc any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false
	}
	plays, ok := doc.([]any)
	if !ok || len(plays) == 0 {
		return nil, false
	}

	seen := make(map[string]struct{})
	hosts := make([]string, 0)
	matchedPlay := false

	for _, item := range plays {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		rawHosts, exists := m["hosts"]
		if !exists {
			continue
		}
		matchedPlay = true
		switch v := rawHosts.(type) {
		case string:
			h := strings.TrimSpace(v)
			if h != "" {
				if _, dup := seen[h]; !dup {
					seen[h] = struct{}{}
					hosts = append(hosts, h)
				}
			}
		case []any:
			for _, elem := range v {
				if s, ok := elem.(string); ok {
					h := strings.TrimSpace(s)
					if h != "" {
						if _, dup := seen[h]; !dup {
							seen[h] = struct{}{}
							hosts = append(hosts, h)
						}
					}
				}
			}
		}
	}

	if !matchedPlay {
		return nil, false
	}
	return hosts, true
}

func extractLeadingComments(data []byte) string {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	lines := make([]string, 0, 4)
	for scanner.Scan() {
		trimmed := strings.TrimSpace(scanner.Text())
		if trimmed == "" {
			if len(lines) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#!") {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			text := strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
			if text != "" {
				lines = append(lines, text)
			}
			continue
		}
		break
	}
	return strings.Join(lines, " ")
}

func (s *Service) loadInventory(ctx context.Context) (Inventory, *Diagnostic) {
	empty := Inventory{
		Available: false,
		Groups:    []InventoryGroup{},
		Hosts:     []InventoryHost{},
	}

	runCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	stdout, stderr, err := s.runner.Run(runCtx, s.repoDir, "ansible-inventory", "--list")
	if err != nil {
		return empty, &Diagnostic{
			Level:   "warning",
			Source:  "ansible-inventory",
			Message: formatToolError("ansible-inventory --list", err, stderr),
		}
	}

	inv, parseErr := parseInventoryJSON(stdout)
	if parseErr != nil {
		return empty, &Diagnostic{
			Level:   "warning",
			Source:  "ansible-inventory",
			Message: fmt.Sprintf("failed to parse ansible-inventory output: %v", parseErr),
		}
	}
	return inv, nil
}

var ansibleRedactedMarker = []byte("$REDACTED$")

func isJSONDelimiter(b byte) bool {
	switch b {
	case '{', '}', '[', ']', ':', ',', '"', ' ', '\t', '\r', '\n':
		return true
	default:
		return false
	}
}

// quoteRedactedJSONTokens wraps unquoted JSON value tokens containing
// `$REDACTED$` (produced by ansible-core 2.22+ Secret Masking on non-string
// values such as integers or booleans) in JSON string quotes.
func quoteRedactedJSONTokens(data []byte) ([]byte, bool) {
	if !bytes.Contains(data, ansibleRedactedMarker) {
		return data, false
	}

	out := make([]byte, 0, len(data)+32)
	inString := false
	escaped := false
	changed := false

	for i := 0; i < len(data); {
		b := data[i]
		if inString {
			out = append(out, b)
			if escaped {
				escaped = false
			} else if b == '\\' {
				escaped = true
			} else if b == '"' {
				inString = false
			}
			i++
			continue
		}

		if b == '"' {
			inString = true
			out = append(out, b)
			i++
			continue
		}

		if isJSONDelimiter(b) {
			out = append(out, b)
			i++
			continue
		}

		start := i
		for i < len(data) && !isJSONDelimiter(data[i]) {
			i++
		}
		tok := data[start:i]
		if bytes.Contains(tok, ansibleRedactedMarker) {
			quoted, err := json.Marshal(string(tok))
			if err == nil {
				out = append(out, quoted...)
				changed = true
				continue
			}
		}
		out = append(out, tok...)
	}

	return out, changed
}

func parseInventoryJSON(data []byte) (Inventory, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		// ansible-core 2.22+ Secret Masking replaces matched secret values with
		// bare $REDACTED$ after JSON serialization, which can produce invalid
		// unquoted tokens like `"ansible_port": $REDACTED$,`. Retry after
		// quoting unquoted tokens containing $REDACTED$.
		sanitized, changed := quoteRedactedJSONTokens(data)
		if !changed {
			return Inventory{}, err
		}
		if retryErr := json.Unmarshal(sanitized, &raw); retryErr != nil {
			return Inventory{}, err
		}
	}

	hostVars := make(map[string]map[string]any)
	if metaRaw, ok := raw["_meta"]; ok {
		var meta struct {
			Hostvars map[string]map[string]any `json:"hostvars"`
		}
		if err := json.Unmarshal(metaRaw, &meta); err == nil && meta.Hostvars != nil {
			hostVars = meta.Hostvars
		}
	}

	hostMap := make(map[string]*InventoryHost)
	ensureHost := func(name string) *InventoryHost {
		h, ok := hostMap[name]
		if !ok {
			h = &InventoryHost{
				Name:   name,
				Groups: []string{},
			}
			hostMap[name] = h
		}
		return h
	}

	// Populate strictly allowlisted hostvars only.
	for hostName, vars := range hostVars {
		h := ensureHost(hostName)
		if v, ok := vars["ansible_host"]; ok {
			h.AnsibleHost = scalarToString(v)
		}
		if v, ok := vars["ansible_port"]; ok {
			h.AnsiblePort = scalarToString(v)
		}
		if v, ok := vars["ansible_user"]; ok {
			h.AnsibleUser = scalarToString(v)
		}
		if v, ok := vars["ansible_connection"]; ok {
			h.AnsibleConnection = scalarToString(v)
		}
	}

	groups := make([]InventoryGroup, 0, len(raw))
	hostGroupSet := make(map[string]map[string]struct{})

	for name, val := range raw {
		if name == "_meta" {
			continue
		}
		var grp struct {
			Hosts    []string `json:"hosts"`
			Children []string `json:"children"`
		}
		if err := json.Unmarshal(val, &grp); err != nil {
			continue
		}
		if grp.Hosts == nil {
			grp.Hosts = []string{}
		}
		if grp.Children == nil {
			grp.Children = []string{}
		}
		sort.Strings(grp.Hosts)
		sort.Strings(grp.Children)

		for _, hName := range grp.Hosts {
			ensureHost(hName)
			if hostGroupSet[hName] == nil {
				hostGroupSet[hName] = make(map[string]struct{})
			}
			hostGroupSet[hName][name] = struct{}{}
		}

		groups = append(groups, InventoryGroup{
			Name:     name,
			Hosts:    grp.Hosts,
			Children: grp.Children,
		})
	}

	sort.Slice(groups, func(i, j int) bool {
		return groups[i].Name < groups[j].Name
	})

	hosts := make([]InventoryHost, 0, len(hostMap))
	for name, h := range hostMap {
		for grpName := range hostGroupSet[name] {
			h.Groups = append(h.Groups, grpName)
		}
		sort.Strings(h.Groups)
		hosts = append(hosts, *h)
	}

	sort.Slice(hosts, func(i, j int) bool {
		return hosts[i].Name < hosts[j].Name
	})

	return Inventory{
		Available: true,
		Groups:    groups,
		Hosts:     hosts,
	}, nil
}

func scalarToString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	default:
		return ""
	}
}

func detectJustfile(repoDir string) string {
	for _, name := range []string{"justfile", "Justfile", ".justfile"} {
		info, err := os.Stat(filepath.Join(repoDir, name))
		if err == nil && !info.IsDir() {
			return name
		}
	}
	return ""
}

func (s *Service) loadJustRecipes(ctx context.Context, justfileName string) ([]JustRecipe, *Diagnostic) {
	if justfileName == "" {
		return []JustRecipe{}, nil
	}

	runCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	stdout, stderr, err := s.runner.Run(runCtx, s.repoDir, "just", "--dump", "--dump-format", "json")
	if err != nil {
		return []JustRecipe{}, &Diagnostic{
			Level:   "warning",
			Source:  "just",
			Message: formatToolError("just --dump --dump-format json", err, stderr),
		}
	}

	recipes, parseErr := parseJustDumpJSON(stdout)
	if parseErr != nil {
		return []JustRecipe{}, &Diagnostic{
			Level:   "warning",
			Source:  "just",
			Message: fmt.Sprintf("failed to parse just dump output: %v", parseErr),
		}
	}
	return recipes, nil
}

func parseJustDumpJSON(data []byte) ([]JustRecipe, error) {
	var dump struct {
		Recipes map[string]struct {
			Name       string  `json:"name"`
			Doc        *string `json:"doc"`
			Private    bool    `json:"private"`
			Parameters []struct {
				Name    string          `json:"name"`
				Default json.RawMessage `json:"default"`
				Kind    string          `json:"kind"`
			} `json:"parameters"`
		} `json:"recipes"`
	}
	if err := json.Unmarshal(data, &dump); err != nil {
		return nil, err
	}

	recipes := make([]JustRecipe, 0, len(dump.Recipes))
	for key, r := range dump.Recipes {
		name := r.Name
		if name == "" {
			name = key
		}
		var doc string
		if r.Doc != nil {
			doc = strings.TrimSpace(*r.Doc)
		}
		params := make([]JustParameter, 0, len(r.Parameters))
		for _, p := range r.Parameters {
			params = append(params, JustParameter{
				Name:    p.Name,
				Default: formatJustDefault(p.Default),
				Kind:    p.Kind,
			})
		}
		recipes = append(recipes, JustRecipe{
			Name:       name,
			Doc:        doc,
			Private:    r.Private,
			Parameters: params,
		})
	}

	sort.Slice(recipes, func(i, j int) bool {
		if recipes[i].Private != recipes[j].Private {
			return !recipes[i].Private
		}
		return recipes[i].Name < recipes[j].Name
	})

	return recipes, nil
}

func formatJustDefault(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return s
	}
	return string(trimmed)
}

var tagsLinePattern = regexp.MustCompile(`(?:TASK\s+)?TAGS:\s*\[([^\]]*)\]`)

func parseListTagsOutput(output string) []string {
	seen := make(map[string]struct{})
	tags := make([]string, 0)

	matches := tagsLinePattern.FindAllStringSubmatch(output, -1)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		for _, part := range strings.Split(m[1], ",") {
			tag := strings.TrimSpace(part)
			if tag == "" {
				continue
			}
			if _, ok := seen[tag]; !ok {
				seen[tag] = struct{}{}
				tags = append(tags, tag)
			}
		}
	}
	sort.Strings(tags)
	return tags
}

func sanitizeRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("path parameter is required")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", errors.New("path contains NUL byte")
	}
	slashed := filepath.ToSlash(trimmed)
	if strings.HasPrefix(slashed, "/") || strings.HasPrefix(slashed, "-") {
		return "", fmt.Errorf("invalid playbook path %q", raw)
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("playbook path %q escapes repository root", raw)
	}
	return cleaned, nil
}

func hasPlaybook(playbooks []Playbook, relPath string) bool {
	for _, pb := range playbooks {
		if pb.Path == relPath {
			return true
		}
	}
	return false
}

func fileMtimeNano(fullPath string) int64 {
	info, err := os.Stat(fullPath)
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}

func formatToolError(cmdName string, err error, stderr []byte) string {
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Sprintf("%s: binary not found in PATH", cmdName)
	}
	msg := strings.TrimSpace(string(stderr))
	if msg != "" {
		firstLine, _, _ := strings.Cut(msg, "\n")
		return fmt.Sprintf("%s failed: %s", cmdName, strings.TrimSpace(firstLine))
	}
	return fmt.Sprintf("%s failed: %v", cmdName, err)
}
