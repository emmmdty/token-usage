[English](README.md) | 简体中文

# token-usage

[![CI](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/ci.yml)
[![CodeQL](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml/badge.svg)](https://github.com/emmmdty/token-usage/actions/workflows/codeql.yml)
[![Release](https://img.shields.io/github/v/release/emmmdty/token-usage)](https://github.com/emmmdty/token-usage/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/emmmdty/token-usage.svg)](https://pkg.go.dev/github.com/emmmdty/token-usage)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**海内外 AI 编程额度统一看板 & Codex / Antigravity 安全多账号管家** —— 单二进制、零反代/零私有接口、缓存秒开 CLI + `statusline` + 内置本地图形界面，原生支持 Windows 与 Linux/WSL。

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/gui-overview-dark.png">
    <source media="(prefers-color-scheme: light)" srcset="docs/assets/gui-overview-light.png">
    <img alt="Token Usage 本地图形界面" src="docs/assets/gui-overview-dark.png" width="92%">
  </picture>
</p>
<p align="center">
  <img alt="Token Usage 终端与状态栏" src="docs/assets/cli-overview.png" width="84%">
</p>

## 功能特性

- **多服务商支持** —— OpenCode Go、Claude、Codex、Antigravity（Google AI Pro）、火山引擎 / 阿里云百炼（Coding Plan），以及 API Key 型服务商（Z.ai GLM、Kimi、MiniMax、DeepSeek、Moonshot、OpenRouter、SiliconFlow、openai 兼容）
- **按计费模式分组** —— Coding Plan、Token Plan（订阅套餐）在前，按量计费（余额）在后；组内按名称首字母排序，Kimi、MiniMax 等厂商名完整显示
- **服务商 → 账户层级** —— 每个服务商支持多个账户
- **首次启动全量扫描** —— 扫描本机 Coding Agent（OpenCode、DSH、MiniMax Code、ZCode、Kimi Code、Claude Code、Codex、Antigravity）的本地登录，多选导入；`tu import` 可随时重跑
- **本地账号引用** —— 只存工具 + 指针（例如 `opencode` / `cred:...`），不复制密钥；每次查询重新读取，key 轮换、登录失效、切换账号都能被发现
- **清晰的服务商/账户入口** —— `tu provider` 只读列出已配置服务商；`provider add` 创建或启用服务商并扫描该服务商的本地/CLI 登录；`tu import` 扫描本地账号；`tu add` 添加手工 API Key（显式传 `--use-local` 才复用本地登录；Antigravity 只能走 CLI）
- **交互式账号管理** —— 需要指定账号的命令都支持省略参数进入可搜索选择器，展示掩码身份、状态和活跃标记，不需要记长用户名；删除类操作会预览影响，非交互必须加 `--yes`
- **Coding Plan** —— 火山引擎、阿里云百炼由用户显式选择，通过官方 `arkcli` / `bl` 查询，不自动探测
- **内置服务商目录** —— Z.ai GLM、Kimi、MiniMax、DeepSeek、Moonshot、OpenRouter、SiliconFlow 均可直接选择，无需输入查询类型和 base URL
- **自定义服务商实时校验** —— 只有配额查询真正可用的自定义服务商才会被保存
- **配额监控** —— 5 小时滚动、每周、每月窗口一屏尽览；百分比保留服务商小数（最多显示两位），表格显示**剩余**额度；真正耗尽的订阅账号（原始已用 ≥100% 或显式耗尽状态）集中在置灰的「额度耗尽」栏目并按恢复时间排序
- **诊断** —— `doctor` 检查配置、keyring、arkcli/agy、网络与连通性
- **Shell 别名** —— 一键安装/卸载 `tu` 快捷方式
- **JSON 输出** —— `--json` 获得机器可读输出
- **本地图形界面** —— `token-usage gui`（别名 `web`）在浏览器打开 iOS 风格的现代界面，覆盖全部 CLI 工作流（配额、账户/服务商、导入导出、Codex 登录/收养/会话/检测、Gemini/agy 登录/收养/切换、更新、别名/补全、诊断）；仅监听本机回环地址并使用进程级令牌，不向浏览器发送密钥，支持 Windows、Linux 和 WSL
- **账户掩码** —— 账户名、手机号、邮箱首尾可见、中间隐藏；main、local 等通用标签保持原样
- **安全存储** —— API 密钥存入系统 keyring，不可用时回退到加密的 secrets 文件
- **并发查询与短时缓存** —— 并行拉取配额；慢速官方 CLI（agy/arkcli/bl）结果短时缓存，热启动更快，`--refresh` 强制刷新

## 支持的服务商

| 服务商 | 认证方式 | 配额窗口 |
|----------|-------------|---------------|
| **OpenCode Go** | API Key | 5h / 每周 / 每月 |
| **Claude** | OAuth（自动检测 Claude Code 登录） | 5h / 7d |
| **Codex** | OAuth（自动检测 Codex 登录） | 5h / 7d |
| **Gemini（Antigravity / Google AI Pro/Ultra）** | 官方 `agy` CLI 登录 | 5h / 每周 |
| **火山引擎（Coding Plan）** | 官方 `arkcli` 登录，显式选择 | 会话 / 每周 / 每月 |
| **阿里云百炼（Coding Plan）** | 官方 `bl` console 登录，显式选择 | 5h / 每周 / 每月 |
| **Z.ai GLM（Token Plan）** | API Key | token/credit 限额 |
| **Kimi（Token Plan）** | API Key | 5h / 每周 |
| **MiniMax（Token Plan）** | API Key | 5h / 每周 |
| **MiniMax API（按量计费）** | API Key | 余额 |
| **DeepSeek（按量计费）** | API Key | 余额 |
| **Moonshot / Kimi API（按量计费）** | API Key | 余额 |
| **OpenRouter（按量计费）** | API Key | credits（管理 Key 可查购买/已用） |
| **SiliconFlow（按量计费）** | API Key | 余额 |
| **openai 兼容** | API Key | 计费端点（如可用） |

Z.ai GLM、MiniMax、Moonshot、SiliconFlow 都有独立的**国际**和国内变体
（Base URL 不同）。已存在的服务商会按“查询实现 + Base URL”匹配，所以旧的
`minimax` 条目会显示成 `MiniMax · Token Plan（国内）`，不会再重复出现一个 MiniMax。

所有服务商在同一份目录中，按 **Coding Plan / Token Plan / 按量计费** 分组；通过首次扫描、
`import`、`add` 或 `provider add` 配置，本地 Agent 的发现规则见
[首次启动与本地账号](#首次启动与本地账号)。火山和阿里云百炼作为显式选择的 Coding Plan
单独处理，不参与自动探测。

### Antigravity（Google AI Pro/Ultra）配额

Antigravity 不通过公开 HTTP API 暴露订阅配额。`token-usage` 因此调用官方
Antigravity CLI（1.5.22+），读取与其 `/usage` 面板一致的数据：

```bash
token-usage add antigravity --use-local
token-usage
```

该服务商以只读方式执行 `agy usage --json`，把 Gemini 分组的 5 小时与每周
窗口映射到常规列；Claude/GPT 共享分组会作为行下备注显示。请确保 `agy` 已安装
并登录（直接运行 `agy`）。不会直接调用 Google 的内部配额接口——那违反
Antigravity 的服务条款，可能导致付费账号被封禁。

### 火山引擎（Coding Plan，显式选择）

火山引擎不是 Coding Agent，不参与首次全量扫描，也不在 `tu add` 的默认列表里。
它只在 `tu provider add` 的 Coding Plan 分类中由用户显式选择。查询走官方
[ark-cli](https://github.com/volcengine/ark-cli) 的登录态：

```bash
npm i -g @volcengine/ark-cli
arkcli auth login
tu provider add volcengine
```

`token-usage` 执行 `arkcli usage plan --format json`（由 arkcli 探测账号真实
订阅，团队席位也能查到），把 `session` / `weekly` / `monthly` 映射到
5 小时 / 周 / 月三列。Coding Plan
只返回百分比，不返回 `used/total`，所以只显示已用百分比和重置时间。没有
arkcli 或未登录时给出安装/登录提示；一个 arkcli HOME 对应一个登录。

### 阿里云百炼（Coding Plan，显式选择）

阿里云百炼同样是用户显式选择的 Coding Plan，不参与自动扫描。配额通过官方
百炼 CLI 查询（需要 console 登录，不是模型 API Key）：

```bash
npm i -g bailian-cli
bl auth login --console
tu provider add bailian
```

`token-usage` 执行 `bl usage coding-plan --output json`，读取
`per5Hour` / `perWeek` / `perBillMonth` 的已用比例和重置时间。没有 `bl`
或未登录时给出安装/登录提示。

### 其他国内 Coding Plan

- **腾讯云 Token Plan**：有官方 `DescribeTokenPlan` 控制面 API，但需要
  腾讯云 AK/SK 和 TeamId，暂未内置。
- **腾讯云 Coding Plan**：未找到官方公开配额 API；社区 HUD 走非公开接口，
  不纳入稳定支持。
- **百度千帆 / 京东云 Coding Plan**：官方没有公开配额查询 API，只在
  控制台查看；`token-usage` 不接非公开接口。

## 安装

### 桌面客户端（Windows & Linux — 双击即用，无需命令行）

直接前往 [GitHub Releases](https://github.com/emmmdty/token-usage/releases) 下载图形安装包：

- **Windows**：下载 `TokenUsage_Setup_windows_amd64.exe`（图形安装向导，自动创建桌面图标、开始菜单与卸载入口）或绿色免安装版 `TokenUsage_windows_amd64.exe` —— 双击零黑框直达原生桌面窗口，关闭自动缩进右下角系统托盘，支持在「设置」中一键开启**开机自动启动**，右键托盘即可秒切 Codex / Gemini 账号。
- **Linux**：下载 `TokenUsage_<version>_linux_amd64.deb`（自动在系统应用菜单注册 **Token Usage** 图标）或 `TokenUsage_linux_amd64.tar.gz`。

### 命令行版 — Windows（PowerShell）

```powershell
irm https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.ps1 | iex
```

自动下载最新 Windows 版本（`amd64`/`arm64`）、校验 SHA-256，安装
`token-usage.exe` 与 `tu.cmd` 快捷命令到 `%LOCALAPPDATA%\Programs\token-usage`
并加入用户 `PATH`（用 `TOKEN_USAGE_INSTALL_DIR` 指定目录，
`TOKEN_USAGE_VERSION=v0.22.4` 固定版本）。

### Linux / WSL（推荐）

```bash
curl -fsSL https://raw.githubusercontent.com/emmmdty/token-usage/main/scripts/install.sh | sh
```

自动下载当前平台最新的 release 二进制，校验 sha256 后安装到 `~/.local/bin`
（用 `TOKEN_USAGE_INSTALL_DIR` 指定目录；`TOKEN_USAGE_VERSION=v0.22.4` 固定版本）。
[GitHub Releases](https://github.com/emmmdty/token-usage/releases) 也提供 Linux
`.deb` 和 `.rpm` 安装包（自动安装 `token-usage` 与 `tu` 软链接）。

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
# 直接运行 —— 显示所有已配置服务商的用量
token-usage

# 或使用别名
tu

# 首次启动会自动扫描本机 Coding Agent，并让你全选/部分选导入
# 以后想重新扫描：
tu import

# 只添加 API Key（不扫描本地）
tu add

# 创建或启用服务商，并扫描该服务商的本地/CLI 登录
tu provider add

# 重命名账号（省略参数进入交互选择）
tu rename opencode/local work

# 交互式删除账号（不需要记长用户名）
tu rm

# 打开内置本地网页界面（别名 web）
tu gui
```

## 使用方法

### 图形界面（GUI）

`token-usage gui`（别名 `tu web`）用同一个二进制启动内置本地网页界面，无需额外运行时、Node 构建步骤或外部 CDN 资源，支持 Windows、Linux 和 WSL。

```bash
tu gui                                  # 自动选择空闲端口并打开浏览器
tu gui --app                            # 优先以无地址栏独立应用窗口打开
token-usage gui --port 8080 --no-open   # 指定端口，不自动打开浏览器

# 常驻托盘 / 后台热缓存与系统桌面通知
tu tray                                 # Windows 原生系统托盘；Linux 热缓存 + notify-send 提醒
tu tray --interval 5m --open            # 启动即打开独立应用窗口，每 5 分钟刷新缓存

# 项目工作区目录账号绑定
tu bind set codex work                  # 将当前目录绑定到 Codex 托管账号 work
tu bind                                 # 只读查看当前目录命中的绑定
tu bind apply                           # 一键按当前目录绑定切换活跃账号
```

- **现代界面** —— 响应式 iOS/iPadOS 风格布局，支持浅色与深色主题、圆角分组卡片、弹出面板，桌面侧边栏在窄屏切换为底部标签栏。导航包含 6 个页面：概览、账户、导入、Codex、Gemini、设置。
- **仅本机 + 令牌安全** —— 只监听 `127.0.0.1`（默认自动选择空闲端口，可用 `--port` 指定）。启动时打印的 URL 在 fragment 中携带进程级随机令牌（`#token=...`），页面通过 Bearer 请求头发送；Host/Origin 校验、无 CORS、严格 CSP 阻止跨站访问，请勿公开分享该 URL。浏览器不会收到 API Key 或原始密钥（只返回密钥后缀与掩码身份），服务端也不记录请求体或访问日志。
- **概览** —— 配额卡片、小数百分比、搜索、计费模式筛选与额度耗尽分组。Codex 卡片显示可用重置卡数量、最近到期时间与「查看详情」面板；可忽略的提醒会标出 24 小时内到期（6 小时内紧急）的重置卡，以及 6 小时内重置且仍有至少 50% 剩余的额度窗口。
- **账户** —— 添加 API Key 或 CLI 登录，只创建自定义服务商定义（稍后再加账号），从 OpenCode auth.json 条目复用自定义服务商 Key，启用/停用/移除服务商，重命名/删除/设默认账户，切换/删除/重命名托管的 Codex 与 agy 账号。
- **导入** —— 扫描本地登录，WSL 下可切换是否包含 Windows 侧，多选导入。
- **Codex 页面** —— 状态卡片显示当前活跃登录/套餐/状态、daemon 状态、运行进程、托管/发现/冲突数量、路径与警告。通过官方 `codex login` 登录（含可选的设备码 device-auth 开关，在隔离 home 中运行，不改变当前活跃登录），实时查看输出并可取消；把发现的 auth 文件导入为托管账号；切换、重命名或删除托管账号；审计会话元数据，解除隔离/从备份恢复/修复旧改动前先用 dry-run 预览影响再确认；运行低 Token 降智检测（明确提示会消耗少量额度并要求确认），查看掩码后的报告与原始 JSON 详情。
- **Gemini（Agy）页面** —— 当前 token/账户/server 状态，托管、发现与冲突账号；在隔离目录中运行官方 `agy login` 登录（实时输出，并在 CLI 要求授权码时提供输入框，不改变当前活跃登录）、把已有 token 文件或当前活跃登录导入为托管账号，以及切换、重命名或删除托管账号。Windows 原生环境下切换会同步 Windows Credential Manager 与磁盘 token 镜像，使桌面和 SSH 会话看到同一活跃登录；非活跃托管账号也可通过隔离 profile home 独立查询配额。
- **设置** —— 语言；额度提醒（GUI 打开期间页面内横幅提醒；可选开启浏览器通知并支持测试通知，不需要后台常驻进程）；软件更新检查与安装（校验 SHA-256；会替换二进制并需要重启，绝不自动重启）；`tu` 命令别名安装/卸载，带确认与 rc 文件备份（Windows 不支持）；生成 bash/zsh/fish/powershell 补全脚本（在可复制的面板中显示）；账号 JSON 导出（仅元数据，不含密钥）、用量 JSON 导出（与 `--json` 同结构）与导入（文件可能包含 API Key，界面会警告并确认，结果绝不回显密钥）；`doctor` 检查；环境与配置路径；主密码解锁；退出服务。
- **保留同样的安全约束** —— 删除与高风险操作在界面中确认，接口要求显式 `confirm`：删除账户/服务商、修改别名、安装更新、`codex eval` 探测与会话写入（会话写入先用 dry-run 预览再确认）。只读页面与 GET 接口不会创建配置或会话文件，也不会修改凭据（配额、更新检查与 doctor GET 会执行正常的联网检查/缓存）。写操作保留 CLI 的跨进程锁、原子写入、回滚以及进程/daemon 检查。
- **新手流程** —— 运行 `tu gui` 并打开打印的 URL；先看**概览**，用**导入**拉取检测到的本地登录，或在**账户**添加 Key/CLI 登录；在 **Codex** 与 **Gemini** 页面管理对应账号与会话；在**设置**里处理更新、语言、别名/补全、备份导入与诊断。
- **主密码** —— 加密存储处于锁定状态时，界面弹出解锁面板（`POST /session/unlock`）；密码只保留在服务进程内存中，不持久化，服务端模式也不会从终端 stdin 读取密码。
- **运行环境感知** —— Windows 原生二进制使用 Windows 用户目录与 Windows 凭据管理器；WSL/Linux 二进制使用 WSL/Linux 环境（不跨环境读写配置或文件）。界面顶部显示当前运行环境（悬停可看配置路径），「设置」页显示完整配置路径；WSL 的「导入」页可选择是否同时扫描 Windows 侧登录。

架构、HTTP API 与安全细节见 [`docs/gui.md`](docs/gui.md)。

### 首次启动与本地账号

配置文件不存在（或没有任何账户）时，`tu` 会先全量扫描本机 Coding Agent，
列出可导入的本地账号，默认全选，按回车确认；菜单支持编号、`a`/`n` 和关键字
筛选（`*` 清除筛选）。扫描完成后写入 `first_scan_done`，以后不再自动打扰。
`tu import` 可随时重跑，非交互环境请使用 `--dry-run` 或 `--json`。

本地账号只存来源指针，不复制密钥：

- OpenCode：v1 `auth.json`、v2 `opencode.db` / `opencode auth export`、
  `opencode.json` 自定义 provider；同一 provider 的多个账号都会列出，
  v2 可用时优先于旧 `auth.json`
- DSH：`$DSH_HOME/.credentials.yaml`，包括 `OPENCODE_GO_API_KEY`、
  DeepSeek 平台账号令牌等
- MiniMax Code：`~/.minimax/auth/prod/{cn,en}/mcode-public/auth.json`
- ZCode：`~/.zcode/v2/provider_config.json` 或旧 `~/.zcode/cli/config.json`
- Kimi Code：`~/.kimi-code/credentials/*.json`
- Antigravity：官方 `agy` CLI 登录（仅 CLI）

OpenCode 中重命名过的凭据标签优先作为账号名；通用默认标签（`API key`、
集成 id、自动编号的厂商名）会被忽略，回退到工具名（例如 OpenCode 里的
MiniMax 账号叫 `OpenCode`，未命名的 OpenCode Go 账号叫 `local`）；能读到
邮箱/用户名时优先用身份。导入后可 `tu rename` 改名。导入时如果同一服务商
已经有相同密钥的账号（例如手动 Key 与本地登录指向同一订阅账号），会复用并保留
已有账号而不新增重复行；同一本地账号的凭证引用轮换时原地更新原行；OpenCode
等原生登录服务商不自动写入 `default_account`。
路径会尊重 `CLAUDE_CONFIG_DIR`、`CODEX_HOME` 和 `XDG_DATA_HOME`；macOS 上
Claude Code 放在 Keychain 里的登录也会读取。
Windows 原生按 `%USERPROFILE%` 扫描；WSL 默认只扫 Linux 侧，首次会询问是否
同时扫描 Windows 侧并记住选择。

### 添加账户 / 服务商

菜单按计费模式分组：**Coding Plan**、**Token Plan（订阅套餐）**、**按量计费（余额）**；
组内按名称首字母排序，已配置的服务商会标注“已配置”。输入关键字可以忽略大小写
过滤；空行恢复完整列表。

- `tu import` 扫描本地 Coding Agent，并用多选列表导入。
- `tu add` 给已有服务商添加手工 API Key，或选择内置服务商一次创建服务商及其第一个
  账户。只有显式传 `--use-local` 才读取本地凭证（Antigravity 只能走 CLI）。
- `tu provider` 只读列出已配置服务商。
- `tu provider add` 创建或启用服务商，并扫描该服务商的本地/CLI 登录；非交互模式只
  创建/启用定义，账号用 `import` / `add` 添加。

```bash
# 交互式：选择已有服务商或内置服务商，然后手工输入 API Key
token-usage add

# 给已有服务商添加一个手工 Key
token-usage add claude
token-usage add opencode work

# 显式复用本地登录（Antigravity 只能走 CLI）
token-usage add opencode local --use-local
token-usage add antigravity

# 创建内置服务商并一步添加第一个账户
token-usage add deepseek main --key <api-key>

# 火山引擎 / 百炼：启用并扫描官方 CLI 登录
token-usage provider add volcengine
token-usage provider add bailian
```

`add` 默认不扫描本地，只有显式传 `--use-local` 才读本地凭证；需要批量本地账号
请用首次启动扫描或 `tu import`，需要创建/启用服务商并扫描其本地或 CLI 登录用
`tu provider add <id>`（非交互模式只创建定义）。Antigravity 是 CLI-only，用
`token-usage add antigravity` 即可。

### 查看 / 删除账户

```bash
# 按服务商分组列出账户（-> 标记默认配置账户；* 标记当前活跃的托管快照）
token-usage ls
token-usage ls opencode          # 只看某个服务商

# 删除账户；省略参数时交互选择，删除前预览影响并确认
token-usage rm opencode/work
token-usage rm --yes opencode/work   # 非交互确认

# Codex/agy 托管快照也可通过 rm/rename 或各自的子命令管理
# 自定义服务商的最后一个账户被删除时，服务商会一并移除
```

`token-usage` 只做查询，不会修改 opencode 自己的 `auth.json`。

### 服务商管理（较少使用）

```bash
token-usage provider             # 只读列出服务商（同 provider list）

# 交互式：创建/启用服务商并扫描其本地或 CLI 来源
# （Z.ai GLM、Kimi、MiniMax、DeepSeek、Moonshot、OpenRouter、SiliconFlow 等）
token-usage provider add

# 非交互式创建/启用（非 TTY 模式只创建定义）
token-usage provider add my-glm --query-type zai-glm \
  --base-url https://api.z.ai
token-usage provider add claude

# 按名称或交互选择启用 / 禁用 / 移除
token-usage provider disable claude
token-usage provider enable claude
token-usage provider remove my-glm   # 预览并确认；脚本加 --yes
token-usage provider default opencode/local  # 设置 -> 默认账户；省略目标可交互选择
```

`provider remove` 对自定义服务商会删除服务商及其存储的 Key，对内置预设只做禁用。
删除前会预览影响并确认；非交互环境必须显式加 `--yes`。

`export` 只导出账户元数据（服务商、账户名和掩码后的密钥后缀，不含密钥）。`import accounts.json` 读取包含 `provider`、`name`、`api_key` 的条目，因此导入文件可能包含 API Key，请妥善保管。两者在 GUI「设置」页也可使用（导入前有密钥文件警告，并逐条显示结果）：

```bash
token-usage export
token-usage import accounts.json
```

> 日常只需要 `import` / `add` / `rm` / `ls`，以及默认的配额视图。

### 配额

```bash
# 查看所有已配置账户的用量（交互终端自动秒出缓存快照并原位刷新）
token-usage

# 仅读取本地缓存快照（零网络请求）
token-usage --cached

# 单行极速状态输出（适用于终端提示符、tmux、Starship、编辑器状态栏）
token-usage statusline
token-usage statusline --format tmux --max 3 --refresh-bg

# 过滤：服务商、账户，或服务商/账户
token-usage volcengine
token-usage -n work
token-usage -n opencode/work

# JSON 输出（percent = 已用，remaining = 剩余；数值可能带小数）
token-usage --json
```

配额百分比保留服务商原始精度，最多显示两位小数（去掉末尾 0；正的剩余值四舍五入到 0.00% 时显示 `<0.01%`）。例如已用 99.6% 表示还剩 0.4%，表格与卡片中显示剩余 `0.4%`。JSON 的 `percent` 和 `remaining` 为数字，可能带小数（如 `99.6`、`0.4`）；原本的整数如 `35` 仍序列化为 `35`。只有真正耗尽的窗口——服务商显式返回 exhausted 状态或原始已用 ≥100%——才会归为「额度耗尽」：已用 99.5%（剩余 0.5%）不会进入耗尽分组，仍留在原分组。

人类可读表格按 **Coding Plan / Token Plan / 额度耗尽 / 按量计费** 分组，订阅分组内按服务商名称排序；
额度耗尽的订阅账号会整行置灰并从原分组移到订阅分组最下面的「额度耗尽」区域，
5H/周/月任一窗口耗尽时同一账号的其他窗口也一起置灰；显示恢复时间（多个耗尽窗口
取最晚恢复时间），并按恢复时间从近到远排序；按量计费仍在最下面。厂商列显示
完整名称（Kimi、MiniMax 等）。Coding Plan / Token Plan 显示 5H / 周 / 月剩余；
按量计费直接显示 **服务商 / 账户 / 余额**。账户名会做掩码：
首尾可见、中间隐藏（main、local、coding-plan 等通用标签除外；带后缀的数字账号也会掩码），邮箱地址不显示 `@` 及之后域名；按量计费账户单独
计数。进度条越满表示剩余越多，红色空条表示已用尽。表格会随终端宽度自适应：
优先截断过长的服务商/账户名，其次省略重置时间并缩短进度条，窄终端切换为紧凑卡片
视图；账户之间留空行方便区分；`NO_COLOR` 或非 TTY 输出不含 ANSI 样式，仍用不同
状态符号区分。

### Codex 多账号

裸 `token-usage codex` 仍然显示 Codex 配额；带子命令时管理 Codex 授权（GUI 的 **Codex** 页面覆盖同样的工作流：官方登录含设备码、导入为托管、状态/列表、切换/删除、会话维护与 eval）：

```bash
# 通过官方 codex login 登录（隔离 CODEX_HOME，不碰当前 auth.json）
token-usage codex login --name work

# 只读查看：当前活跃 auth、TU 托管快照、自动发现的 auth JSON
token-usage codex list

# 把已有 auth 文件（不限文件名/后缀）复制到 TU 托管存储；省略路径会列出发现到的
# auth 文件供选择。托管账号默认用邮箱 @ 前用户名命名
token-usage codex adopt ~/.codex/accounts/work.json --name work

# 切换当前 $CODEX_HOME/auth.json（省略名称进入选择器；会先检查运行进程并停止/恢复 daemon）
token-usage codex switch work

token-usage codex status
token-usage codex remove work        # 省略名称进入选择器；删除前确认，脚本加 --yes

# 对当前活跃登录做低 Token 降智检测（显式联网探测，会消耗少量额度；认证只读；脚本加 --yes）
token-usage codex eval --yes
token-usage codex eval --deep --json --yes
```

- `list/status`/`sessions status` 以及所有 `--dry-run` 命令只读，不访问网络，也不会创建 config 或修改 `~/.codex`。`codex eval` 是显式联网/消耗额度的例外：需要已登录的 ChatGPT OAuth 账号，发送少量极简 Responses API 探针（音频输入能力、模型/引擎路由、6 道短能力题；`--deep` 追加持久化模式兼容性与始终运行的 Luna 对照），只读 token 绝不刷新、改写或打印，输出社区经验性的多视角快照与原始证据/token 用量，不是 OpenAI 官方结论。发现会在 `$CODEX_HOME`（默认 `~/.codex`）下递归扫描，并在配置了 `providers.codex.auth_dirs` 的目录中递归扫描；按 JSON 内容识别 `tokens.access_token`，不依赖扩展名，跳过符号链接和明显的数据目录，并按 `account_id`/邮箱去重。
- TU 绝不调用 OAuth 刷新接口，也不解析后重写 auth JSON；账号快照按原始字节以 0600 存放在 `~/.config/token-usage/codex/accounts/`。
- `switch` 会先保存当前活跃 auth 的最新字节，拒绝在 Codex 进程运行时切换，调用官方 `codex app-server daemon stop/start` 处理 daemon，并原子替换 `$CODEX_HOME/auth.json`。交互选择器会在每个托管账号名后显示剩余额度百分比；指定名称切换也会打印目标账号的额度摘要（额度查询复用现有账号缓存，快照无法查询时显示不可用）。`list` 和 `status` 仍然只读且不联网。
- Codex 配额查询使用独立缓存，按账号串行并带冷却；JWT 本地过期预检、401/403/429 不重试，`--refresh` 也不会突破每账号最小请求间隔。GUI 还会按需读取重置卡详情（复用同一把锁、请求间隔与冷却，并对详情做短时缓存）；卡片显示数量与最近到期时间，绝不消耗重置卡。提醒仅在 GUI 页面打开期间生效。

#### 跨账号会话共享

Codex 0.177.4 会在 rollout 元数据中写入 `account_scoped`、`creator_user_id`、`creator_account_id`，并在 `state_5.sqlite` 同步 creator 列。TU 可以显式解除这些隔离，让切换账号后仍能看到会话：

```bash
# 只读审计：隔离/已解除数量、creator 字段、旧脚本改动、分页投影风险、
# daemon/进程状态、SQLite 行数、cli_resume_account_check、TU 备份与旧脚本备份
token-usage codex sessions status

# 预览或执行解除隔离（默认全部会话，也可指定 SESSION_ID）
token-usage codex unscope --dry-run
token-usage codex unscope --all --yes

# 从 TU 版本化备份恢复（全部、指定会话或指定备份 ID）
token-usage codex restore --dry-run
token-usage codex restore --all --yes
token-usage codex restore --backup <backup-id> --yes

# 安全修复旧 codex-account 脚本改动过的 rollout 文件
token-usage codex sessions repair --dry-run
token-usage codex sessions repair --yes
```

- 这只是客户端本地过滤，不是服务端授权：解除隔离后跨账号会话内容会发送到当前账号 API，交互确认会显示该隐私警告。`switch`、`list`、`status`、`login` 和裸 `tu codex` 都不会自动修改会话文件。
- 修改需要显式确认；非交互环境必须加 `--yes`，`--dry-run` 不写任何文件；写入前会停止官方 daemon，检测到运行中的 Codex 进程时拒绝执行。TU 还会获取自身存储锁、官方 `.tmp/rollout-maintenance.lock` 以及每个 thread 的非阻塞 `thread-writer-locks/<thread_id>.lock`。
- `unscope` 移除 JSONL 首行的三个字段，并在事务中清理 `state_5.sqlite` 对应 creator 列；只替换首行，其余字节流式原样复制，并通过尾部空格保持首行字节长度完全不变，从而不破坏 `thread_history_1.sqlite` 的偏移。TU 绝不修改 `thread_history_1.sqlite` 本身。若 `cli_resume_account_check` 开启，creator 字段与 SQLite 列都会完整清理。
- 完整的 SQLite 清理/恢复依赖 `PATH` 中的 `sqlite3` CLI（不引入 CGO 或嵌入式 SQLite 依赖）。若存在 `state_5.sqlite` 但 `sqlite3` 不可用或事务失败，TU 会在写入前拒绝，不做半套修改；执行中失败会回滚文件与 SQLite。
- 备份只保存恢复所需的首行原始字节（base64）、同样以 base64 保存的 SQLite creator 旧值、哈希元数据与追加式 journal，存放在 `~/.config/token-usage/codex/session-backups/`（0700/0600）。不会输出完整对话、邮箱或令牌；备份需由用户手动清理旧 manifest；标记为 `recovery_failed` 的 manifest 需人工检查/移除后才能继续会话写入。`restore` 只信任 TU 自己的版本化完整性校验备份，当前首行与 TU 写入后的预期哈希不一致（官方 revert/fork/migrate/压缩改动）时跳过并报告冲突，路径迁移时按 thread ID 查找。
- `.jsonl.zst` 与 `archived_sessions` 会话会被检测并明确标记为暂不支持，不会静默声称已处理。旧的 `~/.codex/accounts/unscope-backup.jsonl` 只做只读检测，绝不直接信任或恢复；`sessions repair` 修复旧脚本改动过的文件时会保持当前首行字节长度不变，避免缩短首行破坏历史偏移。

### agy（Gemini / Antigravity）多账号

裸 `token-usage agy` 等同于 `token-usage antigravity` 配额过滤；带子命令时管理
Antigravity CLI（`agy`）的 token 快照（GUI 的 **Gemini** 页面覆盖登录、列表/状态、导入为托管、切换、重命名与删除）：

```bash
# 在隔离临时 HOME 中运行官方 agy login（不改当前活跃 token 文件/凭据管理器；名称可选）
token-usage agy login --name work

# 只读查看：当前活跃 token、TU 托管快照、agy accounts 目录中的备份
token-usage agy list

# 把已有 token 文件复制到 TU 托管存储（省略路径可从发现的 token 文件或当前活跃 token 选择）
token-usage agy adopt ~/.gemini/antigravity-cli/accounts/work.json --name work

# 切换当前 agy 登录（省略名称进入选择器；先保存当前活跃 token；运行中的共享 agy server 会停止并重启）
token-usage agy switch work

token-usage agy status
token-usage agy remove work          # 省略名称进入选择器；删除前确认，脚本加 --yes
```

- `agy login` 在隔离临时 HOME 中运行未修改的官方 `agy login`，把生成的 token 文件保存为托管快照，不修改当前活跃 agy 登录（磁盘文件、共享 server 与 Windows Credential Manager 都不会动）；之后用 `agy switch` 切换。命令会实时输出官方 CLI 的内容以便打开登录链接；当官方 CLI 要求输入授权码时（SSH 或无图形浏览器环境会自动回退到授权码方式），在终端粘贴授权码或完整回调 URL（或在 GUI 输入框中提交）。省略 `--name` 时默认用邮箱 `@` 前部分命名。
- WSL/Linux 上活跃 token 槽位跟随 `agy` 的会话标记：存在
  `antigravity-oauth-token-unified-session` 标记或 unified token 文件时使用
  `antigravity-oauth-token-unified`，否则使用旧的 `antigravity-oauth-token`。
  读取、status/list、adopt、切换保存当前快照与切换后校验都复用这一个解析路径
  （unified 模式不会回退到过期的旧文件）；切换会同时更新 unified、旧镜像和
  `antigravity-oauth-token-unified-session` 标记。Windows 原生环境下
  `list/status/adopt/switch/remove` 均可用，读写 Windows Credential Manager
  （`gemini:antigravity-unified` 与 `gemini:antigravity`）并同步更新磁盘镜像
  `antigravity-oauth-token`（失败时一并回滚）；在 Windows SSH 会话中（检测到
  `SSH_CONNECTION`、`SSH_CLIENT` 或 `SSH_TTY`）会像 `agy` 一样读取磁盘 token
  文件，切换（包括切换到已激活账号）也会同步更新 Credential Manager，使桌面
  与 SSH 会话看到同一活跃登录。Windows 上非活跃托管账号的独立配额查询通过隔离
  profile home 的文件式 token 模式运行官方 CLI，不会读写 Credential Manager。
  Windows 与 WSL 各自维护独立的登录态、托管存储和进程检查，两边分别登录并切换
  多账号时互不影响。
- `list/status` 只读且不访问网络；`DiscoverAccounts` 只读扫描
  `~/.gemini/antigravity-cli/accounts/`，按邮箱去重并提示 refresh token 链冲突。
- `agy switch` 的交互选择器会显示每个托管账号的剩余额度百分比，指定名称切换也会打印目标账号的额度摘要（复用现有账号级缓存；官方 CLI 查询失败时显示不可用）。如果目标快照的 access token 已过期，`switch` 会打印警告并跳过缓存额度摘要，避免旧缓存掩盖过期登录；官方 CLI 提示重新登录时请重新运行 `agy login`。
- 托管快照按原始字节以 0600 存放在 `~/.config/token-usage/agy/accounts/`。查询使用
  每个账号独立的持久化隔离 HOME（`~/.config/token-usage/agy/homes/<id>/`），运行未修改的
  官方 `agy usage --json`，不直接调用 Google 内部接口；`agy` 在隔离 HOME 内自动刷新后的
  token 会同步回托管快照。
- 每个账号独立缓存 15 分钟；同一次查询中多个 agy 账号请求串行并带间隔，不在账号间
  做模型调用或自动轮换。切换前会先保存当前活跃 token，shared agy server 存在活跃
  turn 时拒绝切换；写入失败会回滚并尽量恢复 server 状态。
- 遵守官方条款：只查询你自己的账号；该功能不共享/池化账号，也不把 OAuth token
  提供给 agy 之外的第三方接口。官方条款/FAQ 可能变化，使用前请自行确认。

### 诊断

```bash
token-usage doctor
```

`doctor` 只读，不会创建 config 或会话文件。它在任何检查项失败时以非零码退出
（WARN 警告不影响退出码），可用于脚本与 CI。

### Shell 别名

```bash
token-usage alias install     # 安装 'tu' 别名
token-usage alias uninstall
token-usage completion zsh    # 输出补全脚本（bash|zsh|fish|powershell）
```

别名安装/卸载和补全脚本生成也在 GUI「设置」页的 CLI 集成卡片中（补全脚本可复制或下载）。

### 版本与更新

```bash
token-usage version
token-usage update --check    # 只检查并报告，不安装
token-usage update
```

`update` 只会在校验 release 的 `checksums.txt` 中 SHA-256 后安装原始二进制。
GUI「设置」页提供同样的检查与安装流程，带确认面板和重启提示（服务端不会自动重启）。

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
4. 系统 locale `LC_ALL` / `LC_MESSAGES` / `LANG`（zh* → zh，否则 en）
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
| `gui` | `web` |
| `token-usage` | `tu`（shell 别名） |

## 全局标志

| 标志 | 说明 |
|------|-------------|
| `-j, --json` | JSON 输出 |
| `-n, --account` | 指定账户 |
| `-o, --output` | 输出到文件 |
| `--no-color` | 关闭彩色输出 |
| `-c, --cached` | 直接展示本地缓存快照，不发起网络请求 |
| `--refresh` | 绕过短时配额缓存（也支持 `TOKEN_USAGE_REFRESH`） |
| `--lang` | 设置本次运行的显示语言（`en` 或 `zh`） |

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
    auth_path: ~/.codex/auth.json  # 当前活跃授权文件
    auth_dirs: []                  # 额外只读发现目录（可写 ~/... 路径）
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
        source: arkcli        # 使用官方 arkcli 登录态
        plan: coding          # coding | agent
custom:
  minimax:
    query_type: minimax       # zai-glm | kimi | minimax（Token Plan）| deepseek | openai-compatible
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
| `providers.*.enabled` | true | 启用/停用服务商 |
| `providers.*.endpoint` | - | 自定义 API 端点 |
| `providers.*.creds_path` | - | Claude 凭据文件覆盖路径 |
| `providers.*.auth_path` | - | Codex 活跃授权文件覆盖路径 |
| `providers.codex.auth_dirs` | - | Codex 额外只读发现目录（递归扫描其中的 auth JSON） |
| `providers.*.default_account` | - | 列表中用 `->` 标记的默认账户 |
| `providers.*.accounts.*.source` | manual | `manual`（凭据存储）、`local`（工具自身登录）、`arkcli`（官方 ark CLI profile）或 `cli`（官方 CLI 登录） |
| `providers.*.accounts.*.opencode_auth` | - | local 账户读取的 opencode auth.json 条目（`opencode-go`、`minimax-cn` 等） |
| `providers.*.accounts.*.plan` | - | 火山套餐（`coding` 或 `agent`） |
| `providers.*.accounts.*.profile` | - | 火山 `arkcli` profile |
| `providers.*.accounts.*.arkcli_home` | - | 独立 `arkcli` 登录使用的 HOME |
| `providers.*.accounts.*.local_tool` | - | 导入账号指针的本地工具 id（`opencode`、`dsh`、`mcode`、`zcode`、`kimi-code`、`claude`、`codex`） |
| `providers.*.accounts.*.local_ref` | - | `local_tool` 内的工具专属指针 |
| `providers.*.accounts.*.local_home` | - | 跨平台解析本地来源时使用的 HOME |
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
| `TOKEN_USAGE_KEYRING_DISABLED` | 禁用系统 keyring 探测，改用加密文件后端（适用于无 keyring 的环境） |
| `TOKEN_USAGE_REFRESH` | 任意非空值绕过短时配额缓存 |
| `TOKEN_USAGE_CODEX_BIN` | 覆盖 Codex CLI 二进制路径 |
| `TOKEN_USAGE_CODEX_CACHE_DIR` | 覆盖 Codex 配额缓存目录 |
| `TOKEN_USAGE_AGY_BIN` | 覆盖 Antigravity CLI（`agy`）二进制路径 |
| `TOKEN_USAGE_DEBUG` | 非空时把 Claude 原始 API 响应写入 `~/.config/token-usage/claude_debug.log`（含敏感信息，排查后请删除） |

本地工具发现还尊重 `CLAUDE_CONFIG_DIR`、`CODEX_HOME`、`XDG_DATA_HOME`、
`DSH_HOME`、`KIMI_CODE_HOME`、`KIMI_SHARE_DIR`、`MINIMAX_DATA_DIR`、
`ZCODE_DATA_BASE_DIR` 和 `OPENCODE_CONFIG`。

## 安全

- API 密钥存储在系统 keyring（Linux: Secret Service，macOS: Keychain，Windows: Credential Manager）
- 配置文件只保存密钥 ID 的最后 6 位（`sk-...XXXXXX`）；6 位及以下的短密钥不会写入配置
- keyring 不可用时回退到 AES-256-GCM 加密的 secrets 文件（`~/.config/token-usage/secrets.enc`）
- 未开启 `use_master_password` 时，加密文件回退使用固定密码 `token-usage-default`，只相当于防止随意查看的混淆；如需真正保护请开启 `use_master_password: true` 或设置 `TOKEN_USAGE_MASTER_PASSWORD`
- 第三方 CLI（`agy`、`bl`、`arkcli`、`opencode`、`codex`、`sqlite3`、`gh` 等）只会继承清洗后的环境变量，不传递 TU/服务商密钥
- 配置与密钥文件使用受限权限（0600）；Windows 与 Unix 上 secrets 文件访问均有跨进程锁

## 退出码

| 退出码 | 含义 |
|------|---------|
| 0 | 成功 |
| 1 | 错误（用法、认证、网络、配置、keyring，或 doctor 检查失败） |

## 许可证

MIT
