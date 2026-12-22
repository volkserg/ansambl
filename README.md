# ansambl

Zero-config local web UI for Ansible repositories — single static Go binary, no database, no Node.js build step, no duplicated templates.

## Features

- **Zero-config discovery:** automatically scans `ansible.cfg`, `playbooks/*.yml` and root playbooks (with descriptions from leading `#` comments and lazy `--list-tags`), live inventory via `ansible-inventory --list`, and optional `justfile` recipes (`just --dump --dump-format json`).
- **Launch builder:** persistent sidebar for presets, playbooks, and `just` recipes; interactive group/host `--limit` chips, `--tags` / `--skip-tags`, `--check` / `--diff` / `-v` toggles, collapsible `Extra Vars`, and a live shell-quoted CLI preview with one-click copy.
- **Real-time ANSI runner:** executes via `exec.CommandContext` with explicit `argv` slices (`ANSIBLE_FORCE_COLOR=1`), streams parsed Catppuccin ANSI spans over SSE (`Last-Event-ID` replay + keepalive), supports `SIGINT` / `SIGKILL` stop, and parses `PLAY RECAP` badges live.
- **Local history & presets:** stores per-repository run history (`history.jsonl`) and local presets (`presets.json`) under `$XDG_DATA_HOME/ansambl` with secret redaction, one-click `Re-run`, `Load into form`, buffered log view, and `.ansambl.yml` YAML export.
- **Minimalist Catppuccin UI:** Catppuccin Frappe (dark default) and Catppuccin Latte (toggle + `prefers-color-scheme`), `1px` hairlines, reduced-motion support, and keyboard shortcuts.

## Install

Install the latest release into `/usr/local/bin` (macOS & Linux, `amd64`/`arm64`, with SHA-256 verification):

```bash
curl -fsSL https://raw.githubusercontent.com/volkserg/ansambl/main/install.sh | bash
```

To install without `sudo` or pin a specific version:

```bash
curl -fsSL https://raw.githubusercontent.com/volkserg/ansambl/main/install.sh | BIN_DIR="$HOME/.local/bin" bash
curl -fsSL https://raw.githubusercontent.com/volkserg/ansambl/main/install.sh | ANSAMBL_VERSION=0.1.0 bash
```

> **macOS Gatekeeper:** release binaries are not Apple-notarized. Installing via `install.sh` (`curl`) avoids the quarantine flag; if you downloaded the `.tar.gz` archive in a browser and macOS blocks execution, remove the quarantine attribute:
>
> ```bash
> xattr -d com.apple.quarantine ./ansambl
> ```

### Build from Source

Build a static binary (requires Go 1.27+):

```bash
go build -o ansambl ./cmd/ansambl
```

## Quick Start

Run inside any Ansible repository:

```bash
ansambl
```

Or try the bundled self-contained demo repository:

```bash
ansambl --dir examples/demo-repo
```

### CLI Flags

```text
ansambl [--dir .] [--addr 127.0.0.1] [--port 8787] [--no-open] [--version]
```

- `--dir`: Target Ansible repository directory (default `.`).
- `--addr`: Bind address (default `127.0.0.1`; non-loopback emits a security warning).
- `--port`: Bind port (default `8787`; `0` picks an ephemeral port).
- `--no-open`: Do not automatically launch the browser.
- `--version`: Print version and exit.

## Optional `.ansambl.yml`

Place `.ansambl.yml` in your repository root to define default limits, mark dangerous playbooks, and share team presets:

```yaml
default_limit: "all:!offline"

playbooks:
  playbooks/maintenance.yml:
    dangerous: true
    default_limit: "staging"

presets:
  - name: "Dry-run site"
    description: "Check site playbook against webservers"
    kind: "playbook"
    playbook: "playbooks/site.yml"
    limit: "webservers"
    tags: ["config"]
    skip_tags: ["slow"]
    check: true
    diff: true
    verbosity: 1
    extra_vars:
      env: "staging"

  - name: "Just diagnostics"
    kind: "just"
    recipe: "diag"
    just_args: ["staging"]
```

When `dangerous: true` is set on a playbook or preset and `--check` is off, both the UI and `POST /api/runs` require explicit confirmation.

## Keyboard Shortcuts

- `/` — focus sidebar target search
- `Cmd/Ctrl + Enter` — run the current command (or confirm in dialog)
- `Esc` — close active dialog, close mobile sidebar, or clear search
- `?` — toggle shortcuts dialog

## Security & Local Storage

- Binds to `127.0.0.1` by default and validates `Host`, `Origin`, `Referer`, and `Sec-Fetch-Site` on `/api/*` and SSE endpoints.
- Invokes external binaries (`ansible-playbook`, `ansible-inventory`, `just`) strictly via `exec.CommandContext` with explicit `argv` slices (never `sh -c`).
- Inventory discovery applies a strict hostvar allowlist (`ansible_host`, `ansible_port`, `ansible_user`, `ansible_connection`) to avoid exposing decrypted secrets.
- Local state lives in `$XDG_DATA_HOME/ansambl/repos/<slug>-<hash>/` (fallback `~/.local/share/ansambl/`). Raw console logs are kept only in a bounded in-memory buffer (last 10 runs); sensitive keys and `$ANSIBLE_VAULT` payloads are rejected in presets and redacted in `history.jsonl`.

## Development

```bash
go vet ./...
go test -race ./...
```

See [docs/SPEC.md](docs/SPEC.md) for the full architecture, API, and UI specification.
