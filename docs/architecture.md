# Architecture and design rationale

This document explains internal constraints that are not obvious from the CLI
help or package names. User-facing usage lives in [`README.md`](../README.md)
and [`README.zh-CN.md`](../README.zh-CN.md); agent instructions live in
[`AGENTS.md`](../AGENTS.md).

## Package responsibilities

| Path | Responsibility |
| --- | --- |
| `cmd/token-usage/` | Process entrypoint only. |
| `internal/cmd/` | Cobra commands, interactive flows, output, update/alias logic. |
| `internal/config/` | Versioned YAML config, defaults, path/env resolution. |
| `internal/auth/` | Keyring storage with AES-256-GCM encrypted fallback, locks. |
| `internal/localtools/` | Read-only discovery and live re-resolution of local agent logins. |
| `internal/provider/` | Quota query implementations, caches, shared provider endpoints, explicit minimal Codex Responses probes. |
| `internal/codex/` | Codex auth snapshots, login/switch/daemon checks, session metadata repair. |
| `internal/agy/` | Antigravity token snapshots, isolated query homes, safe switching. |
| `internal/display/` | Account masking and terminal-control sanitization. |
| `internal/i18n/` | Embedded `en.json` / `zh.json` message catalogs. |
| `internal/models/`, `internal/tui/` | Shared usage shapes and terminal rendering. |
| `internal/fsutil/`, `internal/envutil/`, `internal/lockfile/` | Shared safety primitives. |

## Credential and data flow

- **Manual API keys** go to the system keyring; if unavailable, an
  AES-256-GCM encrypted file (`~/.config/token-usage/secrets.enc`) is used.
  `config.yaml` only stores the last six characters of a key (`ExtractKeyID`);
  keys of six or fewer characters are not stored at all.
- **Local tool accounts** persist only a tool + pointer (`source: local`,
  `local_tool`, `local_ref`, optional `local_home`). Every query re-reads the
  source tool's credential so rotation/sign-out is visible. Discovery never
  writes another tool's files. Import reuses an existing account when the
  same provider already stores the same key (keeping the already-added
  account), updates a changed local ref in place for the same label, and
  native presets do not auto-write `default_account`.
- **Official CLI providers** (Antigravity `agy`, Volcano `arkcli`, Bailian
  `bl`, Codex) use the CLI's own login state or isolated `HOME` /
  `$CODEX_HOME`. TU never calls OAuth refresh endpoints and never rewrites
  token JSON fields. Explicit `codex eval` may send minimal, user-confirmed
  probe requests to the official Codex Responses endpoint using the active
  access token read-only; it stores only whitelisted/truncated evidence and
  never refreshes or persists credentials. All other Codex list/status/doctor
  paths remain offline and read-only.
- **Managed snapshots** (Codex and agy) store raw file bytes with mode 0600
  under `~/.config/token-usage/{codex,agy}/accounts/`; names in metadata are
  user-facing labels, paths use opaque hashed IDs.
- **Caches** live under `~/.config/token-usage/` (provider CLI caches, Codex
  per-account quota cache, Claude cache/debug log when enabled). They are
  short-lived best-effort artifacts and never contain full secrets in names.

## Safety invariants

- **Read-only commands**: `list`, `status`, `doctor` read paths, bare
  `provider`, and every `--dry-run` must not create config or session files or
  mutate `~/.codex`, `~/.gemini`, or the credential store.
- **Destructive actions + interactive targets**: account/provider removal
  previews its impact and asks for confirmation; non-interactive runs require
  `--yes`. Account-targeting commands accept an omitted argument and use the
  shared interactive picker with masked identities and search, so users do
  not need to memorize long account names. Interactive pickers never run
  non-interactively: missing targets return a clear error with candidates.
- **Atomic writes + locks**: config, secrets, snapshots, active auth/token
  files, and session manifests use temp-file/rename writes with restrictive
  permissions. Cross-process locks guard credential and account stores.
- **Symlink policy**: reads may follow links to regular files; config/secrets,
  managed store, and Codex/agy active auth/token writes reject symlinks and
  non-regular files. Discovery skips symlinks. Self-update intentionally
  resolves a symlink to the running binary and replaces the target.
