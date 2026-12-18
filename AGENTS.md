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

## Architecture and invariants

See [`docs/architecture.md`](docs/architecture.md) for the package map,
credential flow, and full safety invariants. High-risk areas: `internal/cmd/`
(CLI/interactive), `internal/config/` + `internal/auth/` + `internal/fsutil/` +
`internal/lockfile/` (storage/writes), `internal/provider/` (quota APIs/CLIs),
`internal/codex/` + `internal/agy/` (snapshots/switch/session), `internal/localtools/`
(discovery), `internal/display/` + `internal/i18n/`.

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
- User-facing strings exist in both i18n catalogs; sanitize/mask untrusted
  output through `display.SanitizeControl`/`MaskAccount`; avoid new direct
  dependencies unless strongly justified.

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
