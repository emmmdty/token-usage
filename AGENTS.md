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

- A clean home-isolated test run is the default acceptance gate. Never point
  tests at the real `HOME`, keyring, or provider CLI logins.
- `test/integration_test.go` skips only its Codex write-path portion when a
  host Codex process is running; that is intentional safety-check coverage.
- Do not run real provider quota queries, `token-usage update`, or mutate real
  account files while validating changes.

## Architecture map

- `cmd/token-usage/`: thin main entrypoint.
- `internal/cmd/`: Cobra command tree, interactive flows, i18n wiring, output.
- `internal/config/`: YAML config (version 3), path/env overrides, defaults.
- `internal/auth/`: system keyring + encrypted fallback; `internal/envutil/`
  sanitized child environments; `internal/fsutil/` atomic 0600 writes;
  `internal/lockfile/` cross-process locks.
- `internal/provider/`: quota queries and provider endpoint constants
  (`endpoints.go`); `internal/models/` + `internal/tui/` output shapes/rendering.
- `internal/localtools/`: read-only discovery and pointer resolution for local
  Coding Agents; `internal/display/`: account masking + terminal sanitization.
- `internal/codex/`, `internal/agy/`: isolated snapshots, switching, daemon /
  process safety, Codex session metadata operations.
- `internal/i18n/`: embedded `en.json`/`zh.json` catalogs (all user-facing
  help/errors/content must exist in both).

## Non-negotiable invariants

- **Secrets**: never commit/print real keys, tokens, emails, cookies, or
  provider responses. Config stores only a key suffix via `auth.ExtractKeyID`
  (short keys are omitted), never a full key. Tests use fixtures/fakes only.
- **No direct provider internals**: query Antigravity/Volcano/Bailian/Codex
  through their official CLIs; never call internal quota/OAuth-refresh
  endpoints or rewrite token fields. Keep snapshots as exact raw bytes.
- **Read-only means read-only**: `list`, `status`, `doctor` read paths, and
  `--dry-run` commands must not create config/session files or modify another
  tool's files. Writes require explicit confirmation/`--yes`.
- **Safety checks**: keep process/daemon checks (current-user scoped), locks,
  symlink refusal on writes, atomic 0600 writes, and rollback paths intact.
  Codex session edits must preserve first-line byte length and never modify
  `thread_history_1.sqlite`.
- **Child processes** started by TU must use `envutil.SanitizedEnv` (with only
  required overrides) so API keys/subscription env vars do not leak.
- **User-facing text**: add/update keys in both `internal/i18n/en.json` and
  `internal/i18n/zh.json`; render untrusted values through
  `display.SanitizeControl`/`MaskAccount`.
- **Dependencies**: avoid new direct dependencies unless strongly justified.

## Boundaries and docs

- Do not edit `dist/`, `.superpowers/`, or generated build output. Do not
  push/tag, rewrite history, or publish releases unless explicitly asked.
- Keep READMEs (`README.md`, `README.zh-CN.md`) aligned for behavior changes.
- Layering: `AGENTS.md` = agent rules (only facts that change behavior);
  `CONTRIBUTING.md` = human workflow; `SECURITY.md` = disclosure policy;
  `docs/architecture.md` = design/security rationale; README = user usage.
  Do not duplicate long sections across these files; link instead.
- Update the relevant doc in the same change when behavior, paths, commands,
  defaults, or env vars change.
