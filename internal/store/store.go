package store

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"ansambl/internal/config"
	"ansambl/internal/runner"
)

const (
	metaFileName    = "meta.json"
	historyFileName = "history.jsonl"
	presetsFileName = "presets.json"
	redactedValue   = "[REDACTED]"
)

var (
	ErrNotFound       = errors.New("preset not found")
	ErrSecretDetected = errors.New("refusing to persist sensitive secret or vault payload")

	sensitiveKeyPattern = regexp.MustCompile(`(?i)(pass(word|phrase)?|secret|token|api[_-]?key|private[_-]?key|vault|credential|auth)`)
)

// SecretError reports a rejected secret or vault payload during preset save or export.
type SecretError struct {
	Message string
}

func (e *SecretError) Error() string {
	return e.Message
}

func (e *SecretError) Unwrap() error {
	return ErrSecretDetected
}

// Store manages per-repository XDG local state (history.jsonl, presets.json, meta.json).
type Store struct {
	repoDir  string
	repoName string
	dir      string

	mu sync.Mutex
}

// New initializes a per-repository Store under XDG data dir.
// If xdgDataHome is empty, $XDG_DATA_HOME or ~/.local/share is used.
func New(repoDir string, xdgDataHome string) (*Store, error) {
	absRepo, err := filepath.Abs(repoDir)
	if err != nil {
		return nil, fmt.Errorf("resolve repo dir: %w", err)
	}

	base := strings.TrimSpace(xdgDataHome)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	}
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home directory: %w", err)
		}
		base = filepath.Join(home, ".local", "share")
	}

	repoName := filepath.Base(absRepo)
	sum := sha256.Sum256([]byte(absRepo))
	hashPrefix := hex.EncodeToString(sum[:])[:8]
	repoKey := fmt.Sprintf("%s-%s", config.Slugify(repoName), hashPrefix)

	return &Store{
		repoDir:  absRepo,
		repoName: repoName,
		dir:      filepath.Join(base, "ansambl", "repos", repoKey),
	}, nil
}

// Dir returns the resolved per-repository storage directory path.
func (s *Store) Dir() string {
	return s.dir
}

// CheckPresetSecrets rejects presets containing sensitive key names or $ANSIBLE_VAULT payloads.
func CheckPresetSecrets(p config.Preset) error {
	for k, v := range p.ExtraVars {
		if sensitiveKeyPattern.MatchString(k) {
			return &SecretError{Message: fmt.Sprintf("extra_vars key %q looks like a secret and cannot be saved in presets", k)}
		}
		if containsVaultPayload(v) {
			return &SecretError{Message: fmt.Sprintf("extra_vars[%q] contains an $ANSIBLE_VAULT payload and cannot be saved", k)}
		}
	}
	if containsVaultPayload(p.Description) || containsVaultPayload(p.Limit) {
		return &SecretError{Message: "preset fields cannot contain $ANSIBLE_VAULT payloads"}
	}
	for i, arg := range p.JustArgs {
		if containsVaultPayload(arg) || looksLikeSecretAssignment(arg) {
			return &SecretError{Message: fmt.Sprintf("just_args[%d] looks like a secret and cannot be saved in presets", i)}
		}
	}
	return nil
}

// RedactRunSummary returns a copy of summary with sensitive keys and vault payloads scrubbed.
func RedactRunSummary(summary runner.RunSummary) runner.RunSummary {
	out := summary
	out.HasLiveLog = false

	extraRedacted := false
	if len(summary.Request.ExtraVars) > 0 {
		cleanVars := make(map[string]string, len(summary.Request.ExtraVars))
		for k, v := range summary.Request.ExtraVars {
			if sensitiveKeyPattern.MatchString(k) || containsVaultPayload(v) {
				cleanVars[k] = redactedValue
				extraRedacted = true
			} else {
				cleanVars[k] = v
			}
		}
		out.Request.ExtraVars = cleanVars
	}

	argsRedacted := false
	if len(summary.Request.JustArgs) > 0 {
		cleanArgs := make([]string, len(summary.Request.JustArgs))
		for i, arg := range summary.Request.JustArgs {
			if containsVaultPayload(arg) || looksLikeSecretAssignment(arg) {
				cleanArgs[i] = redactAssignment(arg)
				argsRedacted = true
			} else {
				cleanArgs[i] = arg
			}
		}
		out.Request.JustArgs = cleanArgs
	}

	if len(summary.Argv) > 0 {
		cleanArgv := append([]string{}, summary.Argv...)
		if extraRedacted && len(out.Request.ExtraVars) > 0 {
			encodedVars, err := json.Marshal(out.Request.ExtraVars)
			if err == nil {
				for i := 0; i < len(cleanArgv)-1; i++ {
					if cleanArgv[i] == "-e" || cleanArgv[i] == "--extra-vars" {
						cleanArgv[i+1] = string(encodedVars)
					}
				}
			}
		}
		if argsRedacted && out.Kind == "just" && len(cleanArgv) >= 2 {
			cleanArgv = append([]string{cleanArgv[0], cleanArgv[1]}, out.Request.JustArgs...)
		}
		for i, tok := range cleanArgv {
			if containsVaultPayload(tok) {
				cleanArgv[i] = redactedValue
			}
		}
		out.Argv = cleanArgv
		out.Command = runner.FormatCommand(cleanArgv)
	}

	return out
}

