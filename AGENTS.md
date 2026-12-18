# AGENTS.md

`ansambl` is a zero-config local web UI for Ansible repositories distributed as a single static Go binary.

## Hard Constraints

- **Go:** `1.27`, standard library first; keep third-party Go dependencies minimal (`go.yaml.in/yaml/v4` for YAML).
- **Frontend:** zero JS/CSS frameworks, zero build step (no Node.js/npm), zero CDNs; embed static assets via `//go:embed`.
- **Storage:** no external database; keep local state in XDG data dir (`~/.local/share/ansambl/`).
- **Language:** English for all code, comments, UI copy, docs, and commit messages.

## Security Invariants

- Bind to `127.0.0.1` by default (never `0.0.0.0` unless explicitly requested via `--addr`).
- Validate `Host` and `Origin` on mutating and streaming endpoints.
- Invoke external tools (`ansible-playbook`, `ansible-inventory`, `just`) only via `exec.CommandContext` with explicit `argv` slices — never via `sh -c`.
- Never persist secrets, vault passwords, or tokens in run history or presets.

## Verification

Run before finishing changes:

```bash
go vet ./...
go test -race ./...
```
