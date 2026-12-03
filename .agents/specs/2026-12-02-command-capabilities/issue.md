---
type: Work Item Issue
title: "KSwitch 按子命令组织能力模块"
---

# KSwitch 按子命令组织能力模块

- ID：`2026-12-02-command-capabilities`
- 状态：completed
- 需求记录日期：2026-12-02。
- 前置工作：[KSwitch 本地 kubeconfig 管理](../2026-11-26-kswitch/issue.md)。

## 事实、现象与影响

- 当前 `internal/terminal/cli.go` 集中分派命令，部分命令的参数校验也在其中；CLI 和 TUI 通过 `workspace` 复用用例，但一个命令的入口、用例和输出仍分散在不同通用包。
- 现有接口已约束事务、归档和探测等调用，不等于命令职责已独立。增加或修改一个子命令时，调用方应能直接找到该命令的输入、流程、结果和验收。
- 参考 kubectl v0.35.6：[`get` 有独立命令包](https://github.com/kubernetes/kubectl/blob/v0.35.6/pkg/cmd/get/get.go)，[`config` 按职责注册相关子命令](https://github.com/kubernetes/kubectl/blob/v0.35.6/pkg/cmd/config/config.go)，[`use-context` 自有命令逻辑并使用共享配置访问接口](https://github.com/kubernetes/kubectl/blob/v0.35.6/pkg/cmd/config/use_context.go)。

## 期望行为

以子命令为组织线索，而非一条命令一个包。每条命令有明确归属；共享锁、读模型或同一操作边界的命令可同包。具有独立职责或多个真实调用方的能力可以单独成包，无需对应子命令。CLI 和 TUI 通过 Go 接口复用用例；根入口只负责组装、注册和兼容路由。

改造不改变现有命令、参数、退出码、CLI/TUI 行为、zsh 数据协议、库格式或 v1 备份。核心切换继续由 Go 实现；SQLite 与 YAML 的联合事务继续归 `library`。不为了目录形式引入 Cobra 或暴露公共 Go SDK。

关联：[Plan](plan.md)、[Task](task.md)。
