English | [简体中文](README.zh-CN.md)

# token-usage

[![CI](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml)
[![CodeQL](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml)
[![Release](https://img.shields.io/github/v/release/emmmdty/token-usage)](https://github.com/emmmdty/token-usage/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/emmmdty/token-usage.svg)](https://pkg.go.dev/github.com/emmmdty/token-usage)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Multi-provider AI coding tool usage monitor — query quota usage across OpenCode Go, Claude, Codex, Antigravity (Google AI Pro), Volcano Engine, and user-defined custom coding-plan providers.

## Features

- **Multi-provider support** — OpenCode Go, Claude, Codex, Antigravity (Google AI Pro), Volcano Engine (Coding/Agent Plan), plus custom providers (Z.ai GLM, Kimi, MiniMax M Plan, DeepSeek, openai-compatible)
- **Provider → account hierarchy** — every provider supports multiple accounts
- **Local login detection** — Claude/Codex/Opencode/Antigravity logins are auto-detected and offered for reuse without touching those files
- **Built-in provider catalog** — Z.ai GLM, Kimi, MiniMax, DeepSeek, Moonshot, OpenRouter, and SiliconFlow are selectable; no query type or base URL typing needed
- **Custom providers with live validation** — a custom provider is only saved if its quota query actually works
- **Quota monitoring** — 5-hour rolling, weekly, and monthly windows in one view; the table shows how much is **left**
- **Diagnostics** — `doctor` checks config, keyring, arkcli/agy, network, and connectivity
- **Shell aliases** — install/uninstall the `tu` shortcut
- **JSON output** — machine-readable output with `--json`
- **Secure storage** — API keys stored in system keyring, with fallback to encrypted config
- **Concurrent queries** — parallel quota fetching with configurable concurrency

## Supported Providers

| Provider | Auth Method | Quota Windows |
|----------|-------------|---------------|
| **OpenCode Go** | API Key | 5h / Weekly / Monthly |
| **Claude** | OAuth (auto-detected from Claude Code) | 5h / 7d |
| **Codex** | OAuth (auto-detected from Codex) | 5h / 7d |
| **Antigravity (Google AI Pro/Ultra)** | Official `agy` CLI login | 5h / Weekly |
| **Volcano Engine (Coding Plan)** | API key probe or official `arkcli` | session / Weekly / Monthly |
| **Z.ai GLM (Coding Plan)** | API Key | token/credit limits |
| **Kimi (Coding Plan)** | API Key | 5h / Weekly |
| **MiniMax M Plan** | Subscription Key | 5h / Weekly |
| **MiniMax API** | API Key | balance (pay-as-you-go) |
| **DeepSeek** | API Key | balance (pay-as-you-go) |
| **Moonshot / Kimi API** | API Key | balance (pay-as-you-go) |
| **OpenRouter** | API Key | credits (management key for purchased/used) |
| **SiliconFlow** | API Key | balance (pay-as-you-go) |
| **openai-compatible** | API Key | billing endpoints when available |

Z.ai GLM, MiniMax, Moonshot, and SiliconFlow have separate **Global** and
**China** variants (different base URLs). Existing providers are matched by
query implementation + base URL, so an older `minimax` entry is recognized as
MiniMax M Plan (China) instead of showing up as a second provider.

All providers live in one catalog. Native-login providers (opencode, Claude
Code, Codex, Antigravity CLI, Volcano Engine) and API-key plans (Z.ai, Kimi,
MiniMax, DeepSeek, Moonshot, OpenRouter, SiliconFlow) are listed together in
`add` / `provider add`; the difference is only the credential source.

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

### Volcano Engine quota

Volcano (Ark) does not expose quota windows through plain API keys. `token-usage`
therefore works in two modes:

1. **arkcli mode (recommended)** — if the official [ark-cli](https://github.com/volcengine/ark-cli)
   is installed and logged in (`npm i -g @volcengine/ark-cli && arkcli auth login`),
   full 5h/weekly/monthly windows are fetched via `arkcli usage plan`. The CLI is
   invoked with `ARKCLI_NO_UPDATE_NOTIFIER=1` and agent caller metadata, so no
   silent updates or interactive prompts are triggered.
2. **Probe mode** — otherwise the API key (auto-read from `~/.config/opencode/opencode.json`
   or entered manually) is validated with a 1-token completion; usage shows `n/a`
   with a hint to install arkcli.

> Note: the ark-cli installer injects skills into local AI agents by default.
> Set `ARKCLI_SKIP_POSTINSTALL=1` during installation to skip that.

#### Multiple Volcano accounts

`opencode.json` can hold one provider entry per Volcano account (e.g. one
per phone number). `token-usage` reads them all and registers one account
per entry, each pinned to its own key:

```bash
token-usage add volcengine --use-local
# Detected 2 Volcano accounts in opencode.json. Add all of them? [Y/n]
```

Quota windows come from arkcli when the account's key matches a logged-in
profile (matched by key suffix); otherwise the key is probed and windows
show `n/a`. You can also bind an arkcli profile explicitly with `--profile`,
or pick a single opencode.json entry with `--opencode-provider <id>`.

Because arkcli keeps a **single login per HOME**, tracking two Volcano
accounts with full windows at the same time needs one arkcli HOME each:

```bash
mkdir -p ~/.config/token-usage/arkcli-homes/coding-plan{,-2}
HOME=~/.config/token-usage/arkcli-homes/coding-plan   arkcli auth login volc-sso  # phone 1
HOME=~/.config/token-usage/arkcli-homes/coding-plan-2 arkcli auth login volc-sso  # phone 2

token-usage add volcengine coding-plan \
  --plan coding --use-local \
  --opencode-provider Volcano-Engine-coding-plan \
  --arkcli-home ~/.config/token-usage/arkcli-homes/coding-plan
```

Each account then queries through its own login, independently.

#### Log in once (AK/SK, recommended)

volc-sso sessions are revoked server-side after a couple of days, forcing
repeated interactive logins. Switch the subscription query to a **permanent
AK/SK** (a Volcano IAM access key) instead: quota queries are then signed
against the OpenTOP control plane directly and never expire.

1. In the Volcano console (once per account), create an IAM sub-user with the
   Ark read-only system policy (or a custom policy covering
   `ListSubscribeTrade` and the coding-plan usage queries), and create an
   API access key for it.
2. Create a platform profile in that account's arkcli HOME (one command):

   ```bash
   HOME=~/.config/token-usage/arkcli-homes/coding-plan-2 \
     arkcli config init --profile platform_cn-beijing_default \
     --access-key <AK> --secret-key <SK> --region cn-beijing
   ```

3. Bind the token-usage account to that profile explicitly (edit
   `~/.config/token-usage/config.yaml`, add `profile: platform_cn-beijing_default`
   under the volcengine account; without it the key-suffix auto-match still
   picks the dead SSO profile).
4. Verify:

   ```bash
   HOME=~/.config/token-usage/arkcli-homes/coding-plan-2 \
     arkcli usage plan --profile platform_cn-beijing_default --format json
   ```

Note: an AK/SK is a long-lived credential — use a read-only sub-user, never
the root account's own key. The old volc-sso login can stay in the HOME
(its expiry no longer matters); `token-usage doctor` recognizes AK/SK
profiles and skips their SSO check.

## Installation

### Install script (recommended)

```bash
curl -fsSL https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.sh | sh
```

Downloads the latest release binary for your platform, verifies its
sha256 checksum, and installs it to `~/.local/bin` (override with
`TOKEN_USAGE_INSTALL_DIR`; pin a version with `TOKEN_USAGE_VERSION=v0.8.1`).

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

# First time? Add an account interactively
tu add
```

## Usage

### Adding accounts / providers

`add` adds an account to an existing provider, or picks a built-in provider
(Z.ai GLM, Kimi, MiniMax, DeepSeek, Moonshot, OpenRouter, SiliconFlow) to
create the provider and its first account in one step. Use `provider add`
only when you want to define a provider without an account yet.

Provider menus list locally configured providers first (alphabetical by display
name), then available built-in providers alphabetically. Typing a keyword
filters the list case-insensitively; an empty line restores it.

```bash
# Interactive: choose an existing provider or a built-in provider
token-usage add

# Add an account to an existing provider (native-login providers detect local logins first)
token-usage add claude
token-usage add opencode work
token-usage add opencode local --use-local

# Create a built-in provider + its first account in one step
token-usage add deepseek main --key <api-key>

# Volcano Engine / Antigravity
token-usage add volcengine --plan coding --use-local
token-usage add antigravity --use-local
```

### List / remove accounts

```bash
# List accounts grouped by provider (-> marks the default account)
token-usage ls
token-usage ls opencode          # filter by provider

# Remove an account (interactive when omitted)
token-usage rm opencode/work
# Removing the last account of a custom provider removes the provider too
```

`token-usage` only queries; it never modifies opencode's own `auth.json`.

### Provider management (less frequently used)

```bash
token-usage provider list

# Interactive: enable a native-login provider or a built-in provider
# (Z.ai GLM, Kimi, MiniMax, DeepSeek, Moonshot, OpenRouter, SiliconFlow)
token-usage provider add

# Define a provider non-interactively (no account yet)
token-usage provider add my-glm --query-type zai-glm \
  --base-url https://api.z.ai

# Enable a native-login provider
token-usage provider add claude

token-usage provider disable claude
token-usage provider enable claude
token-usage provider remove my-glm
```

`provider add` only creates the provider definition. Use `token-usage add` to
attach an account (and validate the key).

`export` / `import` still work for backup and migration (no secrets):

```bash
token-usage export
token-usage import accounts.json
```

> Daily use is just `add` / `rm` / `ls` plus the default quota view.

### Quota

```bash
# Show usage for all configured accounts
token-usage

# Filter: provider, account, or provider/account
token-usage volcengine
token-usage -n work
token-usage -n opencode/work

# JSON output (percent = consumed, remaining = left)
token-usage --json
```

The human-readable table renders **remaining** percentages. A full bar means
plenty of quota left; an empty red bar means exhausted.

### Diagnostics

```bash
token-usage doctor
```

`doctor` exits non-zero when any check fails (warnings do not affect the
exit code), so it can be used in scripts and CI.

### Shell alias

```bash
token-usage alias install     # install the 'tu' alias
token-usage alias uninstall
```

### Version & updates

```bash
token-usage version
token-usage update
```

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
4. System `LANG`/`LC_ALL` (zh* → zh, otherwise en)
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
| `token-usage` | `tu` (shell alias) |

## Global flags

| Flag | Description |
|------|-------------|
| `-j, --json` | JSON output |
| `-n, --account` | Specify account |
| `-o, --output` | Output to file |
| `--no-color` | Disable color output |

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
    auth_path: ~/.codex/auth.json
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
        source: local         # API key auto-read from opencode.json
        plan: coding          # coding | agent
custom:
  minimax:
    query_type: minimax       # zai-glm | kimi | minimax (M Plan) | deepseek | openai-compatible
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
| `providers.*.default_account` | - | Default account marker shown with `->` in listings |
| `providers.*.accounts.*.source` | manual | `manual` (credential store) or `local` (tool login) |
| `providers.*.accounts.*.opencode_auth` | - | opencode auth.json entry for a local account (`opencode-go`, `minimax-cn`, ...) |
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
| `ARKCLI_SKIP_POSTINSTALL` | Skip ark-cli installer side effects (agent skill injection) |
| `TOKEN_USAGE_KEYRING_DISABLED` | Disable system keyring probing and use the encrypted file backend (headless/CI environments) |

## Security

- API keys are stored in the system keyring (Linux: Secret Service, macOS: Keychain, Windows: Credential Manager)
- Config file only stores the last 6 characters of each key ID (`sk-...XXXXXX`)
- Falls back to AES-256-GCM encrypted config file if keyring is unavailable
- Master password option for encrypted config
- Config and secrets files use restrictive permissions (0600)

## Exit codes

| Code | Meaning |
|------|---------|
| 0 | Success |
| 1 | Error (usage, auth, network, config, or keyring) |

## License

MIT
