---
type: Work Item Task
title: "KSwitch 按子命令组织能力模块：执行记录"
---

# KSwitch 按子命令组织能力模块：执行记录

- ID：`2026-12-02-command-capabilities`
- 状态：completed

## 任务清单

- [x] 核对 kubectl `v0.35.6` 根命令、独立子命令、`config` 命令组及共享接口。
- [x] 记录 KSwitch 的命令边界、共享规则、迁移顺序和兼容验收标准。
- [x] 构建改造前的本地行为基线（含前一轮未提交重构）。
- [x] 建立命令注册表，迁移 `current`、`use`，复测独立二进制、TUI 与 zsh。
- [x] 迁移 `ls`、`show`、`edit`、`rm`，复测读取、编辑、确认及全局引用保护。
- [x] 迁移 `import`、`probe`，复测预览、按 ID 刷新和取消。
- [x] 迁移 `backup`、`restore`，复测 v1 归档及空库恢复。
- [x] 移除旧分派和 `workspace`，更新长期架构与仓库开发约定。
- [x] 执行全量检查并记录本机、基线兼容与未验证的平台。

## 执行与验证记录

- 将用例迁到 `internal/commands` 的 `activation`、`directory`、`importconfig`、`probe`、`transfer`。共享受管读取与校验放在 `internal/managed`；存储事务、归档和纯目录规则保持各自边界。`go list` 核实五个命令包没有直接依赖其他命令包或终端。
- 在 macOS arm64 / Go `1.27.1` 通过构建、`go vet ./...`、全量普通测试和竞态测试、`zsh -n kswitch.plugin.zsh`、`zsh -f tests/shell.zsh <binary>`、`git diff --check`。根路由回归覆盖子命令优先、帮助、退出码和机器输出不读取语言偏好。
- 在隔离 HOME 下用改造前后两个二进制打开同一个合成库，比较帮助、代表性成功/错误/取消调用的退出码和标准输出/错误；`-e`、`__complete` 和 `current --prompt` 输出一致。v1 备份双向恢复并比较了受管 YAML 的原字节。
- 未运行 Linux CI，未访问真实 kubeconfig、SSH 或内部集群。更早的 `mvp@33e59c6` 中断事务兼容证据见 [MVP 执行记录](../2026-11-26-kswitch/task.md)；本单未改事务格式或恢复实现，不重做该实验。

关联：[Issue](issue.md)、[Plan](plan.md)。
