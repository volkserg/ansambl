# ansambl v0.1 Specification

`ansambl` is a zero-config local web UI for Ansible repositories distributed as a single static Go binary.

## 1. Overview & Constraints

- **Runtime & Build:** Go `1.27`, standard library first; `go.yaml.in/yaml/v4` is the sole third-party Go dependency.
- **Frontend:** Vanilla HTML/CSS/ES modules; zero JS/CSS frameworks, zero Node.js/npm build step, zero CDNs; static assets embedded via `//go:embed`.
- **Storage:** No external database; local per-repository state stored under XDG data dir (`$XDG_DATA_HOME/ansambl`, fallback `~/.local/share/ansambl`).
- **Language:** English for all code, comments, UI copy, docs, and commit messages.

## 2. CLI Interface

```text
ansambl [--dir .] [--addr 127.0.0.1] [--port 8787] [--no-open]
```

- `--dir`: Target Ansible repository directory (default `.`).
- `--addr`: Bind host (default `127.0.0.1`). Binding to a non-loopback address emits a security warning to `stderr`.
- `--port`: Bind port (default `8787`; `0` selects an ephemeral port).
- `--no-open`: Disable automatic browser launch on startup (`open` on macOS, `xdg-open` on Linux).
- **Shutdown:** Graceful shutdown on `SIGINT`/`SIGTERM` stops any active child process group before closing the HTTP server.

## 3. Package Structure

```text
ansambl/
├── cmd/ansambl/main.go        # CLI flags, startup wiring, browser launch, shutdown
├── internal/
│   ├── config/                # .ansambl.yml loader/validator & preset YAML exporter
│   ├── discovery/             # Zero-config repo discovery + injectable command runner
│   ├── ansi/                  # ANSI SGR parser -> Catppuccin CSS class spans
│   ├── runner/                # argv builder, PLAY RECAP parser, process & SSE broker
│   ├── store/                 # Per-repo XDG storage (history.jsonl, presets.json) & scrubbing
│   └── server/                # net/http ServeMux, Host/Origin/Sec-Fetch-Site middleware, embed
├── web/                       # embed.go, index.html, assets/{tokens.css,app.css,app.js}
├── examples/demo-repo/        # Self-contained localhost demo (3 tagged playbooks, justfile)
└── docs/SPEC.md               # This specification
```

## 4. Discovery Rules & Tool Degradation

- **`ansible.cfg`:** Parse `[defaults]` keys (`inventory`, `roles_path`, `remote_user`) for UI display and diagnostics.
- **Playbooks:** Scan `playbooks/*.yml|*.yaml` and repository root `*.yml|*.yaml`, excluding `.ansambl.yml`, `requirements.yml`, `galaxy.yml`, and `docker-compose*.yml`. A file qualifies when its parsed top-level YAML is a sequence whose entries contain `hosts`. Extract leading `#` comment lines as description and aggregate play `hosts` targets.
- **Tags:** Loaded lazily on demand via `GET /api/playbooks/tags?path=...` (`ansible-playbook --list-tags <playbook>`) and cached in memory by `(path, playbookMtime, ansibleCfgMtime)` so initial page load stays instant.
- **Inventory:** Run `ansible-inventory --list` and extract groups (`hosts`, `children`) and host entries using a strict safe-field allowlist: `ansible_host`, `ansible_port`, `ansible_user`, `ansible_connection`. All other `hostvars`/`groupvars` are discarded to prevent leaking decrypted secrets.
- **`justfile`:** Detect `justfile`, `Justfile`, or `.justfile`, invoke `just --dump --dump-format json`, and extract recipe name, doc comment, `private` flag, and parameters (`name`, `default`, `kind`).
- **Graceful Degradation:** Missing binaries (`ansible-playbook`, `ansible-inventory`, `just`) or tool errors populate `diagnostics[]` with actionable messages without blocking startup or unaffected features.

## 5. `.ansambl.yml` Schema

```yaml
default_limit: "all:!offline"

playbooks:
  playbooks/maintenance.yml:
    dangerous: true
    default_limit: "staging"

presets:
  - name: "Dry-run site"
    description: "Check site playbook against webservers"
    kind: "playbook" # "playbook" (default) | "just"
    playbook: "playbooks/site.yml"
    limit: "webservers"
    tags: ["config"]
    skip_tags: ["slow"]
    check: true
    diff: true
    verbosity: 1 # 0..4
    extra_vars:
      env: "staging"
    dangerous: false

  - name: "Just diagnostics"
    kind: "just"
    recipe: "diag"
    just_args: ["--verbose"]
    dangerous: false
```