// AppendHistory scrubs secrets and appends a completed run summary to history.jsonl.
func (s *Store) AppendHistory(summary runner.RunSummary) error {
	redacted := RedactRunSummary(summary)
	line, err := json.Marshal(redacted)
	if err != nil {
		return fmt.Errorf("marshal history entry: %w", err)
	}
	line = append(line, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.ensureDirLocked(); err != nil {
		return err
	}

	historyPath := filepath.Join(s.dir, historyFileName)
	f, err := os.OpenFile(historyPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", historyFileName, err)
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", historyFileName, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", historyFileName, err)
	}

	_ = s.writeMetaLocked()
	return nil
}

// ListHistory returns up to limit newest-first run summaries from history.jsonl.
func (s *Store) ListHistory(limit int, hasLiveLog func(id string) bool) ([]runner.RunSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	historyPath := filepath.Join(s.dir, historyFileName)
	f, err := os.Open(historyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []runner.RunSummary{}, nil
		}
		return nil, fmt.Errorf("open %s: %w", historyFileName, err)
	}
	defer f.Close()

	all := make([]runner.RunSummary, 0, limit)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	for scanner.Scan() {
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" {
			continue
		}
		var entry runner.RunSummary
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
			continue
		}
		all = append(all, entry)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan %s: %w", historyFileName, err)
	}

	// Reverse to newest-first and cap at limit.
	n := len(all)
	if n > limit {
		all = all[n-limit:]
		n = len(all)
	}
	result := make([]runner.RunSummary, n)
	for i := 0; i < n; i++ {
		item := all[n-1-i]
		if hasLiveLog != nil {
			item.HasLiveLog = hasLiveLog(item.ID)
		}
		result[i] = item
	}
	return result, nil
}

// ListPresets returns all locally persisted presets for this repository.
func (s *Store) ListPresets() ([]config.Preset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readPresetsLocked()
}

// GetPreset fetches a single local preset by ID.
func (s *Store) GetPreset(id string) (config.Preset, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	presets, err := s.readPresetsLocked()
	if err != nil {
		return config.Preset{}, false, err
	}
	for _, p := range presets {
		if p.ID == id {
			return p, true, nil
		}
	}
	return config.Preset{}, false, nil
}

// SavePreset validates, checks for secrets, and creates or updates a local preset.
func (s *Store) SavePreset(p config.Preset) (config.Preset, bool, error) {
	if err := config.ValidatePreset(&p); err != nil {
		return config.Preset{}, false, err
	}
	if err := CheckPresetSecrets(p); err != nil {
		return config.Preset{}, false, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	presets, err := s.readPresetsLocked()
	if err != nil {
		return config.Preset{}, false, err
	}

	p.Source = "local"
	created := true
	if p.ID != "" {
		for i := range presets {
			if presets[i].ID == p.ID {
				presets[i] = p
				created = false
				break
			}
		}
	}
	if created {
		p.ID = generateLocalPresetID(p.Name)
		presets = append(presets, p)
	}

	if err := s.writePresetsLocked(presets); err != nil {
		return config.Preset{}, false, err
	}
	_ = s.writeMetaLocked()
	return p, created, nil
}

// DeletePreset removes a local preset by ID.
func (s *Store) DeletePreset(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	presets, err := s.readPresetsLocked()
	if err != nil {
		return err
	}
	idx := -1
	for i := range presets {
		if presets[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	presets = append(presets[:idx], presets[idx+1:]...)
	if err := s.writePresetsLocked(presets); err != nil {
		return err
	}
	_ = s.writeMetaLocked()
	return nil
}

func (s *Store) readPresetsLocked() ([]config.Preset, error) {
	presetsPath := filepath.Join(s.dir, presetsFileName)
	data, err := os.ReadFile(presetsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []config.Preset{}, nil
		}
		return nil, fmt.Errorf("read %s: %w", presetsFileName, err)
	}
	var presets []config.Preset
	if err := json.Unmarshal(data, &presets); err != nil {
		return nil, fmt.Errorf("parse %s: %w", presetsFileName, err)
	}
	if presets == nil {
		presets = []config.Preset{}
	}
	for i := range presets {
		presets[i].Source = "local"
	}
	return presets, nil
}

func (s *Store) writePresetsLocked(presets []config.Preset) error {
	if err := s.ensureDirLocked(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(presets, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", presetsFileName, err)
	}
	data = append(data, '\n')
	return writeFileAtomic(filepath.Join(s.dir, presetsFileName), data)
}

func (s *Store) writeMetaLocked() error {
	meta := struct {
		RepoDir   string    `json:"repo_dir"`
		RepoName  string    `json:"repo_name"`
		UpdatedAt time.Time `json:"updated_at"`
	}{
		RepoDir:   s.repoDir,
		RepoName:  s.repoName,
		UpdatedAt: time.Now().UTC(),
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(filepath.Join(s.dir, metaFileName), data)
}

func (s *Store) ensureDirLocked() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create store dir: %w", err)
	}
	return nil
}

func writeFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func generateLocalPresetID(name string) string {
	var raw [2]byte
	_, _ = rand.Read(raw[:])
	return fmt.Sprintf("local-%s-%s", config.Slugify(name), hex.EncodeToString(raw[:]))
}

func containsVaultPayload(s string) bool {
	return strings.Contains(s, "$ANSIBLE_VAULT")
}

func looksLikeSecretAssignment(arg string) bool {
	if k, _, ok := strings.Cut(arg, "="); ok {
		return sensitiveKeyPattern.MatchString(k)
	}
	lower := strings.ToLower(arg)
	return strings.Contains(lower, "vault-pass") || strings.Contains(lower, "vault-password")
}

func redactAssignment(arg string) string {
	if k, _, ok := strings.Cut(arg, "="); ok {
		return k + "=" + redactedValue
	}
	return redactedValue
}