- **Process/daemon checks**: switching auth requires no live Codex/agy
  process owned by the current user, and stops/restarts the official daemon
  or shared server when running. Do not weaken these checks for tests; make
  integration tests isolate or skip host-process-dependent cases instead.
- **Codex session sharing**: `unscope`/`restore`/`repair` preserve the exact
  first-line byte length (padding with trailing spaces), edit only metadata,
  back up original header bytes and SQLite creator values, validate manifests,
  lock rollout/thread writers, and never touch `thread_history_1.sqlite`.
  SQLite access uses the external `sqlite3` CLI on disposable temp copies for
  reads and resolved non-symlink targets for writes; missing `sqlite3` must
  fail closed before any file is modified.
- **Child environments**: every external CLI inherits
  `envutil.SanitizedEnv(...)`, stripping `TOKEN_USAGE_*`, `OPENAI_*`,
  `CODEX_*`, cloud/provider secrets while preserving explicit overrides such as
  isolated `HOME`/`CODEX_HOME`.
- **Display safety**: untrusted names/errors/notes pass through
  `display.SanitizeControl` (C0/C1 controls and bidi controls removed) and
  account labels through `display.MaskAccount` where rendered as identities
  (including numeric labels with separators/suffixes). Exhausted subscription
  accounts move to a dedicated section before pay-as-you-go, render as muted
  whole rows, disable severity colouring for all their window cells, and
  sort by the latest reset among exhausted windows; recovery time is shown
  explicitly so colour-free output remains distinguishable.
- **i18n**: every user-facing command/flag help, error, and label is keyed in
  both `en.json` and `zh.json`; tests enforce key parity.

## External contracts and intentional constants

- Provider base URLs are centralized in `internal/provider/endpoints.go` and
  used by catalog templates, local discovery, and default query clients.
  `EndpointCodexResponsesPath` is the explicit probe path used only by
  `codex eval`; probe requests follow the Codex client headers
  (`ChatGPT-Account-ID`, `originator: codex_cli_rs`, sanitized UA) and treat
  `timing_metrics.engine_ids` / `openai-model` as optional routing evidence.
- Config defaults (concurrency 5, color thresholds 50/80, cache TTLs,
  request cooldowns) live near their consumers. Provider-version pins such as
  `codexClientUA = "codex-cli/0.177.4"`, Codex session schema assumptions
  (`account_scoped`, `creator_*`, `state_5.sqlite`), and the Antigravity CLI
  1.5.22+ requirement are deliberate compatibility contracts: update them
  only with matching tests and README notes.
- Storage paths under `~/.config/token-usage/`, `~/.codex/`, and
  `~/.gemini/antigravity-cli/` mirror the upstream tools' layouts.

## Documentation ownership

- `AGENTS.md`: short operational rules for agents; no duplicated README prose.
- `README.md` / `README.zh-CN.md`: user-facing install, commands, config, env,
  security notes; keep both languages behaviorally aligned.
- `CONTRIBUTING.md`: human workflow and review expectations.
- `SECURITY.md`: vulnerability disclosure and scope.
- `docs/architecture.md`: this file — design/security trade-offs and invariants.
- `internal/i18n/*.json`: exact user-visible CLI strings.

## Validation notes

- Unit tests isolate `HOME`/`USERPROFILE` and local-tool env overrides, disable
  the real keyring, and use fakes/httptest rather than live APIs.
- `test/integration_test.go` builds the real binary with an isolated env; its
  Codex write-path check skips when a current-user Codex process is running
  (the product correctly refuses to modify auth while Codex is active). CI
  exercises the full path.
- External CLI availability tests use package seams (for example
  `antigravityAvailable`) instead of probing the real PATH.
  `scripts/ci-check.sh` mirrors CI locally, including clean-PATH race tests,
  cross-compilation, and optional WSL Windows tests; see
  [`CONTRIBUTING.md`](../CONTRIBUTING.md#before-you-push) for commands.
