# Contributing

Thanks for considering a contribution! This project keeps things lean:
a single Go binary, few dependencies, and tests that run on every push.

English below · 中文说明见文末

## Getting Started

```bash
git clone https://github.com/emmmdty/token-usage.git
cd token-usage
go build ./cmd/token-usage
go test ./...
```

Go 1.26.6+ is required (see `go.mod`). Coding agents should start with
[`AGENTS.md`](AGENTS.md); internal design rationale lives in
[`docs/architecture.md`](docs/architecture.md).

## Before You Push

The pre-commit hook runs gofmt, go vet, golangci-lint (when installed) and
the test suite; `pre-push` runs `scripts/ci-check.sh` (race tests with a clean
PATH, cross-platform builds, and Windows tests under WSL). Install the pinned
linter once so local runs match CI exactly:

```bash
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
```

The exact command list and clean-home test requirements live in
[`AGENTS.md`](AGENTS.md#commands). Enable the hooks once per clone:

```bash
git config core.hooksPath .githooks
```

Under WSL `scripts/ci-check.sh` copies the tree to a Windows-local temp
directory and runs the Windows test suite through the Windows Go toolchain
(`TU_SKIP_WINDOWS=1` opts out; `TU_WINDOWS_GOPROXY` overrides the module proxy).
Bypass a hook once with `--no-verify` when you know why it is failing.

## Ground Rules

- **Keep dependencies minimal.** A new direct dependency needs a strong
  justification — this tool is meant to stay a small, auditable binary.
- **User-facing strings go through i18n.** Add keys to *both*
  `internal/i18n/en.json` and `internal/i18n/zh.json`.
- **No Node build for the GUI.** Web UI assets live in `internal/webui/assets`
  as plain HTML/CSS/JS embedded with `go:embed`; follow [`docs/gui.md`](docs/gui.md)
  for API/security changes and keep strings in both i18n catalogs.
- **GUI parity and safety.** New GUI actions must reuse their CLI helpers and
  safety rules (locks, atomic writes/rollbacks, dry-run/confirm, masked and
  sanitized output, never return keys/secrets). Document new endpoints,
  confirmation steps, and the CLI-to-GUI operation mapping in
  [`docs/gui.md`](docs/gui.md); tests must stub update/provider/alias
  operations instead of touching real accounts or files.
- **Tests accompany changes.** Bug fixes get a regression test; new
  providers/features get unit tests (see `internal/provider/*_test.go` for
  the fake-CLI / httptest patterns).
- **Avoid wall-clock boundary flakes.** Tests must not depend on two
  `time.Now()` calls staying within the same day/hour; Windows clock
  granularity amplifies this.
- **Commits follow Conventional Commits** (`feat:`, `fix:`, `docs:`,
  `test:`, `chore:`, `ci:`) — release notes are generated from them.
- **Never commit credentials or real provider output containing account
  identifiers.** Tests use fakes and fixtures only.

## Pull Requests

1. Fork / branch from `main`.
2. Keep the diff focused; one logical change per PR.
3. Fill in the PR template. CI must be green before review.
4. For behavior changes, update both READMEs (`README.md`,
   `README.zh-CN.md`). Keep agent rules in `AGENTS.md`, design rationale in
   `docs/architecture.md`, and user instructions in the READMEs; link instead
   of duplicating long sections.

---

# 贡献指南（中文）

- 环境要求：Go 1.26.6+；`go build ./cmd/token-usage && go test ./...` 应直接通过
- AI 代理先读 [`AGENTS.md`](AGENTS.md)；内部设计取舍见 [`docs/architecture.md`](docs/architecture.md)
- 提交前：运行 `./scripts/ci-check.sh`（与 CI 同一套检查）；分步命令见 [`AGENTS.md`](AGENTS.md#commands)；`pre-push` 会自动执行
- WSL 下脚本会额外把源码复制到 Windows 临时目录，用 Windows Go 跑测试（`TU_SKIP_WINDOWS=1` 可跳过，`TU_WINDOWS_GOPROXY` 可换代理）
- 本地 lint 需安装与 CI 相同的版本：`go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0`
- 测试不要依赖两次 `time.Now()` 之间不发生跨日/跨小时边界，Windows 时钟精度会放大这类 flaky
- 提交信息使用 Conventional Commits（`feat:` / `fix:` / `docs:` …），发布说明据此自动生成
- 面向用户的文案必须中英两份 i18n 文件同步添加
- 图形界面无需 Node 构建：资源位于 `internal/webui/assets`，为纯 HTML/CSS/JS，通过 `go:embed` 内嵌；API/安全改动参见 [`docs/gui.md`](docs/gui.md)
- 图形界面需与 CLI 能力对齐并复用 CLI 辅助函数与安全约束（锁、原子写入/回滚、dry-run 预览与确认、掩码与清洗、绝不返回密钥）；新增接口、确认步骤与 CLI→GUI 对照表同步更新 [`docs/gui.md`](docs/gui.md)；测试必须使用桩，不得触发真实配额、更新、别名或账号文件操作
- 保持依赖克制；新增直接依赖需要充分理由
- 严禁提交真实凭证或含账号信息的真实输出；测试一律使用 fake/fixture
- PR 保持单一逻辑变更，行为变化需同步更新两份 README
- 文档分层：`AGENTS.md` 放代理操作规则，`docs/architecture.md` 放内部设计取舍，README 放用户说明；避免跨文件重复长段落
