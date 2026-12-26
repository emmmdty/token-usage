# Graphical interface (GUI)

`token-usage gui` (alias `token-usage web`) starts an embedded local web UI
from the same Go binary. It uses an iOS/iPadOS-inspired responsive interface
while keeping the CLI's safety rules, and it covers every CLI capability:
quota, accounts/providers, local import, JSON export/import, Codex
login/adopt/switch/sessions/eval, Gemini (agy) login/adopt/switch, update,
alias, shell completion, language, and diagnostics. There is no Node build step and no new
Go/JavaScript dependency: the frontend is plain HTML/CSS/JS embedded with
`go:embed`.

User-facing usage lives in [`README.md`](../README.md) and
[`README.zh-CN.md`](../README.zh-CN.md). Shared package/credential invariants
live in [`architecture.md`](architecture.md).

## Command and lifecycle

- Command: `token-usage gui` with alias `web`, plus resident `token-usage tray` (aliases `daemon`, `bg`).
- Flags (`gui`): `--port <int>` (default `0` picks a free ephemeral port),
  `--no-open` (do not launch the browser), `--app` (open in a standalone
  chromeless Edge/Chrome `--app=` window when available, falling back to the
  default browser). Global `--lang` and `--no-color` are accepted.
- Resident mode (`tray`): acquires a single-instance lock
  (`~/.config/token-usage/cache/tray.lock`), hosts the same loopback GUI
  server, periodically warms `overview-snapshot.json` (`--interval`, default
  `5m`, min `1m`), and sends deduplicated OS notifications (Windows tray
  balloon / Linux `notify-send`, disable with `--no-notify`). On Windows,
  `tray` attaches a pure-Go Win32 system tray icon with left-click standalone
  dashboard launch and right-click Codex/agy quick switching.
- Startup:
  1. The command sets the master-password prompt callback to return
     `auth.ErrMasterPasswordLocked`, so a locked vault never tries to read the
     server process's stdin.
  2. It builds the `/api/v1/*` handler from a backend adapter that resolves the
     config path per request through the existing `getConfigPath` seam.
  3. `webui.New` binds `127.0.0.1` with a per-process token and prints the
     started message with `Server.URL()` (`http://127.0.0.1:<port>/#token=...`).
  4. Unless `--no-open`, it calls `webui.OpenBrowser(server.URL())`; failures
     print the open-failed message with the URL so the user can open it
     manually.
  5. It serves until Ctrl+C/interrupt or an authorized
     `POST /api/v1/actions/quit`; cancellation triggers graceful shutdown.
     In-memory async jobs (Codex/Gemini login/eval) are abandoned when the
     server stops.
- Browser launcher: Linux uses `xdg-open`; macOS uses `open`; Windows uses
  `rundll32 url.dll,FileProtocolHandler <url>`; WSL (detected from
  `WSL_DISTRO_NAME`/`WSL_INTEROP`) tries `wslview`, then
  `cmd.exe /c start "" <url>`, then falls back to the Linux path. The process
  is started with `exec.Command` without shell concatenation of the URL, and
  the server does not wait for the browser to exit.

- **Standalone Wails v2 Desktop App (`desktop/`)**: lives in an isolated Go
  sub-module (`desktop/go.mod`) importing `desktopcore`, reusing 100% of the
  embedded frontend assets (`internal/webui/assets`) and authenticated
  `/api/v1/*` backend (`desktop_app: true` in `/api/v1/meta`) without pulling
  Wails or CGO into the CLI binary. On boot, the WebView retrieves the
  per-process random token via the Wails IPC binding `App.GetSessionToken()`
  (never exposed to any external browser). Closing the window hides it to the
  native system tray on Windows (using the embedded application icon resource)
  and exits cleanly on headless-tray Linux builds (`TraySupported() == false`).
  Overview supports a one-click **Compact** density toggle (which also snaps
  the Wails window between `1180×780` and `440×740` via
  `App.ToggleCompactWindow()`), defaults to **By provider** grouping (dedicated
  provider sections with active/best-remaining summaries for multi-account
  providers such as Codex, Antigravity, and OpenCode, a shared grid for
  single-account subscriptions, and a collapsed pay-as-you-go balance drawer at
  the bottom, with a one-click toggle back to **By plan**), highlights active
  accounts across managed and local-active providers (`active`/`default` fields
  in quota/account responses), and Settings exposes **Appearance**
  (System / Light / Dark), **Launch at login** (`GET /api/v1/autostart`,
  `POST /api/v1/actions/autostart`), **Quota alert thresholds**
  (`POST /api/v1/actions/settings/thresholds`), and **Workspace bindings**
  (`GET /api/v1/bindings`, `POST /api/v1/actions/bindings/{set,remove,apply}`
  with explicit `confirm: true` and running-process conflict protection).

## Architecture

```text
token-usage gui (internal/cmd/gui*.go)
  ├─ HTTP API adapter (/api/v1/*)
  │    ├─ config / provider / localtools / codex / agy / auth
  │    ├─ async job registry (Codex/Gemini login/eval; in-memory, cancelable)
  │    ├─ display (masking, sanitization, percent formatting)
  │    └─ i18n (messages subset)
  └─ internal/webui.Server
       ├─ loopback listener + token/Host/Origin/security middleware
       ├─ embedded assets (internal/webui/assets via go:embed)
       └─ browser opener
```

### Package responsibilities

| Path | Responsibility |
| --- | --- |
| `internal/cmd/gui*.go` | CLI wiring (`gui`/`web`, flags, signal context, browser open), HTTP handlers/business adapter reusing existing core helpers, shared doctor check collector, language persistence, in-memory async job registry for Codex/Gemini login/eval (including job stdin input), Codex/agy management endpoints, session maintenance, update/alias/completion/export/import adapters. |
| `internal/webui/` | `Server` lifecycle (`New`, `URL`, `Token`, `Port`, `Handler`, `Serve`, `Shutdown`), loopback binding, per-process token auth, Host/Origin checks, security headers, routing (`/api/*`, `/`, `/assets/*`), authorized quit handling, `OpenBrowser`. |
| `internal/webui/assets/` | Plain `index.html`, `app.css`, `app.js`, and `icon.svg` embedded into the binary; no Node build, no external fonts/CDNs/assets. |
| `internal/auth/` | Additive master-password seam: `ErrMasterPasswordLocked`, `SetMasterPasswordPrompt`, `IsMasterPasswordLocked`, `SubmitMasterPassword`; existing env/cached-password precedence stays intact. |
| `internal/i18n/` | Additive `Messages(lang, prefix)` returning catalog entries for `/meta`; both `en.json` and `zh.json` must keep key parity. |
| `internal/display/` | Masked identities, control-character sanitization, decimal percentage formatting (`PercentValue`/`Percent`). |

Existing Go tests and builds are unaffected: the GUI stays in the same module
binary, `internal/webui` has no provider/business logic, and the command
adapter calls the same config/provider/Codex/agy helpers as CLI commands.

## Security model

### Network exposure

- The server binds `127.0.0.1:<port>` only (never `0.0.0.0` or `::`). Port `0`
  asks the OS for a free port.
- Every request's `Host` header must be `127.0.0.1:<bound-port>` or
  `localhost:<bound-port>`; otherwise `403` (DNS-rebinding protection).
- API requests with an `Origin` header must match
  `http://127.0.0.1:<bound-port>` or `http://localhost:<bound-port>`;
  otherwise `403`. `Sec-Fetch-Site: cross-site` is rejected with `403`.
- No CORS headers are ever emitted; `OPTIONS` returns `403`; unsupported
  methods return `405`.
- Static assets are served on `GET`/`HEAD` only, without token
  authentication, and contain no secrets. Unknown paths and traversal
  attempts return `404`.

### Per-process token

- 32 random bytes encoded with `base64.RawURLEncoding` are generated per
  process. The token is included in the printed URL fragment
  (`/#token=...`), which browsers do not send in HTTP requests or referrers.
- API requests authenticate with `Authorization: Bearer <token>` or
  `X-TU-Token: <token>`, compared in constant time. Missing/wrong tokens get
  `401` JSON.
