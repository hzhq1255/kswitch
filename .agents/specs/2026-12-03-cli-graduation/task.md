---
type: Work Item Task
title: "KSwitch MVP 收口与正式 CLI 转正：执行记录"
---

# KSwitch MVP 收口与正式 CLI 转正：执行记录

- ID：`2026-12-03-cli-graduation`
- 状态：completed

## 任务清单

- [x] 核对 MVP 和命令拆分的现有验收状态，建立转正规格。
- [x] 更新 MVP 收口记录，标明延后体验项、跨平台门槛和需授权的目标环境验收。
- [x] 固定拆分后本地 `dev@bf5a4be` 作为 CLI/zsh 行为基线，并在改造前构建对照二进制。
- [x] 接入 Cobra，先迁切换、当前环境与补全入口，验证兼容路由。
- [x] 迁移其余命令，用统一定义维护参数、帮助和补全；移除旧分派。
- [x] 复跑 CLI/TUI、zsh、旧库及备份相关回归，记录差异和结果。
- [x] 取得 macOS、Ubuntu CI 结果，更新 README、架构文档与发布验收状态。

## 执行与验证记录

- 2026-12-03：初始化转正文档。未开始 Cobra 迁移，未将 MVP 的未验收项标为通过。
- 2026-12-07：本地接入 Cobra `v1.10.2`。常规命令统一注册；帮助和 zsh 静态候选从命令定义读取。保留标准库参数语义、名称简写和旧版 `__complete` 协议，帮助布局有意改变。业务能力、TUI 和配置库格式未改。
- 在 macOS 临时 HOME 通过 `go mod tidy -diff`、`go mod verify`、`go vet ./...`、全量普通和竞态测试、构建及真实 zsh 测试。与 `bf5a4be` 做了 116 组中英文、普通/包装入口对照，除单独验证的新版帮助布局外，对照调用的 stdout、stderr、退出码及全局软链一致。另验证旧库可读、v1 备份双向恢复、重复 `--context`、单横杠长选项和 `--`。
- 本地验收复跑：macOS arm64 / Go `1.27.1` 下依赖整洁与校验、`go vet -mod=readonly ./...`、全量普通及竞态测试、构建、zsh 和 116 组基线对照均通过。另核对中英文帮助均包含补全元数据返回的命令和选项。GitHub Actions 未查询到 `dev` 的运行记录，当前改动仍未推送。
- 首次 CI（`42b0e5a`，run 47738894274）暴露 Linux 专有失败：CI runner 的 FPATH 含权限过宽的补全目录，`compinit` 审计后调用 `read -q` 交互确认，非交互 stdin 下中止。修复为 `compinit -D -i`（保留审计、忽略不安全项）；本地用注入 `0777` 补全目录且 `</dev/null` 的场景复现并验证。
- 发布验收通过：PR #1 的 run 47739460926（head `e1ffc1f`）整体 success，`ubuntu-latest` 与 `macos-latest` 两个 job 均 success；同内容的先行 run 47739392144 结果一致。验收对应提交 `42b0e5a`（Cobra 接入）与 `e1ffc1f`（仅 zsh 测试修复）。
- 遗留边界：真实 SSH、探测与迁移回滚仍需另行授权的目标环境验收；PR #1 尚未合并 `main`，正式发布决策未做。工作过程曾误用自动生成身份提交 `c58d615`，已 amend 为 `e1ffc1f` 并以 `--force-with-lease` 覆盖。

关联：[Issue](issue.md)、[Plan](plan.md)。
