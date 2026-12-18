# ansambl

Zero-config local web UI for Ansible repositories — single Go binary, no database, no duplicated templates.

## Concept

Run `ansambl` inside any Ansible repository to get a minimal, fast local web interface (`127.0.0.1`) that automatically discovers:

- Playbooks (`playbooks/*.yml` and root playbooks) with descriptions and tags
- Live inventory groups and hosts (`ansible-inventory --list`)
- Optional `justfile` recipes and `.ansambl.yml` presets

Build commands visually with live CLI preview, `--check`/`--diff` toggles, real-time ANSI log streaming, and local run history with one-click re-run.

## Status

Work in progress (MVP v0.1).
