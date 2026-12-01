---
type: Work Item Task
title: "KSwitch 本地 kubeconfig 管理：执行记录"
---

# KSwitch 本地 kubeconfig 管理：执行记录

- ID：`2026-11-26-kswitch`
- 状态：implementing

## 任务清单

- [x] 对齐管理粒度、存储分工、导入交互、CLI/TUI 范围及存量整理规则。
- [x] 在 `misc` 登记 Issue、Plan、Task 和索引，核对实现仓库入口。
- [x] 补充整库备份、恢复和换机迁移的范围与验收标准。
- [x] 核对现有 zsh 插件，从 `main` 创建本地 `mvp` 分支。
- [x] 将工作项迁入本仓库的 `.agents/specs/`，保留原 ID。
- [x] 用测试配置验证导入和元数据编辑、搜索、全局与当前 shell 切换、查看当前及确认删除。
- [x] 用离线样例验证旧配置批量导入、模拟 SSH 导入、探测和全屏 TUI。
- [x] 用隔离的源库和目标库验证备份恢复、并发快照一致性、损坏包拒绝和非空库保护。
- [ ] 补齐导入向导内的路径补全，以及 TUI 批量导入的统一分组和标签设置。
- [ ] 在 GitHub Actions 的 macOS 和 Ubuntu runner 上验证构建及离线测试。
- [ ] 经授权后在目标环境验证 SSH 导入与探测，并检查迁移及回滚。

## 执行与验证记录

- 方案阶段：工作项在 `misc` 建立；核对实现仓库默认分支为 `main`，方案补齐整库备份与恢复。
- `mvp` 从 `f6a467d` 建立。开发前，在隔离的 `HOME` 中验证了旧插件的全局切换和 `-e` 行为。
- 2026-12-01：在本仓库执行 `git status --short --branch` 和 `git log -6 --oneline`，确认迁入文档时 `mvp` 的代码基线为 `a49f045`。此前已提交本地管理 MVP（`98e174e`）、全屏 TUI（`5d8a46b`）和语言设置（`a49f045` 等）；仓库已有测试和 `.github/workflows/ci.yml`。
- 本次复核（2026-12-01，代码基线 `a49f045`）：在 macOS arm64 / Go `1.27.1` 下，设置 `GO111MODULE=on CGO_ENABLED=1 GOPROXY=off GOSUMDB=off`，执行 `go vet ./...`、`go test -v -count=1 -timeout 90s ./...`、`go test -race -count=1 -timeout 90s ./...` 和 `go build -o "$stage/kswitch" ./cmd/kswitch`，四个包均通过。覆盖配置合并、凭据与版本分开探测、认证与网络错误分类、事务回滚和进程中断恢复，以及含 `config.json` 的空库恢复。
- `zsh -n kswitch.plugin.zsh` 与 `zsh -f tests/shell.zsh "$stage/kswitch"` 通过。用临时 HOME、实际 fzf 和 tmux 伪终端另测裸 `kswitch` 搜索并设置全局默认，中文 TUI 读取同一库并打开详情。测试未访问真实 kubeconfig、SSH 配置或内部集群。
- `.github/workflows/ci.yml` 通过 `actionlint v1.7.11`。`git ls-remote` 和 `gh run list` 显示 GitHub 上没有 `mvp` 分支及对应运行记录。工作流静态检查通过，Linux 与远端 CI 尚未验收。

## 实现差距与未验证项

- **总体判断**：本地 MVP 核心流程可用；完整方案仍有导入交互差距和跨平台验收项，因此保留 `implementing`。
- **导入交互**：zsh 在命令参数处提供文件补全，但 CLI/TUI 导入向导中的路径输入没有文件补全。CLI 可通过 `--group` 和 `--tags` 为整批提供预填值；TUI 目前需逐条填写，没有批量元数据步骤。
- **探测边界**：`probe` 不运行 kubeconfig 的 `exec` 或 `auth-provider`，会标为需要外部认证。旧 API 或网关不支持 `SelfSubjectReview` 时，结果可能为身份未验证。目标环境的 SSH、Kubernetes 和认证插件未实测，需另行授权。

## 下一步

按 [Plan 的验收标准](plan.md#验收标准) 补齐导入交互；再按 [README 的本地验证步骤](../../../README.md#本地验证) 复测，在获准发布后运行 macOS / Ubuntu CI。

关联：[Issue](issue.md)、[Plan](plan.md)。
