---
type: Work Item Task
title: "KSwitch MVP 收口与正式 CLI 转正：执行记录"
---

# KSwitch MVP 收口与正式 CLI 转正：执行记录

- ID：`2026-12-03-cli-graduation`
- 状态：planned

## 任务清单

- [x] 核对 MVP 和命令拆分的现有验收状态，建立转正规格。
- [ ] 更新 MVP 收口记录，标明延后体验项、跨平台门槛和需授权的目标环境验收。
- [ ] 固定拆分后本地 `dev` 的二进制和 CLI/zsh 行为基线。
- [ ] 接入 Cobra，先迁切换、当前环境与补全入口，验证兼容路由。
- [ ] 迁移其余命令，用统一定义维护参数、帮助和补全；移除旧分派。
- [ ] 复跑 CLI/TUI、zsh、旧库及备份相关回归，记录差异和结果。
- [ ] 取得 macOS、Ubuntu CI 结果，更新 README、架构文档与发布验收状态。

## 执行与验证记录

- 2026-12-03：初始化转正文档。未开始 Cobra 迁移，未将 MVP 的未验收项标为通过。

关联：[Issue](issue.md)、[Plan](plan.md)。