- The frontend reads the token from the URL fragment (or session storage),
  strips the fragment with `history.replaceState`, and attaches the header to
  API calls. Treat the printed URL as sensitive while the server is running.

### Headers and browser isolation

All responses carry:

- `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src
  'self'; img-src 'self' data:; font-src 'self'; connect-src 'self';
  media-src 'none'; object-src 'none'; base-uri 'none'; form-action 'self';
  frame-ancestors 'none'`
- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Referrer-Policy: no-referrer`
- `Cache-Control: no-store`

Correct `Content-Type` is set for HTML/CSS/JS/SVG/JSON. The UI loads no
external fonts, styles, scripts, or images.

### No-secret rule and input hygiene

- The browser never receives API keys or raw tokens. Responses only expose
  the stored key suffix (`key_id` from `auth.ExtractKeyID`), masked identities
  (`display.MaskAccount`), and control-character-sanitized strings
  (`display.SanitizeControl`) for provider names, labels, notes, and errors.
- `GET /quota` sanitizes `provider_display`, `provider_short`, `provider_code`,
  `name`, `error`, and `quota.note`; `quota.account` is a masked/sanitized
  identity or empty. Local import scans never include the `Secret` field.
- Codex/agy endpoints mask active accounts, identity fields, and plan/status
  text, sanitize paths/warnings/notes/process commands, and never return raw
  Codex `AccountID` values or token JSON. `GET /codex/sessions` and session
  operation results are sanitized; session backup manifests stay internal.
- Account JSON export contains only `provider`, `name`, and `key_id` (suffix)
  metadata. JSON import accepts raw file text that may contain API keys, but
  neither responses nor errors ever echo `api_key`; results contain only the
  masked account display and a localized reason.
- Async job output is captured from the child process line by line, sanitized
  on read, and capped (about 32 KiB of retained output). Job messages and
  results are sanitized. Codex login output intentionally shows the official
  CLI's browser URL/device code so the user can finish sign-in; agy login
  output masks email addresses and, when the official CLI requests an
  authorization code, accepts it through `POST /jobs/{id}/input` without
  echoing it in responses, output, or errors. Nothing is persisted by the GUI
  beyond the normal managed snapshot.
- The shell completion script is trusted output generated from the CLI's own
  Cobra command tree (JSON-encoded, not treated as untrusted text).
- Request bodies are capped (for example 64 KiB); malformed JSON returns
  `400` with a localized error. The server adds no access logging and no
  request-body logging.
- The UI escapes untrusted values before inserting HTML (or uses
  `textContent`); all visible UI text comes from `gui.*` i18n messages
  delivered through `/meta` (product names and numbers are literals).

### Master-password unlock

- Locked-state middleware checks `auth.IsMasterPasswordLocked()`. While
  locked, all routes return `423` `{"error": "...", "code":
  "master_password_locked"}` except: `GET /meta`, `POST /session/unlock`,
  `POST /actions/settings/language`, `GET /doctor`, and `GET /catalog`. All
  new Codex, agy, job, update, alias, completion, export, and import routes
  are protected by this middleware.
- `POST /session/unlock` accepts `{"password":"..."}`. An empty password is
  `400` (`gui.api.master_password_empty`); failures return `400`
  `{"error": "...", "code": "master_password_invalid"}`; success returns
  `{"ok":true,"locked":false}`.
- `auth.SubmitMasterPassword` caches the password in process memory and
  verifies it by decrypting the existing secrets file when present; failures
  clear the cached password. `TOKEN_USAGE_MASTER_PASSWORD` and an already
  cached password still take precedence over prompting.
- In server mode the prompt callback returns `ErrMasterPasswordLocked`; the
  password is never persisted, logged, or requested through terminal stdin.
  The UI opens an unlock sheet on `423` and reloads data after unlock.

### Writes, confirmations, and environment isolation

- **Read-only GETs**: all GET endpoints are read-only with respect to config,
  credentials, and session files. They never create config/session files or
  mutate credentials. Some GETs perform network or process checks instead of
  plain local reads: `/quota` queries providers (with the normal short-lived
  caches, bypassed by `?refresh=1` up to per-account minimum intervals),
  `/update/check` contacts GitHub Releases, `/doctor` runs its network
  reachability check, and `/codex`, `/codex/reset-credits`, `/agy`, and
  `/codex/sessions` inspect daemon/process/session state and cached quota
  metadata read-only. `POST /actions/import/scan` is also read-only.
- **Write actions**: writes reuse existing CLI paths: cross-process locks,
  atomic 0600 writes, rollback on save failures (including secret deletion),
  same name validation, and process/daemon checks for managed Codex/agy
  switching. The Codex/agy adopt, Codex session maintenance, alias, and JSON
  import endpoints are serialized where they touch shared files or stores.
- **Explicit confirmations**: the UI shows confirmation sheets for destructive
  and high-risk operations, and the API enforces `confirm: true` where noted.
  Destructive account/provider removal requires `confirm: true`; removing
  without it returns `400` (`gui.api.confirm_required`). Managed switches
  surface warning text plus any daemon/server-restart error in the response.
- **Codex login**: `POST /actions/codex/login` runs the official `codex login`
  in an isolated `CODEX_HOME` with an empty stdin reader (no terminal/TTY
  prompts or fallback; device auth is an explicit option). The active
  auth file is not changed. The job's captured output is shown live and can
  be canceled; success saves a managed snapshot like the CLI.
- **agy login**: `POST /actions/agy/login` runs the official `agy login` in an
  isolated temporary HOME with file-backed token mode on Windows, so the
  active login files, shared server, and Credential Manager are untouched.
  Captured output is live and cancelable; `POST /jobs/{id}/input` forwards a
  bounded authorization code/URL line to the job's stdin without logging or
  echoing it (the official CLI falls back to this in SSH or headless
  sessions). Success saves the resulting token file as a managed snapshot.
- **Codex eval**: `POST /actions/codex/eval` requires `confirm: true` (no
  probes are sent without it), validates the active login exactly like
  `codex eval` (access and refresh tokens, ChatGPT auth mode or empty, not
  expired with 60-second skew, non-empty account ID), reads auth tokens
  without refreshing or rewriting them, sends the same minimal official
  Responses probes, and returns a masked/sanitized community heuristic report
  (not an official OpenAI verdict). The UI warns that it consumes a small
  amount of quota and uses an explicit confirmation sheet.
- **Codex session maintenance**: `/codex/sessions/{unscope|repair|restore}`
  support `dry_run: true` previews that write nothing; a non-dry-run call
  requires `confirm: true`. The manager keeps the CLI safety behavior:
  first-line byte length preserved, versioned backups under
  `~/.config/token-usage/codex/session-backups/`, integrity checks on restore,
  daemon stop/process refusal, store/rollout/thread locks, `sqlite3` fail-closed
  behavior, and `thread_history_1.sqlite` untouched.
- **Self-update**: `POST /actions/update/install` requires `confirm: true`,
  re-checks GitHub Releases, downloads the matching binary, verifies the
  release `checksums.txt` SHA-256, and replaces the executable using the same
  helpers as `update`. The server never restarts or quits automatically; the
  response reports `restart_required: true` and the UI tells the user to quit
  and relaunch.
- **Shell alias / rc files**: alias install/uninstall require
  `confirm: true`, refuse foreign `tu` aliases, and reuse the CLI's rc-file
  detection/backup behavior (`removeAlias` backs up the rc file before
  rewriting). Windows is unsupported and returns a clear error (GET `/alias`
  reports `supported: false` with a localized platform message instead of
  failing). Shell completion generation is read-only and returns the same
  script as `completion`.
- **Account JSON**: export is metadata-only and never includes keys. Import
  parses the uploaded JSON text, stores keys in the credential store, saves
  config per entry with rollback/key deletion on failure, masks result rows,
  and never echoes keys. The UI warns that the chosen file may contain API
  keys before sending it.
- **Custom provider definition**: `POST /actions/providers/add` creates or
  enables a custom provider definition without an account, using the same
  non-interactive validations as `provider add` (valid ID/conflict checks,
  equivalent provider check, built-in query type, required base URL).
- **Environment isolation**: native Windows binaries use the Windows profile
  and Windows Credential Manager; WSL/Linux binaries use the WSL/Linux
  environment. There is no cross-environment config or file access. `/meta`
  reports `platform`, `is_wsl`, and `config_path`; the UI header shows the
  detected environment and Settings shows the full config path (also available
  as the header chip tooltip). WSL import scanning offers an explicit
  `include_windows` toggle (defaulting to the configured `scan_windows`
  behavior, which is off under WSL unless set). Native Windows `agy` reads and
  switches its active login through Windows Credential Manager on desktop and
  file-backed token files over SSH (mirroring both stores with rollback, so
  desktop and SSH switches stay aligned); isolated quota queries for non-active
  managed accounts run there too in isolated profile homes using the CLI's
  file-backed token mode without touching Credential Manager.

## HTTP API reference

All routes live under `/api/v1/`. Payloads are UTF-8 JSON. Errors use
non-2xx statuses with `{"error":"<localized message>","code":"<optional
machine code>"}` (for example `master_password_locked` on `423`,
`confirm_required` on `400`, `job_not_found` on `404`,
`update_check_failed` on `502`). Request bodies are limited to about 64 KiB;
malformed JSON returns `400`. Responses do not include access/body logs. GET
endpoints are read-only with respect to config, credentials, and session
files (see network exceptions above).

