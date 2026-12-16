# Codex 阶段三交接：跨账号会话共享（临时交接文档）

> 这是临时交接文档。阶段三实现、验收并发布完成后，请删除本文件并提交清理。
>
> 给新窗口的启动指令：先完整阅读本文件，再检查当前仓库状态；只做阶段三，
> 不要回退已有阶段一/二功能；开发与测试不得读写真实 `~/.codex`，请使用临时
> `HOME`/`CODEX_HOME` 或匿名夹具；完成后删除本文件。

## 1. 基线状态

- 仓库：`/home/tjk/myProjects/tools/token-usage`
- 当前基线：`main` 在 `672f911`，最新发布 `v0.11.1`
- 阶段一/二已经实现并上线：
  - `tu codex login/list/status/adopt/switch/remove`（裸 `tu codex` 仍是配额过滤）
  - 按内容递归发现 auth JSON（`CODEX_HOME` + `auth_dirs`），托管快照为原始字节 0600
  - 官方 `codex login` 隔离登录、切换事务（锁/daemon/进程检查/回滚）
  - Codex 配额缓存、串行节流、冷却、JWT 过期预检
- **阶段三尚未实现**：跨账号会话共享（`unscope`/`restore`）。
- 不要调用 OAuth refresh；不要修改真实 `~/.codex`/`~/.local/bin/codex`/`codex-account`；
  不要复刻旧脚本的缺陷，只可只读参考它们的行为。

## 2. 用户现有工具与本机现状（只读参考）

- `~/.local/bin/codex-account` 是用户自己的 Python 切换/会话脚本：
  - 保存账号到 `~/.codex/accounts/*.json`，切换时替换 `~/.codex/auth.json`
  - `unscope` 扫描 `~/.codex/sessions/**/rollout-*.jsonl`，把首行
    `session_meta.payload.account_scoped` 从 `true` 改成显式 `false`
  - 把原始首行追加备份到 `~/.codex/accounts/unscope-backup.jsonl`
  - 跳过 `/proc/*/fd` 中打开的文件；`restore --all` 按路径还原
- `~/.local/bin/codex` 是 wrapper，每次启动 Codex 前执行
  `codex-account unscope --incremental --quiet`。
- 用户本机 `~/.codex` 现状（2026-12-16）：
  - 约 1084 个 `rollout-*.jsonl`；其中 93 个被旧脚本改成显式 `false`
  - 这 93 个文件首行比原始长 1 字节，导致 `thread_history_1.sqlite` 中
    `next_rollout_byte_offset` 和 332 条 turn 偏移全部偏 1
  - `state_5.sqlite` 约 150 行带 `creator_user_id/creator_account_id`
  - 旧备份 `unscope-backup.jsonl` 缺少版本、校验和、事务状态，且按路径恢复；
    恢复旧备份会把首行缩短 1 字节，可能触发
    `durable rollout shrank before projection`
- 因此**新实现不能直接沿用旧备份格式和恢复方式**；必须处理已有旧脚本改动
  文件的风险（审计/提示/安全修复），不能静默破坏偏移。

## 3. Codex 0.177.4 关键行为（已核对官方源码）

- 新线程写入 `account_scoped=true`，并用当前登录填 `creator_user_id`、
  `creator_account_id`。
- TUI resume picker 过滤逻辑（`thread-store/src/local_history_account.rs`）：
  - `!account_scoped` → 放行
  - 否则要求 `creator_user_id` 为空或等于当前用户，且
    `creator_account_id` 为空或等于当前账号
  - 不读 SQLite 的 creator 列
- 完整续聊检查（`app-server/src/request_processors/thread_resume_account.rs`）：
  - 受 feature `cli_resume_account_check` 控制（0.177.4 默认关闭，未来可能开启）
  - 只看 `creator_user_id`/`creator_account_id`，不看 `account_scoped`
- `state_5.sqlite` 的 creator 列使用 `COALESCE` 保留旧值；SQLite 中非空 creator
  优先于首行；要清 creator 必须同步更新 `state_5.sqlite`。
- `thread_history_1.sqlite` 无账号字段，但保存分页历史的字节偏移：
  - **不要改它的内容行**
  - **首行字节长度变化会破坏其偏移**（包括 `thread_history_1` 行和
    `thread_history_*` 中 turn 的 `rollout_byte_offset` / `rollout_end_byte_offset`）
- 官方跨进程锁：
  - `$CODEX_HOME/.tmp/rollout-maintenance.lock`
  - `$CODEX_HOME/thread-writer-locks/<thread_id>.lock`
- 官方写操作会重写/覆盖 rollout：
  - `thread/revert` 新建 rollout，复制/从 SQLite 补回 creator
  - `thread/fork` 按当前账号重建 creator 并置 `account_scoped=true`
  - `codex migrate-rollouts --apply` 规范化 legacy rollout 并重建投影
  - 压缩/归档会改为 `.jsonl.zst` 或移到 `archived_sessions`
