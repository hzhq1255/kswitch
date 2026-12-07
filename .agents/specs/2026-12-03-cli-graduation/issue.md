---
type: Work Item Issue
title: "KSwitch MVP 收口与正式 CLI 转正"
---

# KSwitch MVP 收口与正式 CLI 转正

- ID：`2026-12-03-cli-graduation`
- 状态：completed
- 前置工作：[MVP 验收记录](../2026-11-26-kswitch/task.md)、[命令能力拆分](../2026-12-02-command-capabilities/task.md)。

## 现状

MVP 核心流程已在 macOS 隔离环境通过验证，命令能力拆分已验收。MVP 已按本地范围收口；导入向导路径补全、TUI 批量元数据、macOS/Ubuntu CI、真实环境 SSH 与迁移回滚均按[移交记录](../2026-11-26-kswitch/task.md#收口与移交)处理，未标为已验收。

基线 CLI 由标准库 `flag` 和命令注册表分派，命令定义、帮助及 zsh 补全分别维护。正式 CLI 采用 Cobra 统一常规命令的注册、参数、帮助和补全定义，同时保留现有脚本及会话切换契约。

## 期望结果

- 明确 MVP 哪些项已验收、哪些转入后续工作，不把未执行的检查标为通过。
- Cobra 只接管 CLI 适配层。CLI 和 TUI 继续通过 Go 接口调用现有命令能力；不改业务分包、存储格式或归档协议。
- 用户仍可按原方式启动、切换和运行脚本。正式 CLI 在 macOS 和 Ubuntu 上通过离线验收；真实环境操作另行授权。

关联：[Plan](plan.md)、[Task](task.md)。
