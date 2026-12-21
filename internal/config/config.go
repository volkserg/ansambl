package config

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v4"
)

const FileName = ".ansambl.yml"

// Config holds repository-level settings loaded from .ansambl.yml.
type Config struct {
	DefaultLimit string                    `yaml:"default_limit,omitempty" json:"default_limit,omitempty"`
	Playbooks    map[string]PlaybookConfig `yaml:"playbooks,omitempty" json:"playbooks,omitempty"`
	Presets      []Preset                  `yaml:"presets,omitempty" json:"presets,omitempty"`
	Found        bool                      `yaml:"-" json:"found"`
	Path         string                    `yaml:"-" json:"path,omitempty"`
}

// PlaybookConfig configures per-playbook overrides in .ansambl.yml.
type PlaybookConfig struct {
	Dangerous    bool   `yaml:"dangerous,omitempty" json:"dangerous,omitempty"`
	DefaultLimit string `yaml:"default_limit,omitempty" json:"default_limit,omitempty"`
}

// Preset represents a reusable playbook or just recipe run configuration.
type Preset struct {
	ID          string            `yaml:"-" json:"id"`
	Source      string            `yaml:"-" json:"source"`
	Name        string            `yaml:"name" json:"name"`
	Description string            `yaml:"description,omitempty" json:"description,omitempty"`
	Kind        string            `yaml:"kind,omitempty" json:"kind"`
	Playbook    string            `yaml:"playbook,omitempty" json:"playbook,omitempty"`
	Limit       string            `yaml:"limit,omitempty" json:"limit,omitempty"`
	Tags        []string          `yaml:"tags,omitempty" json:"tags,omitempty"`
	SkipTags    []string          `yaml:"skip_tags,omitempty" json:"skip_tags,omitempty"`
	Check       bool              `yaml:"check,omitempty" json:"check"`
	Diff        bool              `yaml:"diff,omitempty" json:"diff"`
	Verbosity   int               `yaml:"verbosity,omitempty" json:"verbosity"`
	ExtraVars   map[string]string `yaml:"extra_vars,omitempty" json:"extra_vars,omitempty"`
	Recipe      string            `yaml:"recipe,omitempty" json:"recipe,omitempty"`
	JustArgs    []string          `yaml:"just_args,omitempty" json:"just_args,omitempty"`
	Dangerous   bool              `yaml:"dangerous,omitempty" json:"dangerous"`
}

// Load reads and validates .ansambl.yml from repoDir.
// If the file does not exist, an empty Config with Found=false is returned.
func Load(repoDir string) (*Config, error) {
	cfg := &Config{
		Playbooks: map[string]PlaybookConfig{},
		Presets:   []Preset{},
	}

	cfgPath := filepath.Join(repoDir, FileName)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return nil, fmt.Errorf("read %s: %w", FileName, err)
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", FileName, err)
	}

	cfg.Found = true
	cfg.Path = FileName
	cfg.DefaultLimit = strings.TrimSpace(cfg.DefaultLimit)

	normPlaybooks := make(map[string]PlaybookConfig, len(cfg.Playbooks))
	for rawPath, pbCfg := range cfg.Playbooks {
		clean, err := cleanRelPath(rawPath)
		if err != nil {
			return nil, fmt.Errorf("playbooks[%q]: %w", rawPath, err)
		}
		pbCfg.DefaultLimit = strings.TrimSpace(pbCfg.DefaultLimit)
		normPlaybooks[clean] = pbCfg
	}
	cfg.Playbooks = normPlaybooks

	if cfg.Presets == nil {
		cfg.Presets = []Preset{}
	}
	usedIDs := make(map[string]int, len(cfg.Presets))
	for i := range cfg.Presets {
		p := &cfg.Presets[i]
		if err := normalizeAndValidatePreset(p); err != nil {
			return nil, fmt.Errorf("presets[%d]: %w", i, err)
		}
		p.Source = "project"
		baseID := "project-" + slugify(p.Name)
		usedIDs[baseID]++
		if usedIDs[baseID] > 1 {
			p.ID = fmt.Sprintf("%s-%d", baseID, usedIDs[baseID])
		} else {
			p.ID = baseID
		}
	}

	return cfg, nil
}

// PlaybookOverride returns per-playbook overrides for a repo-relative path.
func (c *Config) PlaybookOverride(relPath string) (PlaybookConfig, bool) {
	if c == nil || len(c.Playbooks) == 0 {
		return PlaybookConfig{}, false
	}
	clean := path.Clean(filepath.ToSlash(relPath))
	v, ok := c.Playbooks[clean]
	return v, ok
}

// ValidatePreset normalizes and validates a Preset definition.
func ValidatePreset(p *Preset) error {
	return normalizeAndValidatePreset(p)
}

// ExportPresetYAML renders a preset as a YAML snippet suitable for .ansambl.yml.
func ExportPresetYAML(p Preset) (string, error) {
	if err := normalizeAndValidatePreset(&p); err != nil {
		return "", err
	}
	if p.Name == "" {
		p.Name = "Custom preset"
	}
	wrapper := struct {
		Presets []Preset `yaml:"presets"`
	}{
		Presets: []Preset{p},
	}
	out, err := yaml.Marshal(wrapper)
	if err != nil {
		return "", fmt.Errorf("marshal preset yaml: %w", err)
	}
	return string(out), nil
}

// Slugify converts an arbitrary label into a compact lowercase URL-safe slug.
func Slugify(s string) string {
	return slugify(s)
}

func normalizeAndValidatePreset(p *Preset) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("name is required")
	}
	p.Description = strings.TrimSpace(p.Description)
	p.Kind = strings.TrimSpace(p.Kind)
	if p.Kind == "" {
		p.Kind = "playbook"
	}

	switch p.Kind {
	case "playbook":
		clean, err := cleanRelPath(p.Playbook)
		if err != nil {
			return fmt.Errorf("playbook: %w", err)
		}
		p.Playbook = clean
		p.Limit = strings.TrimSpace(p.Limit)
		if p.Verbosity < 0 || p.Verbosity > 4 {
			return fmt.Errorf("verbosity must be between 0 and 4, got %d", p.Verbosity)
		}
		p.Tags = cleanStringList(p.Tags)
		p.SkipTags = cleanStringList(p.SkipTags)
	case "just":
		p.Recipe = strings.TrimSpace(p.Recipe)
		if p.Recipe == "" {
			return errors.New("recipe is required for kind=just")
		}
		if strings.HasPrefix(p.Recipe, "-") || strings.ContainsRune(p.Recipe, 0) {
			return fmt.Errorf("invalid recipe name %q", p.Recipe)
		}
	default:
		return fmt.Errorf("unsupported kind %q (expected playbook or just)", p.Kind)
	}
	return nil
}

func cleanRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("path is required")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", errors.New("path contains NUL byte")
	}
	slashed := filepath.ToSlash(trimmed)
	if strings.HasPrefix(slashed, "/") || strings.HasPrefix(slashed, "-") {
		return "", fmt.Errorf("invalid relative path %q", raw)
	}
	cleaned := path.Clean(slashed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("path %q escapes repository root", raw)
	}
	return cleaned, nil
}

func cleanStringList(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(s) {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "preset"
	}
	return res
}