### Endpoints

| Method and path | Purpose | Request / key behavior |
| --- | --- | --- |
| `GET /meta` | UI bootstrap metadata | No lock; loads config read-only. Returns version, language/languages, platform/is_wsl, config path/existence, keyring/master-password state, first-scan flag, visible account count, color thresholds, and `gui.*` messages. |
| `POST /session/unlock` | Unlock master password | No lock. Body `{"password":"..."}`; validates/caches in memory via `auth.SubmitMasterPassword`. |
| `GET /quota` | Quota overview | Optional `?refresh=1` bypasses short-lived caches (respecting per-account minimum intervals). Serializes concurrently with a mutex because the force-refresh flag is process-global; resets it after the request. Includes optional `runways`, `pinned_accounts`, and `hidden_accounts`. |
| `GET /quota/cached` | Cached quota snapshot | Strictly read-only; returns the last sanitized overview snapshot from disk without making network calls (`cached: false` when absent). |
| `GET /quota/stream` | Streaming quota overview (NDJSON) | Emits newline-delimited JSON frames over authenticated `fetch()`: an immediate `snapshot` frame when cached (unless `?refresh=1`), per-account `item` frames as queries complete, and a final sorted `done` frame with `runways`. |
| `POST /actions/preferences/accounts` | Pin or hide overview accounts | Body `{"provider":"...","account":"...","pinned":true,"hidden":false}`. Persists `pinned_accounts`/`hidden_accounts` in `config.yaml` (pinning auto-unhides; hiding auto-unpins). |
| `GET /accounts` | Accounts/providers view | Read-only; no config creation/writes. Lists configured providers plus managed Codex/agy snapshots with masked identities, statuses, key suffix, default/active flags. |
| `GET /catalog` | Add account/provider catalog | Read-only. Existing key-accepting providers, unconfigured templates, custom query type, and CLI provider availability/plans. |
| `POST /actions/import/scan` | Scan local logins | Read-only scan; body `{"include_windows":false}` (defaults to configured behavior; WSL default false). Returns candidates without secrets and notes. |
| `POST /actions/import/apply` | Import selected candidates | Body `{"include_windows":false,"ids":["..."],"mark_done":true}` (`mark_done` defaults to `true` when omitted). Re-scans, validates selected candidates live before writing, imports/reuses accounts, updates `first_scan_done` when `mark_done` is true, saves config (creating it if absent), returns per-item results. |
| `POST /actions/accounts/add-key` | Add manual API key/provider account | Body `{"provider_id":"","template_id":"","query_type":"","base_url":"","display_name":"","account":"main","api_key":""}`. Existing preset/custom or template/custom creation; validates live before storing; rollback on save failure. Rejects CLI-login providers (`antigravity`/`volcengine`/`bailian`) here. |
| `POST /actions/accounts/add-cli` | Add CLI-login account | Body `{"provider_id":"antigravity\|volcengine\|bailian","plan":"coding\|agent"}`. Checks availability, validates live, creates/reuses matching account (antigravity source `local`, volcengine `arkcli` with plan, bailian `cli`). |
| `POST /actions/accounts/rename` | Rename account | Body `{"provider":"...","account":"...","new_name":"..."}`. Config accounts and managed Codex/agy snapshots; same validation and key-move rollback as CLI. |
| `POST /actions/accounts/default` | Set default account | Body `{"provider":"...","account":"..."}`. Config accounts only; managed returns not supported. |
| `POST /actions/accounts/remove` | Remove account | Body `{"provider":"...","account":"...","confirm":true}`. Requires `confirm`; removes managed snapshot or config account + manual key with rollback. |
| `POST /actions/accounts/switch` | Switch managed Codex/agy login | Body `{"provider":"codex\|antigravity","account":"...","stop_processes":false,"confirm":false}`. Uses existing manager (`Switch`), preserves process/daemon checks and warnings. When active Codex processes block switching, returns `409` `processes_running` with sanitized `processes`; passing `stop_processes: true` requires `confirm: true` (`400 confirm_required` otherwise). |
| `POST /actions/providers/enable` | Enable/disable provider | Body `{"provider":"...","enabled":true}`. Presets and custom providers. |
| `POST /actions/providers/remove` | Remove/disable provider | Body `{"provider":"...","confirm":true}`. Requires `confirm`; custom removes provider and stored keys with rollback; preset is disabled only. |
| `POST /actions/providers/add` | Create/enable custom provider definition | Body `{"provider_id":"my-glm","query_type":"zai-glm","base_url":"...","display_name":""}`. No account is created; uses the same validations as non-interactive `provider add`; saves config. |
| `POST /actions/accounts/add-from-opencode` | Reuse a custom provider key from OpenCode auth.json | Body `{"provider_id":"...","account":"...","opencode_entry":"minimax-cn"}`. Existing custom provider only; resolves the key locally, validates live, stores a local pointer (`source: local`, `opencode_auth`) without copying the key into config; mirrors `add --from-opencode`. |
| `POST /actions/settings/language` | Change language | No lock. Body `{"language":"en\|zh"}`. Saves config and updates process i18n; UI reloads to fetch new messages. |
| `GET /doctor` | Diagnostics | No lock; runs the shared read-only checks (including network reachability). Returns `ok`, failed count, and checks; HTTP 200 even with failed checks. |
| `GET /jobs/{id}` | Poll async job | Returns the current job JSON. Unknown ID -> `404` `{"error":"...","code":"job_not_found"}`. |
| `POST /jobs/{id}/cancel` | Cancel async job | Cancels the job context and returns the current job JSON. |
| `POST /jobs/{id}/input` | Send stdin line to interactive job | Body `{"input":"..."}` (one non-empty line, max 4096 bytes, no control characters). Forwarded to the job's child stdin without echoing/logging; finished/non-input jobs return `400` `job_input_unavailable`. |
| `POST /actions/codex/adopt` | Adopt auth file as managed | Body `{"path":"...","name":"..."}`. Copies into TU-managed storage; source file is never modified; returns masked account. |
| `POST /actions/codex/login` | Start official Codex login | Body `{"name":"","device_auth":false}`. Starts async job `codex_login`; returns `{"job_id":"..."}`. Missing CLI -> `400` `gui.api.cli_unavailable` (`codex`). |
| `POST /actions/codex/eval` | Start low-token eval | Body `{"model":"","deep":false,"confirm":true}`. Requires `confirm: true` (else `400` `confirm_required`, no probes). Validates active auth like `codex eval`, starts async job `codex_eval`; returns `{"job_id":"..."}`. |
| `GET /codex` | Codex status/accounts | Read-only. Combines manager `List` + `Status`: active auth, plans/status, daemon/processes, managed/discovery/conflict counts, warnings/notes, accounts. |
| `GET /codex/reset-credits` | Codex reset-credit details | Query `?account=<name>` required; optional `?refresh=1` (respects per-account minimum interval). Read-only: returns sanitized card count, nearest expiry, and available-card details. Never consumes cards; shares the Codex per-account lock, pacer, cache, and 429 cooldown with quota queries. |
| `GET /codex/sessions` | Session audit | Read-only. Returns session counts, creator fields, legacy/unsupported/risk counters, daemon/processes, SQLite availability/rows, backup summary, pending recovery, warnings. |
| `POST /actions/codex/sessions/unscope` | Preview/apply unscoping | Body `{"dry_run":false,"all":true,"sessions":["id"],"backup_id":"","confirm":false}`. `dry_run` previews; non-dry-run requires `confirm: true`; returns sanitized `SessionOperationResult`. |
| `POST /actions/codex/sessions/repair` | Preview/apply legacy repair | Same body/confirmation rules; repairs legacy-modified rollout files with the manager safety checks. |
| `POST /actions/codex/sessions/restore` | Preview/apply restore | Same body/confirmation rules; optional `backup_id` targets one backup; empty `backup_id` with empty `all`/`sessions` restores all like CLI. |
| `POST /actions/agy/adopt` | Adopt token file as managed | Body `{"path":"...","name":"..."}`. Copies into TU-managed storage; source file is never modified; returns masked account. |
| `POST /actions/agy/login` | Start official agy login in isolated home | Body `{"name":""}`. Starts async job `agy_login` (interactive stdin via `/jobs/{id}/input`); missing CLI -> `400` `cli_unavailable` (`agy`). |
| `GET /agy` | Gemini (agy) status/accounts | Read-only. Combines manager `List` + `Status`: `cli_available`, active token/status, server state, counts, warnings/notes, accounts. |
| `GET /update/check` | Check for updates | Network read-only; contacts GitHub Releases. Returns current/latest, `update_available`, `up_to_date`, `skipped_newer`, release tag. Network/auth errors -> `502` (`update_check_failed`). |
| `POST /actions/update/install` | Install update | Body `{"confirm":true}` required. Re-checks, downloads, verifies SHA-256, replaces binary; returns `updated`/`restart_required`; never restarts/quits. |
| `GET /alias` | Alias status | Read-only. Returns platform support, detected shell, rc file, installed/foreign flags; Windows returns 200 with `supported:false` and localized `platform_error`. |
| `POST /actions/alias/install` | Install `tu` alias | Body `{"confirm":true}` required. Refuses foreign alias and Windows; overwrites TU alias with rc backup; returns `installed`/`overwritten`/`rc_file`. |
| `POST /actions/alias/uninstall` | Uninstall `tu` alias | Body `{"confirm":true}` required. Removes TU alias with rc backup; returns `removed`/`rc_file`. |
| `GET /completion` | Generate shell completion | Query `?shell=bash\|zsh\|fish\|powershell`. Returns `{"shell":"...","script":"..."}`; invalid shell -> `400` (`error.completion.unsupported`). |
| `GET /accounts/export` | Export account metadata | Read-only. Returns `{"accounts":[{"provider":"...","name":"...","key_id":"..."}]}`; no secrets; empty list returns `200` with `[]`. |
| `POST /actions/accounts/import-json` | Import accounts JSON | Body `{"data":"<raw JSON file text>"}`. Parses `accounts` entries (`provider,name,api_key`; empty/legacy provider -> `opencode`); validates/stores each with rollback; returns counts/results without echoing keys. |
| `POST /actions/quit` | Stop server | Authenticated as all API calls; handled by `internal/webui`, replies `{"ok":true}` then calls `OnQuit` asynchronously. |

