# Architecture and design rationale

This document explains internal constraints that are not obvious from the CLI
help or package names. User-facing usage lives in [`README.md`](../README.md)
and [`README.zh-CN.md`](../README.zh-CN.md); agent instructions live in
[`AGENTS.md`](../AGENTS.md).

## Package responsibilities

| Path | Responsibility |
| --- | --- |
| `cmd/token-usage/` | Process entrypoint only. |
| `internal/cmd/` | Cobra commands, interactive flows, output, update/alias logic, GUI CLI wiring and HTTP API adapter (incl. async login/eval jobs, Codex/agy management, session maintenance, update/alias/completion, JSON export/import). |
| `internal/webui/` | Embedded local web UI server: loopback binding, per-process token auth, Host/Origin checks, security headers, static assets, browser opener. |
| `internal/config/` | Versioned YAML config, defaults, path/env resolution. |
| `internal/auth/` | Keyring storage with AES-256-GCM encrypted fallback, locks. |
| `internal/localtools/` | Read-only discovery and live re-resolution of local agent logins. |
| `internal/provider/` | Quota query implementations, caches, shared provider endpoints, explicit minimal Codex Responses probes. |
| `internal/codex/` | Codex auth snapshots, login/switch/daemon checks, session metadata repair. |
| `internal/agy/` | Antigravity token snapshots, isolated query homes, safe switching. |
| `internal/display/` | Account masking, terminal-control sanitization, quota percentage formatting. |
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
  token JSON fields. On WSL/Linux, `agy`'s active token slot is resolved once
  from the `antigravity-oauth-token-unified-session` marker/unified file and
  shared by reads, switch snapshot saves, adopt candidates, and switch
  verification; unified mode never falls back to the legacy token file. On
  native Windows, `agy` switches update both Windows Credential Manager and
  the file-backed token mirror (including already-active sync), and isolated
  per-account `agy` profile queries mark the child session
  as SSH-only so the official CLI stays file-backed inside the profile home.
  `agy login` runs the official CLI in an isolated temporary HOME/file-backed
  mode and saves only the resulting snapshot, leaving the active login and
  Credential Manager untouched. Explicit `codex eval` may send minimal, user-confirmed probe requests to the
  official Codex Responses endpoint using the active access token read-only;
  it stores only whitelisted/truncated evidence and never refreshes or persists
  credentials. All other Codex list/status/doctor paths remain offline and
  read-only.
- **Managed snapshots** (Codex and agy) store raw file bytes with mode 0600
  under `~/.config/token-usage/{codex,agy}/accounts/`; names in metadata are
  user-facing labels, paths use opaque hashed IDs.
- **GUI (local web UI)**: `token-usage gui` starts an in-process server whose
  HTTP adapter reuses the same config, provider, localtools, Codex/agy, auth,
  display, and i18n helpers as the CLI and covers every CLI capability
  (Overview, Accounts, Import, Codex, Gemini, Settings). It binds only
  `127.0.0.1` with a random per-process token (URL fragment, then
  `Authorization: Bearer` / `X-TU-Token` header), Host/Origin/Sec-Fetch-Site
  checks, no CORS, and strict CSP. Browser responses never contain API keys
  or raw secrets — only key suffixes (`key_id`), masked identities
  (`display.MaskAccount`), and sanitized strings. GETs never create config or
  session files or mutate credentials; network/process-bearing read-only GETs
  are limited to quota queries (normal short-lived caches), the lazy Codex
  reset-credit detail endpoint (same per-account lock/pacer/cooldown and a
  short cache; read-only, never consumes cards), update check, and doctor
  checks, plus read-only Codex/agy status/daemon/process/session inspection.
  GUI quota reminders evaluate from cached data only while the page is open;
  browser notifications are opt-in and no background daemon is added. Writes
  keep CLI locks, atomic writes, rollbacks, process/daemon checks, and
  explicit confirmation (`confirm: true` on removal and other
  high-risk endpoints). Codex/Gemini login and eval run as in-memory, bounded,
  cancelable background jobs whose lifetimes are independent of request
  contexts; Codex login runs the official CLI with an empty stdin (no terminal
  prompt fallback), `agy login` exposes a validated/bounded stdin-line input
  for the official CLI's automatic authorization-code prompt (never stored or
  echoed), and eval requires explicit confirmation plus read-only auth
  validation before sending minimal probes. Session unscope/restore/repair support dry-run
  previews and require confirmation for writes; self-update requires
  confirmation and reuses the CLI's checksum-verified replacement without
  auto-restart; alias edits require confirmation and reuse CLI rc-file
  backup/foreign-alias refusal (Windows unsupported); account JSON export is
  metadata-only and import never echoes keys. Master-password unlock is
  submitted via `POST /session/unlock`, cached in server memory only, and
  never prompts on terminal stdin: server mode sets the auth prompt callback
  to return `auth.ErrMasterPasswordLocked`. Environment behavior is
  intentionally split: native Windows uses the Windows profile/Credential
  Manager; WSL/Linux uses the WSL/Linux environment (no cross-environment
  writes; under WSL, Codex `list`/`status` may inspect Windows auth files
  read-only to warn when both sides share the exact same `refresh_token`).
  See [`gui.md`](gui.md) for the API, UI, and operation mapping.