- `default_limit`: Optional repository-wide default `--limit`.
- `playbooks`: Optional map keyed by repo-relative path (`dangerous`, `default_limit`).
- `presets[]`: Project presets (`name` required). When `dangerous: true` (via preset or playbook override) and `check: false`, the UI requires explicit confirmation and `POST /api/runs` requires `confirm_dangerous: true`.

## 6. Security Invariants & Storage Policy

- **Network & Browser Isolation:**
  - Loopback bind by default (`127.0.0.1`).
  - `Host` header checked on all `/api/*` endpoints against the bound host and loopback aliases with exact port (mitigates DNS rebinding).
  - Mutating endpoints (`POST`, `PUT`, `PATCH`, `DELETE`): `Origin` header is required and must match the allowed local origin; if `Sec-Fetch-Site` is present, it must be `same-origin`.
  - SSE stream (`GET /api/runs/{id}/events`): validates `Host`; if `Origin` is present, must match allowed local origin; if `Sec-Fetch-Site` is present, must be `same-origin`; if `Referer` is present without `Origin`, validates its host/port.
- **Process Execution:**
  - External commands (`ansible-playbook`, `ansible-inventory`, `just`) execute solely via `exec.CommandContext` with explicit `argv` slices — never `sh -c`.
  - Playbook paths are resolved within `repoDir` and matched against discovered playbooks; leading `-`, NUL bytes, and `extra_vars` values starting with `@` (prevents `-e @/etc/...` local file reads) are rejected.
  - Child runs spawn in their own process group (`Setpgid: true`) with `ANSIBLE_FORCE_COLOR=1` and `PYTHONUNBUFFERED=1`.
- **Secrets & Persistence:**
  - Sensitive keys matching `(?i)(pass(word|phrase)?|secret|token|api[_-]?key|private[_-]?key|vault|credential|auth)` or `$ANSIBLE_VAULT` payloads are rejected when saving local presets (`400 Bad Request`) and redacted before writing `history.jsonl`.
  - Raw console output is never persisted to disk; live/recent output stays only in a bounded in-memory ring buffer (last 10 runs).
  - XDG layout: `<XDG_DATA_HOME>/ansambl/repos/<slug>-<sha256_8>/{meta.json,history.jsonl,presets.json}`.

## 7. HTTP & SSE API

Errors use a consistent JSON envelope: `{"error": "human-readable message", "code": "machine_code"}`.

| Method & Path | Purpose / Payload Summary |
| --- | --- |
| `GET /api/health` | `{ status, version, repo_name, repo_dir }` |
| `GET /api/discovery` | `{ repo, config, playbooks, inventory, just_recipes, presets: { project, local }, diagnostics }` |
| `POST /api/discovery/refresh` | Invalidates caches and returns refreshed discovery snapshot |
| `GET /api/playbooks/tags?path=<relpath>` | `{ path, tags, source, error? }` (cached `--list-tags`) |
| `POST /api/preview` | Validates `RunRequest`; returns `{ argv, command, dangerous, requires_confirmation, warnings }` |
| `POST /api/runs` | Starts run (`RunRequest` + `confirm_dangerous`); `409` if busy or unconfirmed dangerous; `201 { run }` |
| `GET /api/runs/active` | `{ run: RunSummary \| null }` |
| `GET /api/runs/{id}` | `{ run, lines? }` (lines included while present in memory buffer) |
| `GET /api/runs/{id}/events` | SSE stream supporting `Last-Event-ID` / `?after=<seq>` replay |
| `POST /api/runs/{id}/stop` | Sends `SIGINT` to `-pgid`; `?force=true` sends `SIGKILL` |
| `GET /api/history?limit=50` | Newest-first summaries from `history.jsonl` (includes `request`, `command`, `status`, `exit_code`, `duration_ms`, `recap`, `has_live_log`) |
| `GET /api/presets` | `{ project, local }` |
| `POST /api/presets` | Create/update local preset in `presets.json` |
| `DELETE /api/presets/{id}` | Delete local preset |
| `GET /api/presets/{id}/export` | `{ yaml }` snippet for `.ansambl.yml` |
| `POST /api/presets/export` | Export an unsaved form payload to `{ yaml }` |

### SSE Events (`GET /api/runs/{id}/events`)

