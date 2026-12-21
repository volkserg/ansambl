package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"ansambl/internal/discovery"
)

// ValidationError indicates invalid or disallowed run parameters.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

// RunRequest describes the parameters for previewing or executing a command.
type RunRequest struct {
	Kind             string            `json:"kind"`
	Playbook         string            `json:"playbook,omitempty"`
	Limit            string            `json:"limit,omitempty"`
	Tags             []string          `json:"tags,omitempty"`
	SkipTags         []string          `json:"skip_tags,omitempty"`
	Check            bool              `json:"check,omitempty"`
	Diff             bool              `json:"diff,omitempty"`
	Verbosity        int               `json:"verbosity,omitempty"`
	ExtraVars        map[string]string `json:"extra_vars,omitempty"`
	Recipe           string            `json:"recipe,omitempty"`
	JustArgs         []string          `json:"just_args,omitempty"`
	PresetID         string            `json:"preset_id,omitempty"`
	Dangerous        bool              `json:"dangerous,omitempty"`
	ConfirmDangerous bool              `json:"confirm_dangerous,omitempty"`
}

// PreviewResult is returned by POST /api/preview and used by the runner before execution.
type PreviewResult struct {
	Argv                 []string `json:"argv"`
	Command              string   `json:"command"`
	Dangerous            bool     `json:"dangerous"`
	RequiresConfirmation bool     `json:"requires_confirmation"`
	Warnings             []string `json:"warnings"`
}

var (
	extraVarKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	safeShellToken     = regexp.MustCompile(`^[A-Za-z0-9_./:=,@+!-]+$`)
)

// BuildPreview validates req against the discovered repository snapshot and constructs argv.
func BuildPreview(req RunRequest, snap *discovery.Snapshot) (*PreviewResult, error) {
	if snap == nil {
		return nil, errors.New("discovery snapshot is required")
	}

	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = "playbook"
	}

	switch kind {
	case "playbook":
		return buildPlaybookPreview(req, snap)
	case "just":
		return buildJustPreview(req, snap)
	default:
		return nil, &ValidationError{Message: fmt.Sprintf("unsupported kind %q (expected playbook or just)", kind)}
	}
}

func buildPlaybookPreview(req RunRequest, snap *discovery.Snapshot) (*PreviewResult, error) {
	relPath, err := cleanPlaybookPath(req.Playbook)
	if err != nil {
		return nil, err
	}

	pb, found := findPlaybook(snap.Playbooks, relPath)
	if !found {
		return nil, &ValidationError{Message: fmt.Sprintf("playbook %q was not found in repository discovery", relPath)}
	}

	limit := strings.TrimSpace(req.Limit)
	if limit != "" {
		if err := validateScalarArg("limit", limit, true); err != nil {
			return nil, err
		}
	}

	tags, err := cleanTags("tags", req.Tags)
	if err != nil {
		return nil, err
	}
	skipTags, err := cleanTags("skip_tags", req.SkipTags)
	if err != nil {
		return nil, err
	}

	if req.Verbosity < 0 || req.Verbosity > 4 {
		return nil, &ValidationError{Message: fmt.Sprintf("verbosity must be between 0 and 4, got %d", req.Verbosity)}
	}

	cleanVars, err := cleanExtraVars(req.ExtraVars)
	if err != nil {
		return nil, err
	}

	argv := []string{"ansible-playbook", pb.Path}
	if limit != "" {
		argv = append(argv, "--limit", limit)
	}
	if len(tags) > 0 {
		argv = append(argv, "--tags", strings.Join(tags, ","))
	}
	if len(skipTags) > 0 {
		argv = append(argv, "--skip-tags", strings.Join(skipTags, ","))
	}
	if req.Check {
		argv = append(argv, "--check")
	}
	if req.Diff {
		argv = append(argv, "--diff")
	}
	if req.Verbosity > 0 {
		argv = append(argv, "-"+strings.Repeat("v", req.Verbosity))
	}
	if len(cleanVars) > 0 {
		encoded, err := json.Marshal(cleanVars)
		if err != nil {
			return nil, fmt.Errorf("encode extra_vars: %w", err)
		}
		argv = append(argv, "-e", string(encoded))
	}

	dangerous := req.Dangerous || pb.Dangerous || isPresetDangerous(snap, req.PresetID)
	requiresConfirm := dangerous && !req.Check

	warnings := make([]string, 0, 2)
	if requiresConfirm {
		warnings = append(warnings, "Target is marked dangerous and --check is disabled; confirmation is required before running.")
	} else if dangerous && req.Check {
		warnings = append(warnings, "Target is marked dangerous, but --check (dry-run) mode is enabled.")
	}
	if !snap.Inventory.Available {
		warnings = append(warnings, "Live inventory is unavailable; verify --limit manually.")
	}

	return &PreviewResult{
		Argv:                 argv,
		Command:              FormatCommand(argv),
		Dangerous:            dangerous,
		RequiresConfirmation: requiresConfirm,
		Warnings:             warnings,
	}, nil
}

