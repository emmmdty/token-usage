English | [简体中文](README.zh-CN.md)

# token-usage

[![CI](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml)
[![CodeQL](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml)
[![Release](https://img.shields.io/github/v/release/emmmdty/token-usage)](https://github.com/emmmdty/token-usage/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/emmmdty/token-usage.svg)](https://pkg.go.dev/github.com/emmmdty/token-usage)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Unified AI coding quota dashboard & safe Codex / Antigravity multi-account manager** — single binary, zero reverse-proxy/private APIs, instant cached CLI + `statusline` + embedded local web UI, built for Windows and Linux/WSL.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/gui-overview-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/gui-overview-light.png">
    <img alt="Token Usage Local Web UI" src="docs/assets/gui-overview-dark.png" width="92%">
  </picture>
</p>
<p align="center">
  <img alt="Token Usage CLI and Statusline" src="docs/assets/cli-overview.png" width="84%">
</p>

## Features

- **Multi-provider support** — OpenCode Go, Claude, Codex, Antigravity (Google AI Pro), Volcano Engine / Alibaba Bailian Coding Plans, plus API-key providers (Z.ai GLM, Kimi, MiniMax, DeepSeek, Moonshot, OpenRouter, SiliconFlow, openai-compatible)
- **Grouped by billing model** — Coding Plan, Token Plan subscriptions, then pay-as-you-go balances; alphabetical inside each group, with full vendor names (Kimi, MiniMax, ...)
- **Provider → account hierarchy** — every provider supports multiple accounts
- **First-run local scan** — scans local Coding Agents (OpenCode, DSH, MiniMax Code, ZCode, Kimi Code, Claude Code, Codex, Antigravity) and offers a multi-select import; re-run with `tu import`
- **Local account pointers** — stores a tool + ref (for example `opencode` / `cred:...`), never a copy of the secret; every query re-reads the source so rotations, sign-outs and account switches are visible
- **Clear provider/account flow** — `tu provider` lists configured providers (read-only); `provider add` creates or enables a provider and scans only that provider's local/CLI sources; `tu import` scans local tools; `tu add` adds a manually entered API key (with `--use-local` to reuse a local login; Antigravity is always CLI-only)
- **Interactive account management** — account-targeting commands accept no argument and show a searchable picker with masked identity/status/active markers, so you never have to remember long account names; destructive operations preview their impact and require `--yes` when non-interactive
- **Coding Plans** — Volcano Engine and Alibaba Bailian are explicit choices queried through the official `arkcli` / `bl` logins and are not auto-detected
- **Built-in provider catalog** — Z.ai GLM, Kimi, MiniMax, DeepSeek, Moonshot, OpenRouter, and SiliconFlow are selectable; no query type or base URL typing needed
- **Custom providers with live validation** — a custom provider is only saved if its quota query actually works
- **Quota monitoring** — 5-hour rolling, weekly, and monthly windows in one view; percentages keep provider decimals (shown to 2 decimal places), the table shows how much is **left**, and truly exhausted subscriptions (raw used ≥100% or explicit exhausted status) collect in a muted section sorted by recovery time
- **Diagnostics** — `doctor` checks config, keyring, arkcli/agy, network, and connectivity
- **Shell aliases** — install/uninstall the `tu` shortcut
- **JSON output** — machine-readable output with `--json`
- **Graphical local web UI** — `token-usage gui` (alias `web`) opens an iOS-inspired modern interface in your browser covering every CLI workflow (quota, accounts/providers, import/export, Codex login/adopt/sessions/eval, Gemini/agy login/adopt/switch, updates, alias/completion, diagnostics); loopback-only with a per-process token, never sends secrets to the browser, and works on Windows, Linux, and WSL
- **Account masking** — names, phone numbers and emails keep their first and last characters; generic labels such as main/local stay intact
- **Secure storage** — API keys stored in system keyring, with fallback to an encrypted secrets file
- **Concurrent queries with short-lived caches** — parallel quota fetching; slow official CLIs (agy/arkcli/bl) are cached briefly for faster warm runs; `--refresh` bypasses them

## Supported Providers

| Provider | Auth Method | Quota Windows |
|----------|-------------|---------------|
| **OpenCode Go** | API Key | 5h / Weekly / Monthly |
| **Claude** | OAuth (auto-detected from Claude Code) | 5h / 7d |
| **Codex** | OAuth (auto-detected from Codex) | 5h / 7d |
| **Gemini (Antigravity / Google AI Pro/Ultra)** | Official `agy` CLI login | 5h / Weekly |
| **Volcano Engine (Coding Plan)** | Official `arkcli` login, explicit choice | Session / Weekly / Monthly |
| **Alibaba Bailian (Coding Plan)** | Official `bl` console login, explicit choice | 5h / Weekly / Monthly |
| **Z.ai GLM (Token Plan)** | API Key | token/credit limits |
| **Kimi (Token Plan)** | API Key | 5h / Weekly |
| **MiniMax (Token Plan)** | API Key | 5h / Weekly |
| **MiniMax API (pay-as-you-go)** | API Key | balance |
| **DeepSeek (pay-as-you-go)** | API Key | balance |
| **Moonshot / Kimi API (pay-as-you-go)** | API Key | balance |
| **OpenRouter (pay-as-you-go)** | API Key | credits (management key for purchased/used) |
| **SiliconFlow (pay-as-you-go)** | API Key | balance |
| **openai-compatible** | API Key | billing endpoints when available |

Z.ai GLM, MiniMax, Moonshot, and SiliconFlow have separate **Global** and
**China** variants (different base URLs). Existing providers are matched by
query implementation + base URL, so an older `minimax` entry is recognized as
`MiniMax · Token Plan (China)` instead of showing up as a second provider.

All providers live in one catalog grouped by **Coding Plan / Token Plan / pay-as-you-go**.
Configure them through the first-run scan, `import`, `add`, or `provider add`;
local-agent discovery details are under [First-run scan and local accounts](#first-run-scan-and-local-accounts).
Volcano Engine and Alibaba Bailian are explicit Coding Plan choices and are never auto-detected.

### Antigravity (Google AI Pro/Ultra) quota

Antigravity does not expose subscription quota through a public HTTP API.
`token-usage` therefore uses the official Antigravity CLI (version 1.5.22+),
which reports the same numbers as its `/usage` panel:

```bash
token-usage add antigravity --use-local
token-usage
```

The provider shells out to `agy usage --json` (read-only) and maps the
Gemini group's 5-hour and weekly windows onto the usual columns. The shared
Claude/GPT group is shown as a note under the row. Make sure `agy` is
installed and signed in (`agy`); direct calls to Google's internal quota
endpoints are intentionally not used — they violate Antigravity's terms and
can put paid accounts at risk.

### Volcano Engine (Coding Plan, explicit choice)

Volcano Engine is not a coding agent, so it is excluded from the first-run
scan and from the default `add` list. Choose it explicitly from the Coding
Plan section of `tu provider add`:

```bash
npm i -g @volcengine/ark-cli
arkcli auth login
tu provider add volcengine
```

Quota comes from `arkcli usage plan --format json` (arkcli probes the
account's real subscriptions, so team seats work), mapping `session` /
`weekly` / `monthly` to the 5-hour / weekly / monthly columns. Coding Plan returns percentages only, so no used/total is shown.
Without arkcli or a login the command prints install/sign-in guidance instead
of probing an API key and pretending quota is available.

### Alibaba Cloud Bailian (Coding Plan, explicit choice)

Bailian is also an explicit Coding Plan and is not auto-detected. Quota comes
from the official CLI's console login (the model API key alone cannot query
it):

```bash
npm i -g bailian-cli
bl auth login --console
tu provider add bailian
```

`bl usage coding-plan --output json` returns `per5Hour` / `perWeek` /
`perBillMonth` used ratios and reset times.

### Other domestic Coding Plans

- **Tencent Cloud Token Plan**: official `DescribeTokenPlan` control-plane API,
  but requires AK/SK and a TeamId; not integrated yet.
- **Tencent Cloud Coding Plan**: no official public quota API found; community
  HUDs use non-public endpoints, so it is not a stable dependency.
- **Baidu Qianfan / JD Cloud Coding Plan**: console-only, no official public
  quota API; not integrated through private endpoints.

## Installation

### Desktop App (Windows & Linux — No Command Line Required)

Download the graphical installer from [GitHub Releases](https://github.com/emmmdty/token-usage/releases):

- **Windows**: `TokenUsage_Setup_windows_amd64.exe` (graphical installer with Desktop/Start Menu shortcuts and uninstaller) or portable `TokenUsage_windows_amd64.exe` — launches directly into a native window with zero console window, hides cleanly to the system tray on close, supports launch-at-login in **Settings**, and lets you quick-switch Codex/Gemini accounts right from the tray menu.
- **Linux**: `TokenUsage_<version>_linux_amd64.deb` (installs the **Token Usage** launcher icon into your application menu) or `TokenUsage_linux_amd64.tar.gz`.

### CLI — Windows (PowerShell)

```powershell
irm https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.ps1 | iex
```

Downloads the latest Windows release (`amd64`/`arm64`), verifies its SHA-256
checksum, installs `token-usage.exe` and a `tu.cmd` shortcut into
`%LOCALAPPDATA%\Programs\token-usage`, and adds it to your User `PATH`
(override with `TOKEN_USAGE_INSTALL_DIR`; pin a version with
`TOKEN_USAGE_VERSION=v0.22.4`).

### Linux / WSL (recommended)

```bash
curl -fsSL https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.sh | sh
```

Downloads the latest release binary for your platform, verifies its
sha256 checksum, and installs it to `~/.local/bin` (override with
`TOKEN_USAGE_INSTALL_DIR`; pin a version with `TOKEN_USAGE_VERSION=v0.22.4`).

Linux `.deb` and `.rpm` packages (which install both `token-usage` and the `tu`
symlink into `/usr/bin`) are also published on [GitHub Releases](https://github.com/emmmdty/token-usage/releases).

### Go install

```bash
go install github.com/emmmdty/token-usage/cmd/token-usage@latest
```

Requires Go 1.26.6+. If `~/go/bin` is not in your PATH, use:

```bash
GOBIN=~/.local/bin go install github.com/emmmdty/token-usage/cmd/token-usage@latest
```

### Download binary

Download the latest release from [GitHub Releases](https://github.com/emmmdty/token-usage/releases).

Available for Linux, macOS, and Windows (amd64/arm64).

### Build from source

```bash
git clone https://github.com/emmmdty/token-usage.git
cd token-usage
go build -o token-usage ./cmd/token-usage/
```

## Quick start

```bash
# Just run it — shows usage across all configured providers
token-usage

# Or use the alias
tu

# First launch scans local Coding Agents and offers a multi-select import
# Re-run it later with:
tu import

# Add a manually entered API key only (no local scan)
tu add

# Create/enable a provider and scan that provider's local/CLI sources
tu provider add

# Rename an account (omit arguments to pick it interactively)
tu rename opencode/local work

# Remove an account interactively (no need to remember long names)
tu rm

# Open the embedded local web UI in your browser (alias: web)
tu gui
```

## Usage

### Graphical interface (GUI)

`token-usage gui` (alias `tu web`) starts an embedded local web interface from
the same binary — no extra runtime, Node build step, or external CDN assets.
It works on Windows, Linux, and WSL.

```bash
tu gui                                  # auto-select a free port and open browser
tu gui --app                            # open as a standalone chromeless app window
token-usage gui --port 8080 --no-open   # fixed port, do not open a browser

# Resident tray / background hot-cache + OS desktop notifications
tu tray                                 # Windows native system tray; Linux hot-cache + notify-send
tu tray --interval 5m --open            # open standalone window immediately and refresh every 5m

# Workspace directory account bindings
tu bind set codex work                  # bind current directory to managed Codex account 'work'
tu bind                                 # read-only check of current directory binding
tu bind apply                           # switch active logins to match current workspace
```

- **Modern interface** — responsive iOS/iPadOS-inspired layout with light and
  dark themes, grouped rounded cards, sheets, and a desktop sidebar that
  becomes bottom tabs on narrow screens. Navigation has six pages: Overview,
  Accounts, Import, Codex, Gemini, and Settings.
- **Localhost + token security** — listens only on `127.0.0.1` (automatic
  free port by default; `--port` overrides). The printed URL carries a
  per-process random token in its fragment (`#token=...`), which the browser
  sends as a bearer header; Host/Origin checks, no CORS, and a strict CSP block
  cross-site access. Keep the URL private. API keys and raw secrets are never
  sent to the browser (only the key suffix and masked identities), and the
  server does not log access or request bodies.
- **Overview** — quota cards with decimal percentages, search, mode filters,
  and the exhausted section. Codex cards show available reset-card count,
  nearest expiry, and a **View cards** sheet; dismissible reminders flag
  reset cards expiring within 24h (6h urgent) and quota windows resetting
  within 6h with at least 50% remaining.
- **Accounts** — add API keys or CLI logins, create a custom provider
  definition without an account, reuse a custom provider key from OpenCode's
  auth.json entry, enable/disable or remove providers, rename/remove/set
  default accounts, and switch/remove/rename managed Codex and agy accounts.
- **Import** — scan local logins, WSL include-Windows toggle, multi-select
  apply.
- **Codex page** — status card with active login/plan/status, daemon state,
  running processes, managed/discovered/conflict counts, paths, and warnings.
  Sign in with the official `codex login` (including an optional device-auth
  toggle) in an isolated home while watching live output and canceling if
  needed; adopt a discovered auth file as a managed account; switch, rename,
  or remove managed accounts; audit session metadata and preview with a dry
  run before confirming unscope, restore-from-backup, or legacy repair; run
  the low-token degradation check with an explicit quota-consumption warning
  and confirmation, and read a masked report with raw JSON details.
- **Gemini (Agy) page** — active token/account/server status, managed,
  discovered, and conflicting accounts; sign in with the official `agy login`
  in an isolated home (live output plus an authorization-code input box when
  the CLI asks for one, without changing the active login), adopt an existing
  token file or active login, and switch, rename, or remove managed accounts.
  On native Windows, switching syncs Windows Credential Manager and the
  file-backed token mirror so desktop and SSH sessions stay aligned; isolated
  quota queries for non-active managed accounts work there too through
  isolated profile homes.
- **Settings** — language; quota reminders (in-app banner while the GUI is
  open; opt-in browser notifications with permission and a test button; no
  background daemon); software update check and install (SHA-256
  verified; the binary is replaced and a restart is required, never
  automatic); `tu` shell-alias install/uninstall with confirmation and
  rc-file backup (Windows unsupported); shell completion script generation
  for bash/zsh/fish/powershell (shown in a copyable sheet); account JSON export
  (metadata only, no keys), export usage JSON (same shape as `--json`), and
  import (the file may contain API keys — the UI warns and confirms, and
  results never echo keys); `doctor` checks;
  environment/config path; master-password unlock; quit server.
- **Same safety rules** — destructive and high-risk actions confirm in the UI
  and require explicit `confirm` in the API: account/provider removal, alias
  edits, update install, `codex eval` probes, and session writes (which are
  previewed with a dry run first). Read-only pages and GET endpoints never
  create config or session files or mutate credentials; quota, update-check,
  and doctor GETs perform their normal network checks/caches. Writes keep the
  CLI's locks, atomic writes, rollbacks, and process/daemon checks.
- **Beginner workflow** — run `tu gui`, open the printed URL, check
  **Overview**, use **Import** to pull in detected logins or **Accounts** to
  add keys/CLI logins, manage Codex/agy accounts and sessions on the **Codex**
  and **Gemini** pages, and use **Settings** for updates, language,
  alias/completion, backup/import, and diagnostics.
- **Master password** — when encrypted storage is locked, the UI opens an
  unlock sheet (`POST /session/unlock`); the password stays in server memory
  only and is never persisted or read from terminal stdin in server mode.
- **Environment-aware** — the native Windows binary uses the Windows profile
  and Credential Manager; the WSL/Linux binary uses the WSL/Linux environment
  (no cross-environment config/file access). The UI header shows the detected
  environment (hover for the config path), and Settings shows the full config
  path; WSL's Import page can optionally include Windows profiles when scanning.

Architecture, HTTP API, and security details: [`docs/gui.md`](docs/gui.md).

### First-run scan and local accounts

When the config file does not exist (or has no accounts), `tu` scans local
Coding Agents, lists importable logins with supported entries selected, and
asks for confirmation. Menus support numbers, `a`/`n`, and keyword filtering
(`*` clears the filter); after import, `first_scan_done` stops the automatic
scan on later runs. Re-run it with `tu import`; use `--dry-run` or `--json`
for non-interactive calls.

Local accounts store a source pointer, not a copy of the secret:

- OpenCode: v1 `auth.json`, v2 `opencode.db` / `opencode auth export`, and
  custom providers in `opencode.json`; multiple accounts per provider are
  listed and v2 credentials take precedence over legacy `auth.json`
- DSH: `$DSH_HOME/.credentials.yaml`, including `OPENCODE_GO_API_KEY` and
  DeepSeek platform tokens
- MiniMax Code: `~/.minimax/auth/prod/{cn,en}/mcode-public/auth.json`
- ZCode: `~/.zcode/v2/provider_config.json` or legacy `~/.zcode/cli/config.json`
- Kimi Code: `~/.kimi-code/credentials/*.json`
- Antigravity: official `agy` CLI login (CLI-only)

Imported accounts use a custom label renamed in OpenCode when present;
generic default labels (`API key`, integration ids, auto-numbered provider
titles) are ignored and fall back to the tool name (for example a MiniMax
login found in OpenCode is named `OpenCode`, and an unnamed OpenCode Go login
is `local`). Readable identities are preferred when available. Rename them
with `tu rename`. Import reuses an existing account when the same provider
already holds that key (for example a manual key and a local login pointing
at the same subscription), keeps the already-added account instead of adding
a duplicate row, updates a rotated local credential ref in place, and never
auto-selects `default_account` for native-login presets such as OpenCode.
Paths honor `CLAUDE_CONFIG_DIR`,
`CODEX_HOME`, and `XDG_DATA_HOME`; on macOS the Claude Code Keychain login is
read too. Native Windows scans `%USERPROFILE%`; WSL scans Linux by default and
asks once whether to include Windows profiles.

### Adding accounts / providers

Menus group providers by billing model: **Coding Plan**, **Token Plan**
subscriptions, then **pay-as-you-go** balances. Each group is sorted
alphabetically and configured providers are marked “configured”. Typing a
keyword filters the list case-insensitively; an empty line restores it.

- `tu import` scans local Coding Agents and offers a multi-select import.
- `tu add` adds a manually entered API key to an existing provider, or picks
  a built-in provider to create it and its first account in one step. Local
  credentials are reused only with `--use-local` (Antigravity is CLI-only).
- `tu provider` lists configured providers (read-only).
- `tu provider add` creates or enables a provider (and scans that provider's
  local/CLI login). In non-interactive mode it only creates/enables the
  definition; use `import` / `add` for accounts.

```bash
# Interactive: choose an existing provider or a built-in provider
token-usage add

# Add a manual API key to an existing provider
token-usage add claude
token-usage add opencode work

# Reuse a local login explicitly (Antigravity is always CLI-only)
token-usage add opencode local --use-local
token-usage add antigravity

# Create a built-in provider + its first account in one step
token-usage add deepseek main --key <api-key>

# Volcano Engine / Bailian: enable and scan the official CLI login
token-usage provider add volcengine
token-usage provider add bailian
```

### List / remove accounts

```bash
# List accounts grouped by provider (-> marks the default config account;
# * marks an active managed Codex/agy snapshot)
token-usage ls
token-usage ls opencode          # filter by provider

# Remove an account (interactive picker when omitted; previews impact and asks)
token-usage rm opencode/work
token-usage rm --yes opencode/work   # non-interactive confirmation

# Managed Codex/agy snapshots can also be removed/renamed through rm/rename
# or through their provider-specific commands.
# Removing the last account of a custom provider removes the provider too
```

`token-usage` only queries; it never modifies opencode's own `auth.json`.

### Provider management (less frequently used)

```bash
token-usage provider             # read-only list (same as provider list)

# Interactive: create/enable a provider and scan its local/CLI sources
# (Z.ai GLM, Kimi, MiniMax, DeepSeek, Moonshot, OpenRouter, SiliconFlow, ...)
token-usage provider add

# Create/enable non-interactively (non-TTY mode creates only the definition)
token-usage provider add my-glm --query-type zai-glm \
  --base-url https://api.z.ai
token-usage provider add claude

# Enable / disable / remove interactively or by name
token-usage provider disable claude
token-usage provider enable claude
token-usage provider remove my-glm   # preview + confirm; add --yes for scripts
token-usage provider default opencode/local  # set -> default; omit target to pick
```

`provider remove` deletes a custom provider and its stored keys; a built-in
preset is only disabled. Removal previews the impact and requires confirmation;
non-interactive use requires `--yes`.

`export` writes account metadata only (provider, account name, and the masked
key suffix — no secrets). `import accounts.json` reads entries containing
`provider`, `name`, and `api_key`, so the import file may contain API keys —
keep it private. Both are also available in the GUI Settings page (with a
key-file warning and per-row results).

```bash
token-usage export
token-usage import accounts.json
```

> Daily use is just `import` / `add` / `rm` / `ls` plus the default quota view.

### Quota

```bash
# Show usage for all configured accounts (instant cached preview + in-place live refresh on TTY)
token-usage

# Instant read-only cached snapshot (zero network)
token-usage --cached

# Compact one-line status for shell prompts, tmux, Starship, or IDE status bars
token-usage statusline
token-usage statusline --format tmux --max 3 --refresh-bg

# Filter: provider, account, or provider/account
token-usage volcengine
token-usage -n work
token-usage -n opencode/work

# JSON output (percent = consumed, remaining = left; values may be fractional)
token-usage --json
```

Percentages preserve provider precision and display with up to two decimal
places (trailing zeros trimmed; a positive value that rounds to `0.00%` shows
`<0.01%`). For example, 99.6% used leaves 0.4%, shown as remaining `0.4%` in
the table and cards. JSON `percent` and `remaining` are numbers that may be
fractional (`99.6`, `0.4`); whole-number values such as `35` still serialize
as `35`. Only truly exhausted windows — a provider-explicit exhausted status
or raw used ≥ 100% — are classified as exhausted: 99.5% used (0.5% left) is
not exhausted and stays in its normal group.

The human-readable table groups rows by **Coding Plan / Token Plan / Quota
exhausted / pay-as-you-go**, sorting subscriptions by provider name inside
each group. Exhausted subscription accounts are muted as whole rows, moved
out of their original group into a dedicated quota-exhausted section at the
bottom of subscriptions, and sorted by recovery time (nearest recovery
first). When any of 5h/weekly/monthly is exhausted, every window cell on that
row is muted too; recovery uses the latest reset among exhausted windows.
Pay-as-you-go stays at the bottom. Vendor names
are shown in full (Kimi, MiniMax, ...). Coding Plan and Token Plan rows show
5h / weekly / monthly remaining; pay-as-you-go rows show **provider /
account / balance** directly. Account names are masked with the first and
last characters visible and the middle hidden (generic labels such as main,
local, and coding-plan stay intact; numeric accounts with suffixes are masked
as well; email domains from `@` onward are never shown). Pay-as-you-go
accounts are counted separately. A full bar means plenty
of quota left; an empty red bar means exhausted. The table adapts to the
terminal width: long names are truncated first, then reset times are dropped
and bars shorten, and narrow terminals switch to a compact card view. Accounts
are separated by a blank line for easier scanning. `NO_COLOR` and non-TTY
output omit ANSI styling while keeping distinct status glyphs readable.

### Codex multi-account

Bare `token-usage codex` still shows the Codex quota; subcommands manage
Codex authorizations (the GUI **Codex** page covers the same workflows:
login with device auth, adopt, status/list, switch/remove, session maintenance,
and eval):

```bash
# Sign in with the official codex login in an isolated CODEX_HOME
token-usage codex login --name work

# Read-only view: active auth, TU-managed snapshots, discovered auth JSON
token-usage codex list

# Copy an existing auth file (any filename/extension); omit the path to pick
# from discovered auth files. Managed names default to the email local part.
token-usage codex adopt ~/.codex/accounts/work.json --name work

# Switch the active $CODEX_HOME/auth.json (omit name for a picker; checks
# processes, stops/restarts daemon)
token-usage codex switch work

token-usage codex status
token-usage codex remove work        # picker when omitted; confirms; --yes for scripts

# Low-token degradation check against the active login (explicit network probes,
# consumes a small amount of quota; read-only auth; --yes for scripts)
token-usage codex eval --yes
token-usage codex eval --deep --json --yes
```

- `list`/`status`/`sessions status` and all `--dry-run` commands are read-only, make no network requests, and never create config or session files. `codex eval` is the explicit network/consuming exception: it requires an active ChatGPT OAuth login, sends a few minimal Responses API probes (audio-input capability, model/engine routing, six short capability questions; `--deep` adds persistent-mode compatibility plus an always-run Luna control), reads auth tokens without refreshing/rewriting/printing them, and reports a community heuristic snapshot with raw evidence and token usage — not an official OpenAI verdict. Discovery recurses
  under `$CODEX_HOME` (default `~/.codex`) and any configured
  `providers.codex.auth_dirs`, identifies auth files by their contents
  (`tokens.access_token`) rather than extension, skips symlinks/data dirs,
  and deduplicates by `account_id`/email.
- TU never calls OAuth refresh endpoints and never reserializes auth JSON;
  snapshots are stored as raw bytes with mode 0600 under
  `~/.config/token-usage/codex/accounts/`.
- `switch` saves the current active auth bytes first, refuses to run while a
  Codex process is active, stops/restarts the official app-server daemon
  when needed, and atomically replaces `$CODEX_HOME/auth.json`. The
  interactive picker shows each managed account's remaining quota
  percentages next to its name; a named switch prints the target account's
  quota summary too (quota queries reuse the existing account caches and
  show unavailable when a snapshot cannot be queried). `list` and `status`
  stay offline and read-only.
- Codex quota queries use a per-account cache, serial requests with cooldown,
  local JWT expiry prechecks, and no retry on 401/403/429. `--refresh` still
  respects a per-account minimum request interval. The GUI additionally reads
  reset-credit details lazily through the same lock/pacer/cooldown and a
  short detail cache; cards show count + nearest expiry and never consume a
  reset. Reminders appear only while the GUI page is open.

#### Cross-account session sharing

Codex 0.177.4 stores `account_scoped`, `creator_user_id`, and
`creator_account_id` in rollout metadata and mirrors creator columns in
`state_5.sqlite`. TU can explicitly remove that scoping so sessions remain
visible after switching accounts:

```bash
# Read-only audit: scoped/unscoped counts, creator fields, legacy helper
# changes, paginated projection risks, daemon/process state, SQLite rows,
# cli_resume_account_check, TU backups and the old helper backup
token-usage codex sessions status

# Preview or apply unscoping (all sessions by default, or pass session IDs)
token-usage codex unscope --dry-run
token-usage codex unscope --all --yes

# Restore from TU's versioned backups (all, session IDs, or one backup ID)
token-usage codex restore --dry-run
token-usage codex restore --all --yes
token-usage codex restore --backup <backup-id> --yes

# Safely clean rollout files modified by the old codex-account helper
token-usage codex sessions repair --dry-run
token-usage codex sessions repair --yes
```

- This is local client-side filtering, not server authorization. Unscoping
  means cross-account session content will be sent to the current account's
  API; interactive confirmation shows that privacy warning. `switch`,
  `list`, `status`, `login`, and bare `tu codex` never modify session files.
- Modifications require explicit confirmation; non-interactive use requires
  `--yes`, `--dry-run` writes nothing, and writes stop the official daemon and
  refuse while any Codex process is running. TU also takes its store lock,
  the official `.tmp/rollout-maintenance.lock`, and non-blocking per-thread
  `thread-writer-locks/<thread_id>.lock` locks.
- `unscope` removes the three JSONL metadata fields and clears matching
  `state_5.sqlite` creator columns in a transaction. Only the first line is
  edited (other bytes are streamed unchanged); trailing spaces keep the
  first-line byte length identical so `thread_history_1.sqlite` offsets stay
  valid. `thread_history_1.sqlite` itself is never modified. When
  `cli_resume_account_check` is enabled, creator fields and SQLite columns
  must both be cleaned.
- Complete SQLite cleanup/restore uses the `sqlite3` CLI on `PATH` (TU does
  not add a CGO or embedded SQLite dependency). If `state_5.sqlite` exists
  but `sqlite3` is unavailable or the transaction fails, TU refuses before
  half-applying the operation and rolls back files/SQLite on errors.
- Backups keep the original first-line bytes (base64), base64-encoded SQLite
  creator values, metadata hashes and an append-only journal under
  `~/.config/token-usage/codex/session-backups/` (0700/0600). No full
  conversation, email or token is printed. Backups are retained until you
  remove old manifests manually; a manifest marked `recovery_failed` must be
  inspected/removed manually before further session writes. `restore` only trusts TU's versioned,
  integrity-checked manifests and skips files whose current first line was
  changed by official revert/fork/migrate/compression, resolving moved paths
  by thread ID.
- `.jsonl.zst` and `archived_sessions` sessions are detected and reported as
  unsupported rather than silently claimed as processed. The old
  `~/.codex/accounts/unscope-backup.jsonl` is read-only detected and never
  restored directly; `sessions repair` cleans legacy-modified files while
  preserving their current first-line byte length to avoid shrinking history
  offsets.

### agy (Gemini / Antigravity) multi-account

Bare `token-usage agy` behaves like the `token-usage antigravity` quota filter;
subcommands manage Antigravity CLI (`agy`) token snapshots (the GUI **Gemini**
page covers login, list/status, adopt, switch, rename, and remove):

```bash
# Sign in with the official agy login in an isolated temporary HOME
# (active token files / Credential Manager stay untouched; name is optional)
token-usage agy login --name work

# Read-only view: active token, TU-managed snapshots, agy accounts backups
token-usage agy list

# Copy an existing token file into TU-managed storage (omit path to pick from
# discovered token files or the active token)
token-usage agy adopt ~/.gemini/antigravity-cli/accounts/work.json --name work

# Switch the active agy login (omit name for a picker; saves the current token;
# stops/restarts a running agy server)
token-usage agy switch work

token-usage agy status
token-usage agy remove work          # picker when omitted; confirms; --yes for scripts
```

- `agy login` runs the unmodified official `agy login` in an isolated temporary
  HOME and stores the resulting token file as a managed snapshot. The active
  agy login (files, shared server, and Windows Credential Manager) is never
  modified; use `agy switch` afterwards. The command streams the official
  CLI's output so you can open its sign-in URL; when the CLI asks for an
  authorization code (which it does automatically over SSH or without a
  graphical browser), paste the code or full callback URL at the prompt (or
  into the GUI's input box). The name defaults to the email local part when
  `--name` is omitted.
- On WSL/Linux, the active token slot follows `agy`'s session marker:
  `antigravity-oauth-token-unified` is used when the
  `antigravity-oauth-token-unified-session` marker or unified token file
  exists, otherwise the legacy `antigravity-oauth-token`. Reads, status/list,
  adopt, switch snapshot saving, and post-switch verification all resolve that
  single path (unified mode never falls back to a stale legacy file); switching
  updates unified, the legacy mirror, and the marker. On native
  Windows, `list/status/adopt/switch/remove` read and update Windows Credential
  Manager (`gemini:antigravity-unified` and `gemini:antigravity`) together with
  the on-disk mirror (`antigravity-oauth-token`) and rollback on failure; over
  an SSH session (`SSH_CONNECTION`, `SSH_CLIENT`, or `SSH_TTY` set), `tu`
  matches `agy` and reads the on-disk token files, while switches (including
  switching to the already-active account) also update Credential Manager so
  desktop and SSH sessions see the same active login. Isolated per-account
  quota queries for non-active managed accounts work on native Windows too:
  they run the official CLI in the isolated profile home in file-backed token
  mode and never touch Credential Manager. Windows and WSL keep separate
  active logins, managed stores, and process checks, so independent logins and
  switches on one side do not affect the other.
- `list/status` are read-only and make no network requests; discovery scans
  `~/.gemini/antigravity-cli/accounts/` read-only, deduplicates by email, and
  reports conflicting refresh-token chains.
- `agy switch`'s interactive picker shows each managed account's remaining
  quota percentages, and a named switch prints the target account's quota
  summary too (reusing the existing per-account caches; unavailable when the
  official CLI query fails). If the target snapshot's access token is already
  expired, `switch` prints a warning and omits the cached quota summary so a
  stale cache cannot hide an expired login; re-run `agy login` if the official
  CLI asks you to sign in.
- Managed snapshots are stored as raw bytes (0600) under
  `~/.config/token-usage/agy/accounts/`. Queries use a persistent isolated HOME
  per account (`~/.config/token-usage/agy/homes/<id>/`), run the unmodified
  official `agy usage --json`, never call internal Google APIs directly, and
  sync the token refreshed inside the isolated HOME back into the snapshot.
- Each account has a separate 15-minute cache; queries for multiple agy
  accounts are serialized with a gap, with no model requests or automatic
  account rotation. `switch` saves the active token first, refuses while the
  shared agy server has active turns, and rolls back on write/verification
  failure.
- Stay within the official terms: query only accounts you own; this feature
  does not share/pool accounts or hand OAuth tokens to third-party endpoints
  outside agy. Official terms/FAQ may change—verify before relying on it.

### Diagnostics

```bash
token-usage doctor
```

`doctor` is read-only and does not create config or session files. It exits
non-zero when any check fails (warnings do not affect the exit code), so it can
be used in scripts and CI.

### Shell alias

```bash
token-usage alias install     # install the 'tu' alias
token-usage alias uninstall
token-usage completion zsh    # print completion script (bash|zsh|fish|powershell)
```

Alias install/uninstall and completion script generation are also in the GUI
**Settings** page under CLI integration (shell completion scripts can be copied
or downloaded).

### Version & updates

```bash
token-usage version
token-usage update --check    # report only; do not install
token-usage update
```

`update` installs the raw release binary only after verifying the SHA-256
entry from the release's `checksums.txt`. The GUI **Settings** page offers the
same check and install flow with a confirmation sheet and a restart notice
(the server never restarts itself).

## Internationalization (i18n)

token-usage supports Chinese (zh) and English (en). English is the default.

### Switching language

```bash
# View current language
tu lang

# Switch to Chinese
tu lang zh

# Switch to English
tu lang en
```

### Per-run language override

```bash
# Use Chinese for this run only (does not persist)
token-usage --lang zh

# Environment variable (higher priority than config)
TOKEN_USAGE_LANG=zh token-usage
```

### Language priority

1. `--lang` flag (highest)
2. `TOKEN_USAGE_LANG` environment variable
3. `config.yaml` `language` field (set by `tu lang`)
4. System locale `LC_ALL` / `LC_MESSAGES` / `LANG` (zh* → zh, otherwise en)
5. Default: en

## Short aliases

| Command | Alias |
|---------|-------|
| `add` | `a` |
| `rm` | `remove` |
| `ls` | `list` |
| `export` | `ae` |
| `import` | `ai` |
| `provider` | `pr` |
| `gui` | `web` |
| `token-usage` | `tu` (shell alias) |

## Global flags

| Flag | Description |
|------|-------------|
| `-j, --json` | JSON output |
| `-n, --account` | Specify account |
| `-o, --output` | Output to file |
| `--no-color` | Disable color output |
| `-c, --cached` | Show the cached quota snapshot immediately without network requests |
| `--refresh` | Bypass short-lived quota caches (also `TOKEN_USAGE_REFRESH`) |
| `--lang` | Set display language for this run (`en` or `zh`) |

## Configuration

Config file: `~/.config/token-usage/config.yaml`

```yaml
version: "3"
providers:
  opencode:
    enabled: true
    default_account: work
    accounts:
      local:
        source: local         # reads opencode-go from ~/.local/share/opencode/auth.json
        opencode_auth: opencode-go
      work:
        source: manual        # key stored in the credential store
        key_id: "abc123"      # last 6 chars only
      personal:
        source: manual
  claude:
    enabled: true
    creds_path: ~/.claude/.credentials.json
    accounts:
      local:
        source: local         # read from the Claude Code login
  codex:
    enabled: true
    auth_path: ~/.codex/auth.json  # active auth file
    auth_dirs: []                  # extra read-only discovery directories
    accounts:
      local:
        source: local
  antigravity:
    enabled: true
    accounts:
      local:
        source: local         # uses the agy CLI login (Google AI Pro)
  volcengine:
    enabled: true
    accounts:
      coding-plan:
        source: arkcli        # uses the official arkcli login
        plan: coding          # coding | agent
custom:
  minimax:
    query_type: minimax       # zai-glm | kimi | minimax (Token Plan) | deepseek | openai-compatible
    base_url: https://api.minimaxi.com
    display_name: MiniMax
    enabled: true
    accounts:
      main:
        source: local         # key read from opencode auth.json
        opencode_auth: minimax-cn
  my-glm:
    query_type: zai-glm
    base_url: https://api.z.ai
    enabled: true
    accounts:
      main:
        source: manual
color_thresholds:
  warning: 50
  danger: 80
max_concurrent_requests: 5
use_master_password: false
```

### Configuration options

| Option | Default | Description |
|--------|---------|-------------|
| `providers.*.enabled` | true | Enable/disable provider |
| `providers.*.endpoint` | - | Custom API endpoint |
| `providers.*.creds_path` | - | Claude credentials file override |
| `providers.*.auth_path` | - | Codex active auth file override |
| `providers.codex.auth_dirs` | - | Extra Codex auth discovery directories (scanned recursively) |
| `providers.*.default_account` | - | Default account marker shown with `->` in listings |
| `providers.*.accounts.*.source` | manual | `manual` (credential store), `local` (tool login), `arkcli` (official ark CLI profile), or `cli` (official CLI login) |
| `providers.*.accounts.*.opencode_auth` | - | opencode auth.json entry for a local account (`opencode-go`, `minimax-cn`, ...) |
| `providers.*.accounts.*.plan` | - | Volcano plan (`coding` or `agent`) |
| `providers.*.accounts.*.profile` | - | Volcano `arkcli` profile |
| `providers.*.accounts.*.arkcli_home` | - | Alternate HOME for a separate `arkcli` login |
| `providers.*.accounts.*.local_tool` | - | Local tool id for an imported pointer (`opencode`, `dsh`, `mcode`, `zcode`, `kimi-code`, `claude`, `codex`) |
| `providers.*.accounts.*.local_ref` | - | Tool-specific pointer within `local_tool` |
| `providers.*.accounts.*.local_home` | - | HOME used to resolve a cross-platform local source |
| `custom.*.query_type` | required | Built-in query implementation |
| `color_thresholds.warning` | 50 | Consumed percentage at which the remaining bar turns yellow |
| `color_thresholds.danger` | 80 | Consumed percentage at which the remaining bar turns red |
| `max_concurrent_requests` | 5 | Max parallel API requests |
| `use_master_password` | false | Use custom master password for encrypted storage |
| `language` | - | Display language: `zh` (Chinese) or `en` (English) |

## Environment variables

| Variable | Description |
|----------|-------------|
| `NO_COLOR` | Disable color output (see [no-color.org](https://no-color.org)) |
| `TOKEN_USAGE_MASTER_PASSWORD` | Master password for encrypted storage |
| `TOKEN_USAGE_KEYRING_PASSWORD` | Password for keyring file backend |
| `TOKEN_USAGE_LANG` | Display language override (`zh` or `en`) |
| `TOKEN_USAGE_KEYRING_DISABLED` | Disable system keyring probing and use the encrypted file backend (headless/CI environments) |
| `TOKEN_USAGE_REFRESH` | Any non-empty value bypasses short-lived quota caches |
| `TOKEN_USAGE_CODEX_BIN` | Override the Codex CLI binary path |
| `TOKEN_USAGE_CODEX_CACHE_DIR` | Override the Codex quota cache directory |
| `TOKEN_USAGE_AGY_BIN` | Override the Antigravity CLI (`agy`) binary path |
| `TOKEN_USAGE_DEBUG` | Non-empty value writes Claude raw API responses to `~/.config/token-usage/claude_debug.log` (sensitive; delete after debugging) |

Local-tool discovery also honors `CLAUDE_CONFIG_DIR`, `CODEX_HOME`,
`XDG_DATA_HOME`, `DSH_HOME`, `KIMI_CODE_HOME`, `KIMI_SHARE_DIR`,
`MINIMAX_DATA_DIR`, `ZCODE_DATA_BASE_DIR`, and `OPENCODE_CONFIG`.

## Security

- API keys are stored in the system keyring (Linux: Secret Service, macOS: Keychain, Windows: Credential Manager)
- Config file only stores the last 6 characters of a key ID (`sk-...XXXXXX`); keys of 6 or fewer characters are not stored in config
- Falls back to an AES-256-GCM encrypted secrets file (`~/.config/token-usage/secrets.enc`) if the keyring is unavailable
- With `use_master_password` off/unset, the encrypted-file fallback uses the fixed password `token-usage-default` and is only obfuscation against casual inspection; set `use_master_password: true` (or `TOKEN_USAGE_MASTER_PASSWORD`) for real protection
- Child CLIs (`agy`, `bl`, `arkcli`, `opencode`, `codex`, `sqlite3`, `gh`, ...) inherit a sanitized environment without TU/provider secrets
- Config and secrets files use restrictive permissions (0600); secrets file access is serialized across processes on Windows and Unix

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Error (usage, auth, network, config, keyring, or doctor check failure) |

## License

MIT