- `event: line` — `id: <seq>`, `data: {"seq": 1, "ts": "...", "spans": [{"text": "...", "cls": "ansi-fg-green"}]}`
- `event: recap` — `data: {"hosts": [{"host": "localhost", "ok": 3, "changed": 1, "unreachable": 0, "failed": 0, "skipped": 0, "rescued": 0, "ignored": 0}], "totals": {...}}`
- `event: status` — `data: {"status": "succeeded|failed|stopped", "exit_code": 0, "duration_ms": 1420, "finished_at": "...", "recap": {...}}`
- `: keepalive` comment emitted every `15s` while streaming.

## 8. UI Layout, Visual System & UX

```text
+-----------------------------------------------------------------------------+
| ansambl · demo-repo        [ idle | running ]    [Refresh] [Theme] [? Keys] |  48px, 1px bottom
+----------------------+------------------------------------------------------+
| [/ Search...       ] | [ Launch ]  [ Output • ]  [ History ]                |  animated tab bar
|                      +------------------------------------------------------+
| PRESETS              | Target: playbooks/site.yml    hosts: web   [danger]  |
|  > Dry-run site      | Description from leading comments                    |
|                      |------------------------------------------------------|
| PLAYBOOKS            | Hosts & Groups   [+ group chips]  [--limit ______]   |
|  • site.yml          | Tags             [tag chips] [skip-tags]             |
|  • maintenance.yml   | Options          [x] --check  [x] --diff  [-v 0..4]  |
|  • diagnostics.yml   | > Extra Vars     (grid-template-rows 0fr -> 1fr)     |
|                      |------------------------------------------------------|
| JUST RECIPES         | $ ansible-playbook ... --check   [Copy] [Save] [Run] |  pinned preview bar
+----------------------+------------------------------------------------------+
```

- **Minimalism & Geometry:** Generous whitespace, crisp `1px` borders, no heavy card shadows. Persistent `264px` sidebar (collapses cleanly below `860px`). `tabular-nums` for timers/counts and `scrollbar-gutter: stable` prevent layout shift during streaming.
- **Themes (CSS Custom Properties):** Catppuccin Frappe (dark default) and Catppuccin Latte (toggle persisted in `localStorage`, respects `prefers-color-scheme`):
  - **Frappe:** base `#303446`, mantle `#292c3c`, surface0 `#414559`, border `#51576d`, text `#c6d0f5`, subtext `#a5adce`, blue `#8caaee`, green `#a6d189`, yellow `#e5c890`, red `#e78284`, peach `#ef9f76`.
  - **Latte:** base `#eff1f5`, mantle `#e6e9ef`, surface0 `#ccd0da`, border `#bcc0cc`, text `#4c4f69`, subtext `#6c6f85`, blue `#1e66f5`, green `#40a02b`, yellow `#df8e1d`, red `#d20f39`, peach `#fe640b`.
  - ANSI SGR colors map onto 16 Catppuccin semantic tokens (`--ansi-0`..`--ansi-15`) for crisp, eye-friendly logs.
- **Motion:** `150–220ms`, `cubic-bezier(0.22, 1, 0.36, 1)`. Expandable sections (`Extra Vars`, inventory tree, history drawers) animate via `grid-template-rows: 0fr → 1fr` + `opacity`. Active tab indicator uses GPU-composited `transform`. Full `@media (prefers-reduced-motion: reduce)` disables transitions.
- **Views & Controls:**
  - `Launch`: target metadata, inventory group/host chips + collapsible tree + monospace `--limit`, lazy tags/skip-tags chips, `--check`/`--diff`/`-v` toggles, collapsible `Extra Vars` key-value editor, pinned CLI preview with `Copy`, `Save Preset`, and `Run` (opens confirmation dialog when `dangerous: true` and `--check` is off).
  - `Output`: sticky run header (command, live `tabular-nums` duration, `Stop` button, live `PLAY RECAP` badges), safe DOM-span log container (zero `innerHTML`) with auto-scroll lock + `Jump to bottom` button.
  - `History`: `1px`-separated rows with timestamp, target, limit, status, `PLAY RECAP` pills, expandable details, 1-click `Re-run`, `Load into form`, `View output` (when buffered), and `Export YAML` modal for `.ansambl.yml`.
- **Shortcuts:** `/` focuses sidebar search, `Cmd/Ctrl+Enter` runs the current command, `Esc` closes modals/confirmations or clears search.