Tracked async job kinds are `codex_login`, `codex_eval`, and `agy_login`.

### Base shapes and field notes

`GET /meta`:

```json
{
  "version": "0.17.0",
  "language": "en",
  "languages": ["en", "zh"],
  "platform": "linux",
  "is_wsl": false,
  "config_path": "/home/u/.config/token-usage/config.yaml",
  "config_exists": true,
  "keyring_available": false,
  "master_password_required": false,
  "locked": false,
  "first_scan_done": false,
  "account_count": 0,
  "thresholds": {"warning": 50, "danger": 80},
  "messages": {"gui.ui.overview": "...", "gui.api.master_password_locked": "..."}
}
```

- `messages` is the subset of the current language's i18n catalog whose keys
  start with `gui.` (`i18n.Messages(i18n.GetLanguage(), "gui.")`), including
  UI strings and backend API error messages. The frontend's `t(key, ...args)`
  substitutes `%s`/`%d`/`%v`.
- `platform` is `runtime.GOOS`; `is_wsl` comes from local-tools WSL detection.
- `account_count` matches the visible unified account set including managed
  snapshots. `master_password_required` reflects the config flag.

`GET /quota` (abridged):

```json
{
  "version": "2",
  "fetched_at": "2026-12-24T12:34:56Z",
  "accounts": [
    {
      "provider": "claude",
      "provider_code": "claude",
      "provider_display": "Claude",
      "provider_short": "Claude",
      "mode": "token-plan",
      "account": "local",
      "account_display": "local",
      "name": "local",
      "quota": {
        "rolling": {
          "status": "ok",
          "percent": 99.6,
          "remaining": 0.4,
          "resetsAt": "2026-12-24T17:00:00Z"
        },
        "weekly": {
          "status": "exhausted",
          "percent": 100,
          "remaining": 0,
          "resetsAt": "2026-12-30T00:00:00Z"
        },
        "monthly": {"status": "none", "percent": 0, "resetsAt": "0001-01-01T00:00:00Z"}
      }
    }
  ]
}
```

- `accounts` is always an array (`[]` when empty).
- Codex accounts may include `quota.resetCredits.availableCount` (from the
  usage response). The GUI card shows the count and nearest expiry by loading
  sanitized details lazily from `/codex/reset-credits`.
- `quota.rolling`/`weekly`/`monthly` use `{status, percent, remaining?,
  resetsAt}`; `remaining` is omitted for `none`/`idle`/unknown windows.
- `percent` and `remaining` are JSON numbers (`float64`) that may be
  fractional (for example `99.6` and `0.4`); whole numbers such as `35` still
  serialize as `35`. The frontend formats with up to 2 decimal places,
  trims trailing zeros, and shows `<0.01%` for a positive value rounding to
  `0.00%`.
- Exhaustion comes only from `status === "exhausted"` (backend sets it for
  provider-explicit exhausted status or raw used `>=100`); never infer it from
  rounded display values. The frontend treats `resetsAt` years `< 2000` as
  absent.

`GET /accounts` (shape):

```json
{
  "providers": [
    {
      "id": "codex",
      "display": "Codex",
      "short": "Codex",
      "mode": "token-plan",
      "enabled": true,
      "custom": false,
      "accepts_key": true,
      "cli_login": false,
      "accounts": [
        {
          "provider": "codex",
          "account": "local",
          "account_display": "local",
          "identity": "",
          "source": "local",
          "source_label": "local login",
          "status": "ok",
          "status_label": "ok",
          "last_verified": "2026-12-24T12:00:00Z",
          "last_verified_label": "just now",
          "key_id": "abc123",
          "default": true,
          "active": false,
          "managed": false,
          "managed_provider": "",
          "plan": ""
        }
      ]
    }
  ],
  "total_accounts": 1
}
```

- Providers include configured presets and custom providers ordered like the
  CLI (billing mode rank, then provider sort key). `accepts_key` marks
  presets opencode/claude/codex or custom providers with a built-in key query;
  `cli_login` marks CLI-login providers (`antigravity`, `volcengine`,
  `bailian`).
- Accounts include visible config accounts and managed Codex/agy snapshots.
  `source` is `manual`/`local`/`arkcli`/`cli`/`managed`; `identity` and
  `account_display` are masked; `key_id` is only the stored key suffix;
  `default` marks the configured default and `active` marks a managed active
  snapshot.

`GET /catalog`: `existing` (configured key-accepting providers with display and
key hint), `templates` (unconfigured templates with `template_id`, display,
vendor, mode, region, query type, base URL, suggested id, key hint), `custom`
(`query_type: "openai-compatible"`), and `cli` (availability/plans for
`antigravity`, `volcengine`, `bailian`).

`POST /actions/import/scan` response:

