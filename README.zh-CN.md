[English](README.md) | 简体中文

# token-usage

[![CI](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml)
[![CodeQL](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml)
[![Release](https://img.shields.io/github/v/release/emmmdty/token-usage)](https://github.com/emmmdty/token-usage/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/emmmdty/token-usage.svg)](https://pkg.go.dev/github.com/emmmdty/token-usage)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

多供应商 AI 编程工具用量监控——统一查询 OpenCode Go、Claude、Codex、Antigravity（Google AI Pro）、火山引擎以及用户自定义编码计划供应商的配额用量。

## 功能特性

- **多供应商支持** —— OpenCode Go、Claude、Codex、Antigravity（Google AI Pro）、火山引擎（Coding/Agent Plan），以及自定义供应商（Z.ai GLM、Kimi、MiniMax M Plan、DeepSeek、openai 兼容）
- **供应商 → 账户层级** —— 每个供应商支持多个账户
- **本地登录检测** —— 自动检测 Claude/Codex/Opencode/Antigravity 的本地登录并提议复用，不改动这些文件本身
- **内置 Provider 目录** —— Z.ai GLM、Kimi、MiniMax、DeepSeek、Moonshot、OpenRouter、SiliconFlow 均可直接选择，无需输入查询类型和 base URL
- **自定义供应商实时校验** —— 只有配额查询真正可用的自定义供应商才会被保存
- **配额监控** —— 5 小时滚动、每周、每月窗口一屏尽览；表格显示**剩余**额度
- **诊断** —— `doctor` 检查配置、keyring、arkcli/agy、网络与连通性
- **Shell 别名** —— 一键安装/卸载 `tu` 快捷方式
- **JSON 输出** —— `--json` 获得机器可读输出
- **安全存储** —— API 密钥存入系统 keyring，不可用时回退到加密配置文件
- **并发查询** —— 并行拉取配额，并发数可配置

## 支持的供应商

| 供应商 | 认证方式 | 配额窗口 |
|----------|-------------|---------------|
| **OpenCode Go** | API Key | 5h / 每周 / 每月 |
| **Claude** | OAuth（自动检测 Claude Code 登录） | 5h / 7d |
| **Codex** | OAuth（自动检测 Codex 登录） | 5h / 7d |
| **Antigravity（Google AI Pro/Ultra）** | 官方 `agy` CLI 登录 | 5h / 每周 |
| **火山引擎（Coding Plan）** | API key 探测或官方 `arkcli` | 会话 / 每周 / 每月 |
| **Z.ai GLM（Coding Plan）** | API Key | token/credit 限额 |
| **Kimi（Coding Plan）** | API Key | 5h / 每周 |
| **MiniMax M Plan** | Subscription Key | 5h / 每周 |
| **MiniMax API** | API Key | 余额（按量付费） |
| **DeepSeek** | API Key | 余额（按量付费） |
| **Moonshot / Kimi API** | API Key | 余额（按量付费） |
| **OpenRouter** | API Key | credits（管理 Key 可查购买/已用） |
| **SiliconFlow** | API Key | 余额（按量付费） |
| **openai 兼容** | API Key | 计费端点（如可用） |

Z.ai GLM、MiniMax、Moonshot、SiliconFlow 都有独立的**国际**和中国区变体
（Base URL 不同）。已存在的 Provider 会按“查询实现 + Base URL”匹配，所以旧的
`minimax` 条目会显示成 MiniMax M Plan (China)，不会再重复出现一个 MiniMax。

所有 Provider 在同一份目录中：原生登录型（opencode、Claude Code、Codex、
Antigravity CLI、火山引擎）和 API Key 型（Z.ai、Kimi、MiniMax、DeepSeek、
Moonshot、OpenRouter、SiliconFlow）在 `add` / `provider add` 里统一列出，
区别只是凭证来源。

### Antigravity（Google AI Pro/Ultra）配额

Antigravity 不通过公开 HTTP API 暴露订阅配额。`token-usage` 因此调用官方
Antigravity CLI（1.5.22+），读取与其 `/usage` 面板一致的数据：

```bash
token-usage add antigravity --use-local
token-usage
```

该 Provider 以只读方式执行 `agy usage --json`，把 Gemini 分组的 5 小时与每周
窗口映射到常规列；Claude/GPT 共享分组会作为行下备注显示。请确保 `agy` 已安装
并登录（直接运行 `agy`）。不会直接调用 Google 的内部配额接口——那违反
Antigravity 的服务条款，可能导致付费账号被封禁。

### 火山引擎配额

火山方舟不提供基于普通 API key 的配额窗口查询。`token-usage` 因此工作在两种模式下：

1. **arkcli 模式（推荐）** —— 如果安装并登录了官方 [ark-cli](https://github.com/volcengine/ark-cli)
   （`npm i -g @volcengine/ark-cli && arkcli auth login`），则通过 `arkcli usage plan`
   获取完整的 5h/每周/每月窗口。调用时会注入 `ARKCLI_NO_UPDATE_NOTIFIER=1` 与
   agent 调用方元数据，因此不会触发静默更新或交互式提示。
2. **探测模式** —— 否则使用 API key（自动读取 `~/.config/opencode/opencode.json`
   或手动输入）通过 1-token 补全校验密钥；用量显示 `n/a` 并提示安装 arkcli。

> 注意：ark-cli 安装器默认会向本地 AI agent 注入 skills。安装时设置
> `ARKCLI_SKIP_POSTINSTALL=1` 可跳过该行为。

#### 火山引擎多账号

opencode.json 中每个火山账号一个 provider 条目（例如每个手机号一条）。
`token-usage` 会读取全部条目，并为每条注册一个独立账户、各自绑定自己的 key：

```bash
token-usage add volcengine --use-local
# 检测到 2 个火山引擎账号（opencode.json）。全部添加？[Y/n]
```

当账户的 key 与某个已登录的 arkcli profile 匹配（按 key 尾号匹配）时，可获取
完整配额窗口；否则走 key 探测，窗口显示 `n/a`。也可以用 `--profile` 显式绑定
profile，或用 `--opencode-provider <id>` 只添加某一个条目。

arkcli 的**每个 HOME 只保留一个登录身份**，要同时监控两个火山账号的完整
窗口，需要给每个账号准备一个独立的 arkcli HOME：

```bash
mkdir -p ~/.config/token-usage/arkcli-homes/coding-plan{,-2}
HOME=~/.config/token-usage/arkcli-homes/coding-plan   arkcli auth login volc-sso  # 手机号 1
HOME=~/.config/token-usage/arkcli-homes/coding-plan-2 arkcli auth login volc-sso  # 手机号 2

token-usage add volcengine coding-plan \
  --plan coding --use-local \
  --opencode-provider Volcano-Engine-coding-plan \
  --arkcli-home ~/.config/token-usage/arkcli-homes/coding-plan
```

之后每个账户都通过自己的登录独立查询，互不影响。

#### 长期免登录（AK/SK，推荐）

volc-sso 的会话由服务端定期吊销（实测约 2 天），需要反复重新登录。把
coding plan 订阅查询改用**永久 AK/SK**（火山 IAM 访问密钥）即可一劳永逸：
配额查询走 OpenTOP 管理面签名，与 SSO 会话无关，永不过期。

1. 在火山引擎控制台（每个账号分别操作）创建 IAM 子用户，授予 Ark 只读系统
   策略（或包含 `ListSubscribeTrade` 与 coding plan 用量查询的自定义策略），
   并为它创建 API 访问密钥（AK/SK）。
2. 在该账号的 arkcli HOME 中创建 platform profile（一条命令）：

   ```bash
   HOME=~/.config/token-usage/arkcli-homes/coding-plan-2 \
     arkcli config init --profile platform_cn-beijing_default \
     --access-key <AK> --secret-key <SK> --region cn-beijing
   ```

3. 在 token-usage 中把账户显式绑定到该 profile（编辑 `~/.config/token-usage/config.yaml`，
   在对应 volcengine 账户下加 `profile: platform_cn-beijing_default`；
   不绑定则仍会按 key 尾号自动匹配到已失效的 SSO profile）。
4. 验证：

   ```bash
   HOME=~/.config/token-usage/arkcli-homes/coding-plan-2 \
     arkcli usage plan --profile platform_cn-beijing_default --format json
   ```

注意：AK/SK 是长期凭证，务必使用只读子用户，不要把主账号的 AK/SK 放进来。
HOME 里原来的 volc-sso 登录可以保留（失效也不影响查询）；`token-usage doctor`
会识别 AK/SK profile 并跳过其 SSO 状态检查。

## 安装

### 安装脚本（推荐）

```bash
curl -fsSL https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.sh | sh
```

自动下载当前平台最新的 release 二进制，校验 sha256 后安装到 `~/.local/bin`
（用 `TOKEN_USAGE_INSTALL_DIR` 指定目录；`TOKEN_USAGE_VERSION=v0.8.1` 固定版本）。

### Go install

```bash
go install github.com/emmmdty/token-usage/cmd/token-usage@latest
```

需要 Go 1.26.6+。如果 `~/go/bin` 不在 PATH 中：

```bash
GOBIN=~/.local/bin go install github.com/emmmdty/token-usage/cmd/token-usage@latest
```

### 下载二进制

从 [GitHub Releases](https://github.com/emmmdty/token-usage/releases) 下载最新版本。

支持 Linux、macOS、Windows（amd64/arm64）。

### 从源码构建

```bash
git clone https://github.com/emmmdty/token-usage.git
cd token-usage
go build -o token-usage ./cmd/token-usage/
```

## 快速开始

```bash
# 直接运行 —— 显示所有已配置供应商的用量
token-usage

# 或使用别名
tu

# 首次使用：交互式添加一个账户
tu add
```

## 使用方法

### 添加账户 / Provider

`add` 既可以给已有 Provider 添加账户，也可以直接选择内置 Provider
（Z.ai GLM、Kimi、MiniMax、DeepSeek、Moonshot、OpenRouter、SiliconFlow），
一次创建 Provider 和它的第一个账户。只有“只想定义 Provider、暂不加账户”时才需要
`provider add`。

Provider 菜单先列本机已配置的 Provider（按显示名排序），再按字母顺序列出可用的
内置 Provider。输入关键字可以忽略大小写过滤；空行恢复完整列表。

```bash
# 交互式：选择已有 Provider 或内置 Provider
token-usage add

# 给已有 Provider 添加账户（原生登录型 Provider 会先检测本地登录）
token-usage add claude
token-usage add opencode work
token-usage add opencode local --use-local

# 选择内置 Provider 后一次创建 Provider + 第一个账户
token-usage add deepseek main --key <api-key>

# 火山引擎 / Antigravity
token-usage add volcengine --plan coding --use-local
token-usage add antigravity --use-local
```

### 查看 / 删除账户

```bash
# 按 Provider 分组列出账户（-> 标记默认账户）
token-usage ls
token-usage ls opencode          # 只看某个 Provider

# 删除账户；省略参数时交互选择
token-usage rm opencode/work
# 自定义 Provider 的最后一个账户被删除时，Provider 会一并移除
```

`token-usage` 只做查询，不会修改 opencode 自己的 `auth.json`。

### Provider 管理（较少使用）

```bash
token-usage provider list

# 交互式：启用原生登录型或内置 Provider
# （Z.ai GLM、Kimi、MiniMax、DeepSeek、Moonshot、OpenRouter、SiliconFlow）
token-usage provider add

# 非交互式定义 Provider（暂不含账户）
token-usage provider add my-glm --query-type zai-glm \
  --base-url https://api.z.ai

# 启用原生登录型 Provider
token-usage provider add claude

token-usage provider disable claude
token-usage provider enable claude
token-usage provider remove my-glm
```

`provider add` 只创建 Provider 定义；账户和 Key 通过 `token-usage add` 添加并校验。

`export` / `import` 仍可用于备份和迁移（不含密钥）：

```bash
token-usage export
token-usage import accounts.json
```

> 日常只需要 `add` / `rm` / `ls`，以及默认的配额视图。

### 配额

```bash
# 查看所有已配置账户的用量
token-usage

# 过滤：供应商、账户，或 供应商/账户
token-usage volcengine
token-usage -n work
token-usage -n opencode/work

# JSON 输出（percent = 已用，remaining = 剩余）
token-usage --json
```

人类可读表格显示**剩余百分比**：进度条越满表示剩余越多，红色空条表示已用尽。

### 诊断

```bash
token-usage doctor
```

`doctor` 在任何检查项失败时以非零码退出（WARN 警告不影响退出码），可用于脚本与 CI。

### Shell 别名

```bash
token-usage alias install     # 安装 'tu' 别名
token-usage alias uninstall
```

### 版本与更新

```bash
token-usage version
token-usage update
```

## 国际化（i18n）

token-usage 支持中文（zh）和英文（en）。默认英文。

### 切换语言

```bash
# 查看当前语言
tu lang

# 切换到中文
tu lang zh

# 切换到英文
tu lang en
```

### 单次运行覆盖语言

```bash
# 仅本次运行使用中文（不持久化）
token-usage --lang zh

# 环境变量（优先级高于配置）
TOKEN_USAGE_LANG=zh token-usage
```

### 语言优先级

1. `--lang` 标志（最高）
2. `TOKEN_USAGE_LANG` 环境变量
3. `config.yaml` 的 `language` 字段（由 `tu lang` 设置）
4. 系统 `LANG`/`LC_ALL`（zh* → zh，否则 en）
5. 默认：en

## 短别名

| 命令 | 别名 |
|---------|-------|
| `add` | `a` |
| `rm` | `remove` |
| `ls` | `list` |
| `export` | `ae` |
| `import` | `ai` |
| `provider` | `pr` |
| `token-usage` | `tu`（shell 别名） |

## 全局标志

| 标志 | 说明 |
|------|-------------|
| `-j, --json` | JSON 输出 |
| `-n, --account` | 指定账户 |
| `-o, --output` | 输出到文件 |
| `--no-color` | 关闭彩色输出 |

## 配置

配置文件：`~/.config/token-usage/config.yaml`

```yaml
version: "3"
providers:
  opencode:
    enabled: true
    default_account: work
    accounts:
      local:
        source: local         # 读取 ~/.local/share/opencode/auth.json 的 opencode-go
        opencode_auth: opencode-go
      work:
        source: manual        # 密钥存于凭据存储
        key_id: "abc123"      # 仅存最后 6 位
      personal:
        source: manual
  claude:
    enabled: true
    creds_path: ~/.claude/.credentials.json
    accounts:
      local:
        source: local         # 读取 Claude Code 登录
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
        source: local         # 使用 agy CLI 登录（Google AI Pro）
  volcengine:
    enabled: true
    accounts:
      coding-plan:
        source: local         # API key 自动读取自 opencode.json
        plan: coding          # coding | agent
custom:
  minimax:
    query_type: minimax       # zai-glm | kimi | minimax（M Plan）| deepseek | openai-compatible
    base_url: https://api.minimaxi.com
    display_name: MiniMax
    enabled: true
    accounts:
      main:
        source: local         # 从 opencode auth.json 读取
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

### 配置项

| 选项 | 默认值 | 说明 |
|--------|---------|-------------|
| `providers.*.enabled` | true | 启用/停用供应商 |
| `providers.*.endpoint` | - | 自定义 API 端点 |
| `providers.*.default_account` | - | 列表中用 `->` 标记的默认账户 |
| `providers.*.accounts.*.source` | manual | `manual`（凭据存储）或 `local`（工具自身登录） |
| `providers.*.accounts.*.opencode_auth` | - | local 账户读取的 opencode auth.json 条目（`opencode-go`、`minimax-cn` 等） |
| `custom.*.query_type` | 必填 | 内置查询实现 |
| `color_thresholds.warning` | 50 | 已用百分比达到该值时，剩余进度条变黄 |
| `color_thresholds.danger` | 80 | 已用百分比达到该值时，剩余进度条变红 |
| `max_concurrent_requests` | 5 | 最大并行 API 请求数 |
| `use_master_password` | false | 加密存储使用自定义主密码 |
| `language` | - | 显示语言：`zh`（中文）或 `en`（英文） |

## 环境变量

| 变量 | 说明 |
|----------|-------------|
| `NO_COLOR` | 关闭彩色输出（见 [no-color.org](https://no-color.org)） |
| `TOKEN_USAGE_MASTER_PASSWORD` | 加密存储的主密码 |
| `TOKEN_USAGE_KEYRING_PASSWORD` | keyring 文件后端的密码 |
| `TOKEN_USAGE_LANG` | 显示语言覆盖（`zh` 或 `en`） |
| `ARKCLI_SKIP_POSTINSTALL` | 跳过 ark-cli 安装器的副作用（agent skill 注入） |
| `TOKEN_USAGE_KEYRING_DISABLED` | 禁用系统 keyring 探测，改用加密文件后端（适用于无 keyring 的环境） |

## 安全

- API 密钥存储在系统 keyring（Linux: Secret Service，macOS: Keychain，Windows: Credential Manager）
- 配置文件只保存密钥 ID 的最后 6 位（`sk-...XXXXXX`）
- keyring 不可用时回退到 AES-256-GCM 加密配置文件
- 加密配置可选用主密码
- 配置与密钥文件使用受限权限（0600）

## 退出码

| 退出码 | 含义 |
|------|---------|
| 0 | 成功 |
| 1 | 错误（用法、认证、网络、配置、keyring，或 doctor 检查失败） |

## 许可证

MIT