func buildJustPreview(req RunRequest, snap *discovery.Snapshot) (*PreviewResult, error) {
	recipe := strings.TrimSpace(req.Recipe)
	if recipe == "" {
		return nil, &ValidationError{Message: "recipe is required for kind=just"}
	}
	if err := validateScalarArg("recipe", recipe, true); err != nil {
		return nil, err
	}
	if !hasJustRecipe(snap.JustRecipes, recipe) {
		return nil, &ValidationError{Message: fmt.Sprintf("just recipe %q was not found in repository discovery", recipe)}
	}

	argv := make([]string, 0, 2+len(req.JustArgs))
	argv = append(argv, "just", recipe)
	for i, arg := range req.JustArgs {
		if strings.ContainsRune(arg, 0) {
			return nil, &ValidationError{Message: fmt.Sprintf("just_args[%d] contains NUL byte", i)}
		}
		if strings.ContainsAny(arg, "\r\n") {
			return nil, &ValidationError{Message: fmt.Sprintf("just_args[%d] must not contain newlines", i)}
		}
		argv = append(argv, arg)
	}

	dangerous := req.Dangerous || isPresetDangerous(snap, req.PresetID)
	warnings := make([]string, 0, 1)
	if dangerous {
		warnings = append(warnings, "Target is marked dangerous; confirmation is required before running.")
	}

	return &PreviewResult{
		Argv:                 argv,
		Command:              FormatCommand(argv),
		Dangerous:            dangerous,
		RequiresConfirmation: dangerous,
		Warnings:             warnings,
	}, nil
}

// FormatCommand renders argv as a copy-pastable POSIX shell command string.
func FormatCommand(argv []string) string {
	parts := make([]string, len(argv))
	for i, tok := range argv {
		parts[i] = shellQuote(tok)
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if safeShellToken.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func cleanPlaybookPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &ValidationError{Message: "playbook is required"}
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", &ValidationError{Message: "playbook path contains NUL byte"}
	}
	slashed := filepath.ToSlash(trimmed)
	if strings.HasPrefix(slashed, "/") || strings.HasPrefix(slashed, "-") {
		return "", &ValidationError{Message: fmt.Sprintf("invalid playbook path %q", raw)}
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", &ValidationError{Message: fmt.Sprintf("playbook path %q escapes repository root", raw)}
	}
	return cleaned, nil
}

func validateScalarArg(field, value string, forbidLeadingDash bool) error {
	if strings.ContainsRune(value, 0) {
		return &ValidationError{Message: fmt.Sprintf("%s contains NUL byte", field)}
	}
	if strings.ContainsAny(value, "\r\n") {
		return &ValidationError{Message: fmt.Sprintf("%s must not contain newlines", field)}
	}
	if forbidLeadingDash && strings.HasPrefix(value, "-") {
		return &ValidationError{Message: fmt.Sprintf("%s must not start with '-'", field)}
	}
	return nil
}

func cleanTags(field string, raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		tag := strings.TrimSpace(item)
		if tag == "" {
			continue
		}
		if err := validateScalarArg(field, tag, true); err != nil {
			return nil, err
		}
		if strings.ContainsAny(tag, ", \t") {
			return nil, &ValidationError{Message: fmt.Sprintf("%s entry %q must not contain commas or whitespace", field, tag)}
		}
		if _, dup := seen[tag]; !dup {
			seen[tag] = struct{}{}
			out = append(out, tag)
		}
	}
	return out, nil
}

func cleanExtraVars(vars map[string]string) (map[string]string, error) {
	if len(vars) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(vars))
	for rawKey, val := range vars {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		if !extraVarKeyPattern.MatchString(key) {
			return nil, &ValidationError{Message: fmt.Sprintf("extra_vars key %q must match [A-Za-z_][A-Za-z0-9_]*", key)}
		}
		if strings.ContainsRune(val, 0) {
			return nil, &ValidationError{Message: fmt.Sprintf("extra_vars[%q] contains NUL byte", key)}
		}
		if strings.HasPrefix(strings.TrimSpace(val), "@") {
			return nil, &ValidationError{Message: fmt.Sprintf("extra_vars[%q] must not start with '@'", key)}
		}
		out[key] = val
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func findPlaybook(playbooks []discovery.Playbook, relPath string) (discovery.Playbook, bool) {
	for _, pb := range playbooks {
		if pb.Path == relPath {
			return pb, true
		}
	}
	return discovery.Playbook{}, false
}

func hasJustRecipe(recipes []discovery.JustRecipe, name string) bool {
	for _, r := range recipes {
		if r.Name == name {
			return true
		}
	}
	return false
}

func isPresetDangerous(snap *discovery.Snapshot, presetID string) bool {
	if presetID == "" {
		return false
	}
	for _, p := range snap.Presets.Project {
		if p.ID == presetID && p.Dangerous {
			return true
		}
	}
	for _, p := range snap.Presets.Local {
		if p.ID == presetID && p.Dangerous {
			return true
		}
	}
	return false
}