```json
{
  "is_wsl": false,
  "include_windows": false,
  "candidates": [
    {
      "id": "opaque-hash",
      "tool": "opencode",
      "tool_label": "OpenCode",
      "provider": "opencode",
      "provider_display": "OpenCode Go",
      "mode": "token-plan",
      "account": "local",
      "account_display": "local",
      "source": "OpenCode",
      "kind": "api_key",
      "kind_label": "API key",
      "active": true,
      "supported": true,
      "reason": "",
      "source_path": "/path"
    }
  ],
  "notes": []
}
```

Candidate IDs are stable opaque hashes of the source/provider tuple; no
secret is returned. `POST /actions/import/apply` returns
`{"added":1,"refreshed":0,"skipped":0,"failed":0,"done":true,"results":[{"id":"...","label":"...","status":"added","message":""}]}`
where statuses are `added`/`refreshed`/`skipped`/`failed`.

Add responses (both add-key and add-cli):
`{"ok":true,"provider_id":"...","provider_display":"...","account":"...","account_display":"..."}`.
Removal responses:
`{"ok":true,"provider_removed":false}` for accounts;
`{"ok":true,"provider_removed":true|false,"disabled":bool}` for providers.
Switch response:
`{"ok":true,"account":"...","identity":"masked","switched":true,"already_active":false,"saved_active":false,"warning":""}`.
Simple action responses: `{"ok":true}` (enable, default, rename, unlock) and
`{"ok":true,"language":"zh"}` for language.

`GET /doctor`:
`{"ok":true,"failed":0,"checks":[{"name":"...","status":"OK|WARN|FAIL","detail":"..."}]}`.
`name`/`detail` are sanitized; HTTP status stays 200 even when checks fail,
with `ok:false` and `failed` count.

### Async jobs

Long-running operations (`codex login`, `codex eval`, `agy login`) run as
in-memory jobs so the browser can poll progress and cancel. Jobs are bounded
(completed jobs are pruned after about an hour or capped at 30 entries), have
a cancelable context, and are not tied to the HTTP request's context. Login
and eval timeouts are roughly 11 and 10 minutes. `agy_login` jobs expose a
stdin pipe via `POST /jobs/{id}/input` for the official CLI's automatic
authorization-code prompt; input is validated, bounded, never stored in job
state/output, and never echoed in responses or errors. Job state is lost if
the GUI server process stops.

```json
{
  "id": "j1",
  "kind": "codex_login|codex_eval|agy_login",
  "state": "running|succeeded|failed|canceled",
  "message": "",
  "output": ["line"],
  "result": {},
  "created_at": "2026-12-24T12:00:00Z",
  "finished_at": "2026-12-24T12:01:00Z"
}
```

- `GET /api/v1/jobs/{id}` returns the current job object; unknown IDs get
  `404` with `code: "job_not_found"`.
- `POST /api/v1/jobs/{id}/cancel` cancels the context and returns the current
  job object.
- Start endpoints return `{"job_id":"..."}` immediately. Per the shared job
  contract, a start response may also carry the initial `"job"` snapshot; the
  frontend polls `GET /jobs/{id}` every second while a job is active.
- `output` is sanitized child-process output (login shows browser URL/device
  code), retained up to about 32 KiB. `message` and `result` are sanitized;
  cancellation moves the job to `canceled`; failures use `failed` with a
  localized sanitized message.

### Codex endpoints

`GET /api/v1/codex` (read-only):

```json
{
  "cli_available": true,
  "active_path": "...",
  "store_root": "...",
  "active_exists": true,
  "active_account": "masked",
  "active_plan": "plus",
  "active_status": "ok|missing|expired|no-refresh|error",
  "active_error": "",
  "daemon": "running|stopped|unsupported|unknown",
  "processes": [{"pid": 123, "command": "..."}],
  "managed_count": 0,
  "discovery_count": 0,
  "conflict_count": 0,
  "warnings": ["..."],
  "notes": ["..."],
  "accounts": [
    {
      "name": "work",
      "kind": "active|managed|discovered",
      "active": false,
      "identity": "masked",
      "plan": "plus",
      "status": "ok|expired|no-refresh|conflict|invalid",
      "path": "...",
      "managed_id": "id",
      "has_refresh": true,
      "conflict": false,
      "conflict_paths": ["..."]
    }
  ]
}
```

Arrays are never null (`[]` when empty). Active account, identities, and
warnings are masked/sanitized; raw Codex `AccountID` values are omitted.

`GET /api/v1/codex/reset-credits?account=local` (abridged):

```json
{
  "account_display": "local",
  "available_count": 2,
  "nearest_expiry": "2026-12-25T12:00:00Z",
  "credits": [
    {
      "status": "available",
      "reset_type": "codex_rate_limits",
      "granted_at": "2026-12-21T00:00:00Z",
      "expires_at": "2026-12-25T12:00:00Z",
      "title": "...",
      "description": "..."
    }
  ]
}
```

Only currently usable (unredeemed, locally unexpired) credits are returned.
The response is cached per account (short TTL with jitter; `?refresh=1`
still respects the per-account minimum interval and cooldowns), shares the
pacer and 429 cooldown with quota queries, and never exposes credit IDs or
tokens. Detail failures are supplemental: the card keeps the summary count
from `/quota` and shows expiry as unavailable.

`POST /api/v1/actions/codex/adopt`: body `{"path":"...","name":"..."}` calls
the manager's `Adopt`; response
`{"ok":true,"account":{"name":"...","identity":"masked","plan":"..."}}`.
Errors are `400` sanitized; the source path is never modified.

`POST /api/v1/actions/codex/login`: body
`{"name":"","device_auth":false}`. Returns `400` `gui.api.cli_unavailable`
with the `codex` CLI name when the CLI is missing; otherwise starts an async
`codex_login` job with `mgr.Stdin = strings.NewReader("")` (no terminal
prompts), captured stdout/stderr, and `mgr.Login(jobCtx, name, deviceAuth)`.
Success result:
`{"account":{"name":"...","identity":"masked","plan":"..."}}`.

`POST /api/v1/actions/codex/eval`: body
`{"model":"","deep":false,"confirm":true}`. Missing/false `confirm` returns
`400` `gui.api.confirm_required` before any request is sent. Validation
matches `codex eval`: load config/manager, read `ActivePath`, require access
and refresh tokens, `auth_mode` ChatGPT or empty, not expired (60-second
clock-skew allowance), and non-empty account ID, using the existing
`codex.error.eval_*` messages. Starts an async `codex_eval` job whose result
is the sanitized evaluator report (`report.Account` is masked, evidence
trimmed). Auth files remain read-only; tokens are never refreshed, rewritten,
or returned.

`GET /api/v1/codex/sessions` (read-only, sanitized) returns:
`codex_home`, `total_sessions`, `scoped`, `unscoped`, `creator_fields`,
`legacy_modified`, `projection_risk`, `invalid`, `skipped_symlinks`,
`unsupported_zstd`, `unsupported_archived`, `daemon`, `processes`,
`resume_account_check`, `sqlite_available`, `sqlite_creator_rows`,
`thread_history_present`, `backups` (`root`, `total`, `committed`, `pending`,
`corrupt`, `latest_backup_id`, `latest_created_at` as RFC3339 or `""`,
`modified_files`), `legacy_backup_present`, `legacy_backup_entries`,
`pending_recovery`, and `warnings`. Arrays use `[]` when empty. A
`sqlite_creator_rows` of `-1` means unknown/not applicable (UI shows n/a).

`POST /api/v1/actions/codex/sessions/{unscope|repair|restore}`: body
`{"dry_run":false,"all":true,"sessions":["id"],"backup_id":"","confirm":false}`.
If `!dry_run && !confirm`, returns `400` `gui.api.confirm_required` without
calling the manager. Otherwise calls the manager with
`codex.SessionOptions{DryRun, Yes: !DryRun && Confirm, All, Sessions,
BackupID}`: `unscope` -> `UnscopeSessions`, `repair` ->
`RepairLegacySessions`, `restore` -> `RestoreSessions`. For restore, an empty
`backup_id` combined with empty `all`/`sessions` restores all like the CLI;
empty `all`/`sessions` with a `backup_id` targets that backup. Responses are
the sanitized `codex.SessionOperationResult` shape (command, dry-run flag,
backup id(s), changed/would-change/skipped/failed/unsupported counts, SQLite
counts, pending recovery, cancellation/blocked state and reason, notes,
warnings, and per-file outcomes with `thread_id`, `rollout_id`, `path`,
`status`, `reason`), with arrays as `[]` when empty. Operations are
synchronous; errors are `400` with sanitized messages.

