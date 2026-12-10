---
type: Work Item Issue
title: "KSwitch 本地 kubeconfig 管理"
---

# KSwitch 本地 kubeconfig 管理

- ID：`2026-11-26-kswitch`
- 状态：completed（本地 MVP；发布验收转入[正式 CLI](../2026-12-03-cli-graduation/issue.md)）
- 环境：macOS、zsh、现有 `kswitch` 插件；实现仓库为 [hzhq1255/kswitch](https://github.com/hzhq1255/kswitch)。
- 需求记录日期：2026-11-26。
- 原始方案来自 `misc`；本目录是实现仓库中的维护入口。

## 事实、现象与影响

- 拿到 master 地址后，原工作流是经 SSH 读取 kubeconfig，保存为 `~/.kube/config-{name}`，再用 `kswitch` 和 fzf 搜索、切换。
- 配置积累后，失效项不易发现，文件名可能缺少业务语义，同一 API 地址也可能有多份配置。一份 kubeconfig 还可能包含多个 context。
- 初始化 kubeconfig 之间常有相同的 context、cluster 和 user 名。原始名称无法作为跨文件的唯一标识；API 地址相同也不能证明访问身份或 TLS 信任配置相同。
- 用户接受长期保留多份有用配置，不要求给数量设硬上限。希望管住重复导入、刷新产生的副本，以及无从判断去留的旧配置。

## 期望行为

用一个 `kswitch` 命令管理 context，首版提供 CLI 和 TUI。支持从本地文件或 SSH 导入，保存名称、分组、标签和描述；支持表格、详情、搜索、全局切换、当前 shell 切换、查看实际生效配置、按需探测和确认删除。现有 `kubectl`、Helm 和 zsh 切换习惯仍可使用。

支持整库备份和恢复。重装或换机时，可以一次带走已管理的 kubeconfig 及对应的 ID、名称、分组、标签、描述等信息，不必逐个重新导入或补录。

## 假设与待验证项

- 验收时核对原插件的命令、补全、软链和 fzf 行为是否得到保留，执行记录见 [Task](task.md)。
- 内部 SSH 路径、主机侧证书引用和认证插件的可用性因环境而异。实际兼容范围需要用测试样例和获准的目标环境验证。

关联：[Plan](plan.md)、[Task](task.md)。