- 官方限制是**客户端本地过滤**，不是服务端授权。跨账号继续会话会把原账号内容发给
  新账号 API，存在隐私与合规风险，必须显式确认、默认不自动执行。

参考源码/issue：
- https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/thread-store/src/local_history_account.rs
- https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/app-server/src/request_processors/thread_resume_account.rs
- https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/thread-store/src/local/thread_history_materialization.rs
- https://github.com/openai/codex/blob/rust-v0.177.4/codex-rs/app-server/README.md#local-history-by-account
- https://github.com/openai/codex/issues/50859
- https://github.com/openai/codex/issues/62465
- https://github.com/openai/codex/issues/67498

## 4. 阶段三目标与边界

- 用户目标：切换 Codex 账号后，仍能在 Codex 中看到并继续其他账号下的会话。
- 安全边界：
  - 只在用户显式执行 `tu codex unscope`/`restore` 或交互式确认时修改；
  - 裸 `tu`、`tu codex` 配额、`list/status/adopt/login` 不得自动改会话文件；
  - 修改前必须停掉所有 Codex 进程和官方 app-server daemon；
  - 不整份备份会话内容，只备份恢复所需首行与管理清单；
  - 不输出完整首行/对话内容/邮箱/令牌；错误与日志不得泄露。
- 现有 `tu codex switch` 已会停/启 daemon、拒绝运行中 Codex、保存活跃 auth；
  应复用其锁和检查，但阶段三会话操作需独立命令和事务，不要塞进 quota/list。

## 5. 推荐命令与 UX

在 `tu codex` 下增加子命令（命令路径/flag 必须同步补齐 en/zh i18n，`help_test` 会检查）：

- `tu codex sessions status`（或 `tu codex history status`，二选一并保持一致）
  - 只读：显示 `$CODEX_HOME`、会话总数、仍 scoped 数、已 unscope 数、带 creator
    字段数、paginated 投影风险数、运行中 Codex/daemon、`cli_resume_account_check`
    状态、TU 备份摘要、旧脚本改动/旧备份检测；支持全局 `--json`。
- `tu codex unscope [--dry-run] [--yes] [--all|SESSION_ID...]`
  - 默认先预览（dry-run 或交互确认；非交互必须 `--yes`）；
  - 交互确认文案必须提示“跨账号会话内容会发送到当前账号 API”；
  - 输出 changed/skipped/failed 数量与备份 ID；`--json` 走 stdout，进度走 stderr。
- `tu codex restore [--dry-run] [--yes] [--all|SESSION_ID...|--backup ID]`
  - 只从 TU 自己目录的版本化备份恢复；
  - 若当前首行不是 TU 写入后的预期值（官方 revert/fork/migrate/压缩改动过），
    默认跳过并报告冲突，不覆盖；
  - 恢复后字节长度与恢复前一致，不造成投影收缩。
- `tu codex upgrade-legacy` 或 `tu codex sessions repair`（可选但推荐）
  - 只读审计并给出安全修复方案，处理旧脚本改动过的 93 个文件：
    不要直接按旧路径 `restore --all` 缩短首行；优先恢复字段并保持当前文件
    字节长度不变（例如尾部补空格对齐），或明确迁移 SQLite 偏移；
    必须有 dry-run、显式确认、逐文件校验与备份。
- `tu codex switch` 默认不自动改会话；如需交互提示，必须仅 TTY 且明确确认，
  非交互/脚本不得隐式执行。不要安装或替换用户的 `codex` wrapper。

## 6. 写入算法（必须满足）

1. 取得 TU 全局锁 + 官方维护锁 `.tmp/rollout-maintenance.lock`；对每个 thread
   非阻塞获取 `thread-writer-locks/<thread_id>.lock`，失败则跳过。
2. 停止所有 Codex 进程与 daemon；存在前台进程默认拒绝，非 TTY 无 `--yes` 拒绝。
3. 枚举 `sessions/**/rollout-*.jsonl`（普通文件，跳过 symlink；不跟随目录链接）；
   `.jsonl.zst` / `archived_sessions` 先检测并明确标记暂不支持，不静默声称已处理。
4. 流式读取首行，校验 `type=session_meta`。修改前记录：
   - 文件大小、mtime、inode/内容哈希（替换前重新校验未变化，变化即中止）
   - 原始首行原始字节（base64 存入备份 manifest）与 SHA-256、长度
5. 完整模式同时清理：
   - JSONL 首行中的 `account_scoped`（或写 `false`，推荐直接移除该字段，读取默认 false）
   - `creator_user_id`、`creator_account_id`（JSONL 首行）
   - `state_5.sqlite` 中对应线程的 creator 列（事务内更新；**不要改**
     `thread_history_1.sqlite` 内容行）
   - 推荐“恢复原始首行字段形态”时用尾部空格补齐，使**修改后首行字节长度与
     原首行完全相等**（保持 `thread_history_*` 所有偏移不变）；必须用 0.177.4
     解析器验证尾部空格可接受，并保留原换行风格/权限/其余字节完全不变。
   - 不要整文件读入内存重序列化；只替换首行。