### Gemini (agy) endpoints

`GET /api/v1/agy` (read-only):

```json
{
  "cli_available": true,
  "active_path": "...",
  "store_root": "...",
  "active_exists": true,
  "active_account": "masked",
  "active_status": "ok|missing|expired|error",
  "active_error": "",
  "server": "running|stopped|unsupported|unknown",
  "managed_count": 0,
  "discovery_count": 0,
  "conflict_count": 0,
  "warnings": [],
  "notes": [],
  "accounts": [
    {
      "name": "work",
      "kind": "active|managed|discovered",
      "active": false,
      "identity": "masked",
      "status": "ok|expired|no-refresh|conflict|invalid",
      "path": "...",
      "managed_id": "id",
      "has_refresh": true,
      "conflict": false,
      "conflict_paths": []
    }
  ]
}
```

Arrays are never null; masking and sanitization match Codex. Agy has no
Codex-only resume/conflict fields.

`POST /api/v1/actions/agy/adopt`: body `{"path":"...","name":"..."}` calls
the agy manager's `Adopt`; response
`{"ok":true,"account":{"name":"...","identity":"masked"}}`. Errors are `400`
sanitized.

`POST /api/v1/actions/agy/login`: body `{"name":"..."}` (name optional) starts
an async `agy_login` job in an isolated temporary HOME/file-backed mode; the
active login and Credential Manager are untouched. Response matches the codex
login job start (`{"job_id":"...","job":{...}}`). Missing CLI returns `400`
`gui.api.cli_unavailable` (`agy`). While running, the UI can submit the
authorization code/callback URL to `POST /api/v1/jobs/{id}/input`; success
returns an `account` summary with masked identity.

### Maintenance, backup, and import endpoints

**Updates**

- `GET /api/v1/update/check` returns:
  `{"current":"0.16.0","latest":"0.17.0","update_available":true,"up_to_date":false,"skipped_newer":false,"release_tag":"v0.17.0"}`.
  Version comparison uses the CLI's `isNewerVersion` and strips a leading `v`
  for display. Network/auth failures return `502` with sanitized
  `error.update.failed_check` and `code: "update_check_failed"`.
- `POST /api/v1/actions/update/install`: body `{"confirm":true}`; without it
  returns `400` `gui.api.confirm_required`. Re-runs the check: when no newer
  release exists, returns
  `{"ok":true,"updated":false,"current":...,"latest":...,"message":"","restart_required":false}`.
  When an update is available, downloads/verifies the checksum/replaces the
  binary using the CLI helpers and returns
  `{"ok":true,"updated":true,"current":...,"latest":...,"restart_required":true}`.
  Errors are `502` with the same localized CLI update error keys (sanitized).
  The server never restarts or quits automatically.

**Shell alias and completion**

- `GET /api/v1/alias` returns
  `{"supported":true,"shell":"/bin/zsh","rc_file":"/home/u/.zshrc","installed":false,"foreign_alias":false,"platform_error":""}`.
  On Windows it still returns `200` with `supported:false` and localized
  `error.alias.windows` in `platform_error`; a home-directory lookup failure
  returns sanitized `500`.
- `POST /api/v1/actions/alias/install`: body `{"confirm":true}` required
  (else `400`). Unsupported platform -> `400` `error.alias.windows`. A foreign
  alias (`aliasExists && !toolAliasExists`) -> `400` `error.alias.foreign_exists`
  with the rc file argument. Otherwise backs up an existing rc file to
  `<rcFile>.tu-bak` (via `removeAlias` on overwrite or directly before fresh
  append) and appends the same marker/alias lines as the CLI; `overwritten` is
  true when replacing an existing TU alias. Response:
  `{"ok":true,"installed":true,"rc_file":"...","overwritten":bool}`.
- `POST /api/v1/actions/alias/uninstall`: body `{"confirm":true}` required;
  unsupported platform -> `400`. If absent, returns
  `{"ok":true,"removed":false,"rc_file":"..."}`; otherwise removes via
  `removeAlias` (creating the rc-file backup) and returns `removed: true`.
- `GET /api/v1/completion?shell=bash|zsh|fish|powershell`: protected
  read-only endpoint generating the same script as `completion` using the
  root command's Cobra generators. Returns `{"shell":"...","script":"..."}`;
  an invalid shell returns `400` with localized `error.completion.unsupported`
  and the shell argument. The script is trusted CLI command output.

**Account JSON**

- `GET /api/v1/accounts/export` builds the same metadata shape as `export`:
  `{"accounts":[{"provider":"...","name":"...","key_id":"..."}]}`. Control
  characters are sanitized; no API keys or secrets are included. Unlike the
  CLI (which errors when there are no accounts), an empty account list returns
  `200` with `"accounts": []` for UI simplicity.
- `POST /api/v1/actions/accounts/import-json`: body
  `{"data":"<raw JSON file text>"}`. Parses `ImportData` (`accounts` entries
  with `provider`, `name`, `api_key`; empty/legacy `provider` defaults to
  `opencode`). Malformed JSON -> `400` `error.account.import_parse`; empty
  accounts -> `400` `error.account.import_no_accounts`. Processing mirrors
  `importAccountsFile`: validate name/provider/existing account, store the key
  via `StoreAPIKey`, build a manual account with `KeyID`/created time,
  apply default-account rules, save config per entry with rollback and key
  deletion on save failure. Response:
  `{"imported":n,"skipped":n,"results":[{"provider":"id","account_display":"masked","status":"imported|skipped","message":"localized reason"}]}`
  (empty slice as `[]`). The API key is never included in responses or errors.

**Custom provider definition**

- `POST /api/v1/actions/providers/add`: body
  `{"provider_id":"my-glm","query_type":"zai-glm","base_url":"...","display_name":""}`.
  Creates/enables a custom provider definition with no account using the same
  non-interactive validations as `provider add`: valid/unconflicting provider
  ID, equivalent-provider check, query type in `BuiltinKeyQueries`, required
  base URL, optional display name. Saves config and returns
  `{"ok":true,"provider_id":"...","display":"..."}` with localized errors on
  conflicts/validation failures.

## UI information architecture and style

The UI follows a modern iOS/iPadOS visual language: system/SF-like font stack,
blue accent, light/dark themes via `prefers-color-scheme`, frosted/translucent
sidebar or tab bar, rounded grouped cards, smooth sheets/modals, progress
bars, toasts, and skeleton/loading/empty/error states. Desktop uses a sidebar;
narrow screens switch to a bottom tab bar. All assets are local and
CSP-compatible.

Navigation has **6 items**: **Overview / Accounts / Import / Codex / Gemini /
Settings** (short labels; horizontal scroll is allowed on very narrow screens
instead of overflowing).

### Pages

- **Overview**: quota cards grouped by billing mode plus the muted exhausted
  group sorted by recovery time; decimal percent/remaining display; search,
  mode filters, and summary; manual refresh (`?refresh=1`) and automatic
  refresh every 60 seconds while the document is visible (paused while
  hidden). Codex cards show available reset-card count + nearest expiry with
  a **View cards** sheet; the sheet lists usable cards with grant/expiry
  times and refreshes through the cached endpoint. Reminders evaluate from
  cached data (reset cards expiring within 24h, including an urgent 6h
  state; quota windows with >=50% remaining resetting within 6h) and render
  a dismissible in-app banner from any page. Empty-onboarding state when no
  accounts exist.
- **Accounts**: providers and accounts with enable switches, add-key form
  backed by the catalog/templates/custom query types, add-CLI form backed by
  catalog availability and plans, rename, set-default, remove, and managed
  Codex/agy switch/remove/rename. Shows key suffix and masked identities; uses
  confirmation sheets for removals and managed switch warnings.
