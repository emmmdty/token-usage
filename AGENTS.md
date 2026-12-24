# AGENTS.md

Operational guidance for coding agents working in this repository. Keep this
file short and specific; put user instructions in the READMEs and design
rationale in [`docs/architecture.md`](docs/architecture.md).

## Commands

Go 1.26.6+ is required (`go.mod`). Run from the repository root:

```bash
gofmt -w .
go vet ./...
golangci-lint run ./...          # pinned v2.16.0 (see CONTRIBUTING.md)
TOKEN_USAGE_MASTER_PASSWORD=ci-test-master-password \
  TOKEN_USAGE_KEYRING_DISABLED=1 go test -race -count=1 ./...
./scripts/ci-check.sh             # local CI mirror, incl. cross-builds (+ Windows tests under WSL)
```

- GUI static assets are plain HTML/CSS/JS under `internal/webui/assets`,
  embedded with `go:embed`; no Node build step is required.
- A clean home-isolated test run is the default acceptance gate. Never point
  tests at the real `HOME`, keyring, or provider CLI logins.
- `test/integration_test.go` skips only its Codex write-path portion when a
  host Codex process is running; that is intentional safety-check coverage.
- Do not run real provider quota queries, `codex eval`, `token-usage update`,
  GUI self-update/alias/session actions, or mutate real account files while
  validating changes.

## Architecture and invariants

See [`docs/architecture.md`](docs/architecture.md) for the package map,
credential flow, and full safety invariants; [`docs/gui.md`](docs/gui.md) covers
the local web UI. High-risk areas: `internal/cmd/` (CLI/interactive/GUI HTTP
adapter), `internal/webui/` (embedded loopback web server), `internal/config/` +
`internal/auth/` + `internal/fsutil/` + `internal/lockfile/` (storage/writes),
`internal/provider/` (quota APIs/CLIs), `internal/codex/` + `internal/agy/`
(snapshots/switch/session), `internal/localtools/` (discovery),
`internal/display/` + `internal/i18n/`.

Non-negotiable rules:

- Never commit/print real secrets, emails, or provider responses; tests use
  fixtures/fakes only. Config stores only the key suffix via `auth.ExtractKeyID`.
- Keep read paths read-only (`list`, `status`, `doctor`, `--dry-run` create no
  config/session files or mutate other tools/credentials). Writes need explicit
  confirmation/`--yes`.
- Keep process/daemon checks (current-user scoped), locks, symlink refusal,
  atomic 0600 writes, rollback paths, first-line byte length, and
  `thread_history_1.sqlite` untouched.
- Every external child process uses `envutil.SanitizedEnv`; never call private
  provider quota/OAuth-refresh endpoints or rewrite token JSON fields (snapshots
  stay raw bytes).
- **Web UI (`docs/gui.md`)**: bind `127.0.0.1` only; require the per-process
  token plus Host/Origin checks, no CORS/`OPTIONS`, and strict CSP. Never send
  API keys/raw secrets or request bodies to the browser (only key suffix,
  masked identities, sanitized strings); add no access/body logs. Read-only
  GETs never create config/session files or mutate credentials (network/process
  reads: quota with caches, update check, doctor, Codex/agy inspection).
  Writes keep locks, atomic writes, rollbacks, process/daemon checks, and
  explicit confirmation (`confirm: true` where required). High-risk actions —
  Codex session rewrite/restore/repair (dry-run preview then confirm, backups,
  locks, daemon/process safety, first-line byte length,
  `thread_history_1.sqlite` untouched), `codex eval` (confirm + quota
  consumption warning, validated read-only auth, masked report), self-update
  (confirm + checksum verification, no auto-restart), alias/rc-file edits
  (confirm + backup, Windows unsupported), JSON import (file may contain keys,
  never echo keys) — must keep preview/confirm rules and never return secrets.
  Async jobs are in-memory, bounded, cancelable, with sanitized/capped output;
  Codex login subprocesses get empty stdin (no terminal fallback). Account JSON
  export stays metadata-only. Master-password unlock is verified/cached in
  server memory via the prompt callback (`ErrMasterPasswordLocked`), never
  terminal stdin or persistent storage.
- Raw provider quota percentages stay `float64`; display rounds to 2 decimals
  and exhausted classification requires raw >=100% or explicit provider
  exhausted status (never rounded display values).
- User-facing strings exist in both i18n catalogs; sanitize/mask untrusted
  output through `display.SanitizeControl`/`MaskAccount`; avoid new direct
  dependencies unless strongly justified.

## Boundaries and docs

- Do not edit `dist/`, `.superpowers/`, or generated build output. Do not
  push/tag, rewrite history, or publish releases unless explicitly asked.
- Keep READMEs (`README.md`, `README.zh-CN.md`) aligned for behavior changes.
- Layering: `AGENTS.md` = agent rules (only facts that change behavior);
  `CONTRIBUTING.md` = human workflow; `SECURITY.md` = disclosure policy;
  `docs/architecture.md` = design/security rationale; `docs/gui.md` = GUI
  architecture/API/security; README = user usage. Do not duplicate long
  sections across these files; link instead.
- Update the relevant doc in the same change when behavior, paths, commands,
  defaults, or env vars change.