6. 写入顺序：先 fsync 备份与事务 manifest → 写同目录临时文件 + fsync + 原子替换
   + 目录 fsync（保留权限；保留 mtime/atime 可选）→ SQLite 事务 → 标记 committed；
   失败按阶段回滚；崩溃后下次依据阶段/哈希恢复或提示。
7. 若 `cli_resume_account_check` 开启，仅改 `account_scoped` 不够，必须完成
   creator 字段与 SQLite 清理；无法完成时拒绝/告警，不做半套。
8. 恢复：校验当前首行哈希等于 TU 修改后的预期值才写回原始首行；长度保持一致；
   若文件已不存在/路径迁移，按 thread ID 查找当前 rollout，无法确认则冲突跳过。

## 7. 备份与存储

- 放在 TU 自有目录（推荐 `~/.config/token-usage/codex/session-backups/`），0700/0600，
  不要放 `$CODEX_HOME` 旁边，避免被扫描或同步工具收集。
- 版本化 manifest + 追加式 JSONL journal 条目字段建议：
  schema_version、backup_id、thread_id、rollout_id、path、原始首行 base64、
  原始长度、SHA-256、修改后长度/哈希、CLI 版本、时间戳、阶段状态。
- 旧 `~/.codex/accounts/unscope-backup.jsonl` 只做只读导入/兼容检查，不直接信任。
- 清理保留上限或由用户显式清理；错误/日志/备份清单不得包含 token 或完整对话。

## 8. 代码位置与约定

- 新逻辑放 `internal/codex/`（如 `session.go` / `session_store.go` / `session_scan.go`），
  命令放 `internal/cmd/codex.go` 或拆分 `internal/cmd/codex_session.go`。
- 复用：
  - `internal/codex/manager.go`：进程/daemon 检查、锁、活跃/托管状态
  - `internal/codex/process_unix.go` / `process_windows.go`：运行进程检测
  - `internal/lockfile`：跨平台锁
  - `internal/fsutil`：原子写（需要时扩展目录 fsync）
- SQLite：仓库目前**没有 SQLite 依赖**。需评估：
  - 纯 Go 驱动（如 `modernc.org/sqlite`）会增加依赖与二进制体积；
  - 或仅当系统有 `sqlite3` CLI 时支持 SQLite 完整模式，否则明确提示/拒绝完整
    跨账号续聊；
  - 不要用 CGO `go-sqlite3`（跨平台交叉编译会坏）。
  选择写入本文件更新或提交说明。
- 配置保持 v3 兼容；若新增字段必须可选、`omitempty`、不改变默认空 HOME 行为。
- 命令与 flag 必须补齐 `internal/i18n/en.json`、`zh.json` 对应
  `cmd.codex.<path>.short/long` 与 `flag.<name>`，否则 `help_test` 失败。
- 不要破坏阶段一/二任何测试与 `tu codex --json` 空结果语义。

## 9. 测试与验收清单

所有测试使用 `t.TempDir()` 或 `/tmp/opencode` 隔离 HOME/CODEX_HOME，禁止真实用户数据。

单元/集成测试至少覆盖：
- 首行定点修改保持其余字节不变（Unicode 转义、大 `base_instructions`、CRLF、无换行结尾）
- 尾部空格补齐后首行长度完全不变、0.177.4 可解析、偏移表无需修改
- 幂等：已 unscope 且无 creator 的文件跳过；损坏 JSON/空文件/非 session_meta 跳过并报告
- 备份 manifest 校验和、崩溃阶段恢复、重复执行无副作用
- 恢复：当前文件被官方 revert/fork/migrate/压缩改动后默认跳过；TU 未改文件不被覆盖
- 运行中 Codex 进程/daemon 存在时拒绝；官方锁被占用时跳过；文件在读取后变化中止
- symlink 拒绝/跳过；`.jsonl.zst`/archived 明确提示不支持
- SQLite creator 清理事务与回滚；`thread_history_1.sqlite` 不被修改；旧脚本 93 文件
  审计/修复路径不缩短首行
- dry-run 不写任何文件；非 TTY 无 `--yes` 返回错误；确认提示包含跨账号隐私警告
- 输出/错误/日志/备份清单的 canary token 不泄露；中文/English help 完整
- 现有全部测试、`go test -race ./...`、`go vet ./...`、`golangci-lint run ./...`、
  Linux/macOS/Windows × amd64/arm64 交叉编译、本机 `scripts/ci-check.sh`（含 Windows
  WSL 测试）通过

## 10. 交付与清理

- 完成后更新 `README.md` / `README.zh-CN.md` 命令说明（如实说明依赖内部字段、
  默认显式确认、压缩/归档限制、隐私风险）。
- 按仓库惯例提交、打新版本 tag（例如 `v0.12.0`）、推送 `main` 和 tag，确认 GitHub
  Release/CI/CodeQL 全成功。
- **完成后删除本文件 `docs/codex-session-sharing.md`**，把删除一并提交（如已创建
  `docs/` 空目录一并消失），不要把这个临时交接文档留在正式版本里。