- **Import**: scan local accounts (read-only), WSL
  include-Windows-profiles toggle, multi-select candidates with support
  reasons, apply, and per-item results.
- **Codex**:
  - Header with **Sign in Codex account** ("登录 Codex 账号") and refresh.
  - Status/overview card: active account/plan/status, daemon state, process
    count with an expandable pid/command list, managed/discovered/conflict
    counts, store/active paths, and warnings/notes, using friendly labels for
    status codes (`ok|missing|expired|no-refresh|conflict|invalid`) and
    daemon states. When `cli_available` is false, a clear notice explains that
    the Codex CLI is missing and how to proceed.
  - Accounts section: masked identity, name, kind badge
    (current/managed/discovered), plan, status, and path. Managed rows offer
    switch (confirmation sheet, reusing `/actions/accounts/switch`),
    rename, and remove (confirmation); discovered/active rows offer
    **Adopt as managed** ("导入为托管") with a prefilled path and optional
    name.
  - Login sheet: optional name (auto-derived from email if empty), device-auth
    toggle with a hint that it is recommended when the browser cannot open,
    and an explanation that the official `codex login` runs in an isolated
    home and does not change the active login. Starting the job opens a
    progress panel/modal polling `GET /jobs/{id}` every second, showing
    copyable captured output (for example URL/device code) with a cancel
    button. Success shows a toast and refreshes Codex data/accounts/quota/
    meta; failure shows the sanitized error.
  - Sessions card (collapsible/advanced with a plain-language explanation):
    loads `GET /codex/sessions` on page load/refresh and shows counters,
    backups (latest), SQLite rows (`-1` as unknown/n/a), and warnings.
    **Unscope**, **Restore from TU backup**, and **Repair legacy helper
    changes** each open a sheet with an all-sessions (default) or specific
    session IDs selector (comma/space/newline separated); restore also has an
    optional backup ID field (empty = all backups; latest ID shown). Each
    sheet shows the privacy/safety warning, then **Preview impact**
    (`dry_run: true`) renders would-change/skipped/failed/blocked state, file
    outcomes, notes, and warnings without writing. Only after preview does
    **Confirm execute** appear (disabled when blocked); it posts
    `dry_run: false, confirm: true` and refreshes sessions/accounts.
  - Eval card: prominent warning that it sends a few real requests and
    consumes a small amount of quota, OAuth tokens are read-only and never
    refreshed/saved, and the result is a community heuristic rather than an
    official OpenAI verdict. Controls: optional model input, deep toggle, and
    **Start check** -> confirmation sheet with explicit confirm action ->
    job polling panel -> report showing verdict, confidence, account,
    model/effort, request count, tokens (total/input/output/reasoning),
    duration, reason chips, capability target/control summary, probe list
    (name/outcome/model/http/status/duration/error), and collapsible raw JSON
    in `<details>`; errors are shown clearly.
- **Gemini (Agy)**:
  - Header "Gemini (Antigravity)", **Sign in to Gemini** button (disabled when
    `cli_available` is false, with a missing-CLI notice), and refresh.
  - Sign-in sheet: optional account name and isolated-login explanation; starts
    `POST /actions/agy/login` and opens the async job sheet with live output.
    When the official CLI asks for an authorization code (SSH/headless), an
    input field sends the code or callback URL via `/jobs/{id}/input`; input is
    never echoed. Success shows a toast and refreshes Gemini/accounts/quota.
  - Status card: active token/account/status, server state
    (running/stopped/unsupported/unknown), managed/discovered/conflict counts,
    paths, warnings/notes.
  - Accounts section like Codex: managed switch/rename/remove and adopt for
    discovered/active accounts (adopt sheet with path/name), reusing the
    generic endpoints with provider `antigravity`; refreshes after operations.
- **Settings**:
  - **Quota reminders**: in-app reminders evaluate from cached quota data on
    every page while the GUI is open; **Enable browser notifications**
    requests permission and **Send test notification** verifies it. Browser
    notifications are opt-in and never require a background daemon.
  - **Software update**: current version; **Check for updates** calls
    `GET /update/check` and shows up-to-date, skipped-newer, or update
    available with the latest version and **Install update**. Installation
    uses a confirmation sheet (the binary will be replaced and a restart is
    required), shows loading, then a restart notice with a quit-server
    button reminder after success; errors appear inline.
  - **CLI integration**: alias status from `GET /alias` with rc file and
    installed/foreign badges and install/uninstall confirmation sheets; on
    Windows an unsupported message is shown. Shell completion: choose
    bash/zsh/fish/powershell, **Generate completion script** calls
    `GET /completion?shell=...`, and opens a sheet with a read-only textarea
    plus copy and optional download (Blob) buttons; errors are inline.
  - **Backup & migration**: **Export account JSON** downloads
    `/accounts/export`; **Import account JSON** reads a local `.json` file,
    shows the filename, and requires confirmation with a warning that the
    file may contain API keys before posting to
    `/actions/accounts/import-json`; then shows imported/skipped counts and
    per-row messages and refreshes accounts/quota/meta.
  - Existing cards remain: language switch (`en`/`zh`, saves config and
    reloads messages), `doctor` check results, environment/config path,
    version, keyring, master-password lock status/unlock, and quit-server
    action.
- **Global states**: `401` shows an invalid-token screen (paste token or
  reopen the printed URL); `423` opens the master-password unlock sheet and
  retries data after success.

### Confirmations and novice guidance

The GUI is designed for people who do not remember CLI flags:

- Destructive actions (remove account/provider, overwrite/uninstall alias,
  install update, eval probes) always open a confirmation sheet explaining
  what will happen, with plain labels instead of raw status codes; confirm
  buttons stay disabled or hidden until the explanation is acknowledged.
- Codex session maintenance uses a two-step **preview (dry-run) -> confirm**
  workflow, showing blocked reasons and file-level impact first; unscope and
  restore warnings explain the privacy/account-scoping consequences.
- Eval and update show their side effects up front (quota consumption for
  eval; binary replacement and required restart for update).
- JSON import shows a clear warning that the selected file may contain API
  keys; export explains that only metadata/key suffixes are exported.
- Managed switches show daemon/process warnings; missing CLIs show
  install/login guidance instead of cryptic failures.
- Empty, loading, and error states are explicit everywhere; sanitized backend
  errors are displayed inline or as toasts.

## Operation mapping: CLI vs GUI

Every CLI command is reachable from the GUI; only output-formatting flags
(`--json`, `-o`, `--no-color`) and non-interactive confirmation flags
(`--yes`) are CLI presentation/scripting controls rather than separate
operations. `help` is documentation, and `gui`/`web` starts this UI.