- **Caches** live under `~/.config/token-usage/` (provider CLI caches, Codex
  per-account quota + reset-credit detail cache, Claude cache/debug log when
  enabled). They are short-lived best-effort artifacts and never contain full
  secrets in names or raw tokens.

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
- **Quota percentage precision & exhaustion**: raw provider percentages stay
  `float64` through models and JSON (`percent`/`remaining` may be fractional;
  whole values still serialize as numbers, e.g. `35`). Display formatting
  rounds to at most 2 decimal places, trims trailing zeros, and shows
  `<0.01%` for positive values that round to `0.00%`. Exhausted classification
  is only provider-explicit exhausted status or raw used >=100%; never infer
  exhaustion from rounded display values (99.5% used is not exhausted and
  stays in its normal group).
- **Web UI security**: loopback-only `127.0.0.1` binding; per-process random
  token (constant-time compare) on `/api/*` via `Authorization: Bearer` or
  `X-TU-Token`; Host allowlist (`127.0.0.1`/`localhost` plus bound port);
  Origin equal to the local origin when present and rejection of
  `Sec-Fetch-Site: cross-site`; no CORS headers, `OPTIONS` and unsupported
  methods rejected; CSP (`default-src 'self'`, no external assets),
  `nosniff`, frame deny, `Referrer-Policy: no-referrer`, `Cache-Control:
  no-store`; 64 KiB request body cap and malformed-JSON 400; no access/body
  logging. Never return raw keys/secrets or request bodies; only key suffix
  (`key_id`), masked identities, sanitized labels/errors, and the `gui.*` i18n
  subset. Account export is metadata-only (`provider`, `name`, `key_id`);
  account JSON import never echoes `api_key` in responses or errors. Async
  jobs (Codex/Gemini login/eval) live in an in-memory bounded registry
  (completed jobs pruned/capped), run with background contexts independent of
  request lifetimes, are cancelable, and cap/sanitize retained output (~32 KiB);
  job input is bounded, forwarded to the child stdin only, and never retained
  or echoed; results never include raw secrets. Master-password middleware returns 423
  except `GET /meta`, `POST /session/unlock`,
  `POST /actions/settings/language`, `GET /doctor`, and `GET /catalog`; unlock
  stays in memory and is never persisted or logged.
- **Web UI writes/confirmations**: read-only GETs never create config or
  session files or mutate credentials; quota GETs use normal caches, while
  update check, doctor, and Codex/agy status/session inspection are the only
  network/process reads and remain non-mutating. Writes reuse CLI locks,
  atomic 0600 writes, rollback, process/daemon checks, and serialized access
  to shared stores/rc files. Explicit `confirm: true` is required for
  account/provider removal, Codex session writes (after a `dry_run` preview
  that writes nothing), `codex eval` (quota-consuming probes; validates the
  active login read-only and masks the report), self-update install
  (checksum-verified CLI helper, no automatic restart/quit), and alias
  install/uninstall (rc-file backup via `removeAlias`, foreign-alias refusal,
  Windows unsupported). Codex login subprocesses get an empty stdin reader
  (no terminal prompt fallback; device auth is an explicit request option);
  `agy login` runs in an isolated file-backed HOME and accepts a single
  bounded authorization-code line through the job input endpoint without
  logging or echoing it.
  WSL/native-Windows environment separation is preserved; the UI shows the
  platform and config path from `/meta`.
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