| Capability | CLI | GUI | Notes |
| --- | --- | --- | --- |
| Quota view / refresh | `token-usage` (filters, `--json`, `-o`, `--refresh`) | Overview | Cards with search/mode filters; manual refresh maps to `?refresh=1`; auto-refresh only while visible + active Overview. |
| Version | `version` | Settings (software update card) / header | Display only. |
| Check / install update | `update --check`, `update` | Settings -> Software update | Check is read-only network; install confirms, verifies SHA-256, replaces binary, requires restart; never auto-restarts. |
| Language | `lang`, `--lang`, `TOKEN_USAGE_LANG` | Settings -> Language | GUI persists config and reloads messages; per-run overrides only apply to CLI runs. |
| Diagnostics | `doctor` | Settings -> `doctor` | Shared check collector; read-only network checks; HTTP 200 even with failed checks. |
| Shell alias | `alias install`, `alias uninstall` | Settings -> CLI integration | Confirmation sheet; rc file backup; foreign alias refused; Windows unsupported. |
| Shell completion script | `completion [bash\|zsh\|fish\|powershell]` | Settings -> CLI integration | Generates the same script shown in a copyable sheet; user installs it in their shell. |
| Add manual API key / template / custom account | `add`, `add <provider>`, `add <provider>/<account>` | Accounts -> Add key; Import | Existing preset/custom or template/custom provider; live validation before storing; rollback on save failure. Custom providers also expose an optional OpenCode auth entry field (`POST /actions/accounts/add-from-opencode`), matching `add --from-opencode`. |
| Add CLI-login account | `provider add antigravity\|volcengine\|bailian` / `add antigravity` | Accounts -> Add CLI | Availability check + live validation; plan for Volcano (`coding`/`agent`). |
| List accounts | `ls` / `list` | Accounts, Overview | Grouped by provider; masked identities and key suffix; default/active markers. |
| Rename account | `rename [provider/account] [new]` | Accounts rename; Codex/Gemini pages | Same validation and key-move rollback; managed Codex/agy snapshots supported. |
| Remove account | `rm` / `remove` (alias) | Accounts/Codex/Gemini remove | Confirmation sheet + API `confirm: true`; managed snapshots and config keys with rollback. |
| Local login scan/import | `import` (and first-run scan) | Import | Same read-only scan; WSL include-Windows toggle; live validation + apply; saves `first_scan_done`. |
| JSON accounts export | `export` / `ae` | Settings -> Backup & migration | Metadata only (`provider`, `name`, `key_id` suffix); no secrets; empty list returns `[]`. Settings also offers **Export usage JSON** (downloads the same shape as `token-usage --json`). |
| JSON accounts import | `import accounts.json` | Settings -> Backup & migration | File may contain API keys; confirmation warning; per-row results; keys never echoed. |
| List providers | `provider` / `provider list` / `provider ls` | Accounts | Read-only provider list with enable switches and account rows. |
| Add / enable provider definition | `provider add` (incl. non-interactive definition-only) | Accounts -> Add key (target Template/Custom, check "Create provider only"); enable switch; `POST /actions/providers/add` | Definition-only custom creation saves the provider without an account; the default flow creates the provider together with its first key account. |
| Enable / disable provider | `provider enable`, `provider disable` | Accounts switch | Saves config. |
| Remove provider | `provider remove` / `rm` | Accounts -> Remove provider | Confirmation; custom removes provider and stored keys with rollback; preset disables only. |
| Set default account | `provider default` | Accounts -> Default | Config accounts only; managed accounts unsupported. |
| Switch managed Codex login | `codex switch` | Codex page + Accounts switch | Preserves process/daemon checks and warnings; confirmation sheet. |
| Switch managed agy login | `agy switch` | Gemini page + Accounts switch | Preserves active-turn/server checks; on native Windows desktop and SSH switches keep Credential Manager and file-backed tokens in sync. |
| Codex quota | bare `codex` | Overview (Codex cards) / Codex page status | Same quota query paths and caches. |
| Codex login | `codex login [--name] [--device-auth]` | Codex -> Sign in (async job) | Official CLI in isolated `CODEX_HOME`, empty stdin, live output + cancel; active auth unchanged; device-auth toggle. |
| Codex list / status | `codex list` (`ls`), `codex status` | Codex page | Active/managed/discovered accounts, daemon, processes, conflicts, warnings; read-only. |
| Codex adopt | `codex adopt [path] [--name]` | Codex -> Adopt as managed | Prefilled path/name sheet; source file untouched. |
| Codex remove | `codex remove` (`rm`) | Codex page / Accounts remove | Confirmation; managed snapshot removal. |
| Codex eval | `codex eval [--model] [--deep] [--json] [--yes]` | Codex -> Eval card | Explicit confirmation + quota-consumption warning; auth read-only; async job; masked report + raw JSON details. |
| Codex session audit | `codex sessions status` | Codex -> Sessions card | Read-only counters, backups, SQLite rows, warnings. |
| Codex unscope sessions | `codex unscope [--dry-run] [--all] [--yes]` | Codex -> Sessions -> Unscope | Dry-run preview then confirm; privacy warning; backups/locks/process safety preserved. |
| Codex restore sessions | `codex restore [--dry-run] [--all] [--backup ID] [--yes]` | Codex -> Sessions -> Restore | All/session IDs + optional backup ID; preview -> confirm; integrity-checked backups. |
| Codex session repair | `codex sessions repair [--dry-run] [--yes]` | Codex -> Sessions -> Repair | Preview -> confirm; legacy-modified rollouts repaired with byte-length preservation. |
| agy quota | bare `agy` / `antigravity` filter | Overview (Antigravity cards) / Gemini page status | Same isolated-home queries and caches. |
| agy login | `agy login [--name]` | Gemini -> Sign in (async job) | Official CLI in isolated temporary HOME/file-backed mode; live output + authorization-code input; active login/Credential Manager untouched. |
| agy list / status | `agy list` (`ls`), `agy status` | Gemini page | Active token, managed/discovered/conflict accounts, server state, warnings; read-only. |
| agy adopt | `agy adopt [path] [--name]` | Gemini -> Adopt | Path/name sheet; source file untouched. |
| agy remove | `agy remove` (`rm`) | Gemini page / Accounts remove | Confirmation; managed snapshot removal. |
| GUI | `gui` / `web` | The GUI itself | Starts this local interface. |
| Help | `help`, `--help` | Inline hints/labels + `docs/gui.md` | CLI help text is documentation; the GUI explains each workflow and links to docs. |

## Testing and verification

- All Go tests isolate `HOME`/`USERPROFILE`, disable the keyring
  (`TOKEN_USAGE_KEYRING_DISABLED=1`), use the test master password
  (`TOKEN_USAGE_MASTER_PASSWORD=...`), and never call real provider
  endpoints; provider tests use fakes/`httptest` endpoints. Update checking,
  update installation, alias/completion, and Codex/agy managers use seams or
  stubs so tests make no network calls.
- `internal/webui` tests cover token acceptance via both headers, missing/wrong
  token `401`, Host allowlist, Origin/`Sec-Fetch-Site` rejection, no CORS and
  `OPTIONS` rejection, CSP/security headers, static asset routing/traversal,
  quit authorization/`OnQuit`, and browser-opener command selection.
- API adapter tests cover read-only GETs (including that GETs do not write
  config/session files), locked master-password middleware and unlock
  success/failure, write confirmation/rollback, add-key/add-cli, import
  scan/apply, rename/default/remove/switch, language persistence, doctor
  output, async job lifecycle/cancel/output sanitization and cap, Codex
  login/eval confirmation and auth validation, session dry-run/confirm
  behavior, Codex/agy status/adopt, Codex reset-credit summary/detail endpoint
  caching/sanitization, update gating, alias install/uninstall
  including foreign-alias/Windows errors, completion generation, export/import
  JSON without key leakage, and provider definitions with isolated
  config/HOME seams. `internal/auth` tests cover the prompt callback/locked
  seam; `internal/i18n` tests cover `Messages(lang, prefix)` and key parity.
- Frontend verification checks decimal formatting (`99.6% used` → `0.4%`
  left, trailing-zero trimming, `<0.01%`), exhausted classification only from
  `exhausted` status, escaping of untrusted strings, 6-item navigation
  fit/responsiveness, confirmation/preview flows, and completion of all
  visible `gui.ui.*` keys in both catalogs. Run `gofmt`, `go vet ./...`,
  `golangci-lint run ./...`, race tests, and cross-builds
  (`linux`/`darwin`/`windows`) via `./scripts/ci-check.sh`; no Node build
  step exists. Never run real quota queries, real updates, or mutate real
  account files during validation.

## Limitations and future

- The GUI is single-user and loopback-only. The token is per-process (not
  single-use) and rotates when the process restarts; the default ephemeral
  port may also change. Sharing the printed URL grants access while the
  server runs.
- Async Codex/Gemini login and eval jobs live in memory only, are bounded, and
  disappear if the GUI server restarts; long output is capped and sanitized.
- Native Windows `agy` uses Credential Manager in desktop sessions and
  file-backed tokens over SSH; `tu` keeps both stores in sync on switches, and
  non-active managed accounts are queried in isolated file-backed profile
  homes without touching Credential Manager.
- Native Windows and WSL/Linux environments are separate by design; the
  Import page's Windows-profile toggle is the explicit exception for scanning.
- Self-update replaces the binary and requires a manual restart; the GUI never
  restarts or exits automatically.
- No native WebView/tray wrapper is part of this scope. Because the HTTP API
  and embedded frontend are separated, a future native shell (WebView/tray)
  can reuse the API without changing backend semantics or adding a Node
  toolchain.
