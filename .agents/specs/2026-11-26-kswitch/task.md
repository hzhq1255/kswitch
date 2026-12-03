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
- [x] 在 `dev` 分离终端交互与应用操作，建立可独立调用的导入预览和提交接口。
- [x] 收敛 `cmd/kswitch` 为启动入口；将 CLI/TUI 与配置目录领域规则分别归入 `internal/terminal`、`internal/catalog`。
- [x] 在 `dev` 拆分导入与生效环境能力，用 Go 接口隔离调用方；统一受管校验，分离归档格式与活动库发布，CLI/TUI 各自呈现结构化预览。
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
- 2026-12-02：在 `dev` 将应用操作迁到 `internal/workspace`，TUI 直接调用结构化操作。运行 `go vet ./...`、`go test -race -count=1 -timeout 120s ./...`、`go build ./cmd/kswitch` 及 `tests/shell.zsh`，均通过。新增导入测试确认预览不写库、目录变化后拒绝整批提交。在临时 HOME 中用旧 `mvp` 二进制建库，对比新旧 CLI 的帮助、列表、详情、当前环境、补全和 `-e` 输出，并交叉恢复两版生成的备份，结果一致。

- 完成入口与领域分层后，重新验证了构建、全量测试、竞态和 zsh。`go list` 确认 `internal/catalog` 只依赖标准库，`CGO_ENABLED=0 go test ./internal/catalog` 通过。临时库中的新旧 CLI 输出对比和双向备份恢复通过。
- 转正重构在 macOS arm64 / Go `1.27.1` 上通过 `go vet ./...`、全量普通及竞态测试、构建和真实 zsh 测试。以 `mvp@33e59c6` 生成合成样本，核对旧库读取、`-e`、补全、提示符及 v1 备份双向恢复；旧进程留下的提交前、提交后文件事务分别由新版首次打开，验证回滚与重做。未连接真实集群。

## 实现差距与未验证项

- **总体判断**：本地 MVP 核心流程可用；完整方案仍有导入交互差距和跨平台验收项，因此保留 `implementing`。
- **导入交互**：zsh 在命令参数处提供文件补全，但 CLI/TUI 导入向导中的路径输入没有文件补全。CLI 可通过 `--group` 和 `--tags` 为整批提供预填值；TUI 目前需逐条填写，没有批量元数据步骤。
- **托管文件外部改写**：直接用 kubectl 改写托管 YAML 会使摘要不匹配；当前仍需设计用户可确认的恢复流程。
- **探测边界**：`probe` 不运行 kubeconfig 的 `exec` 或 `auth-provider`，会标为需要外部认证。旧 API 或网关不支持 `SelfSubjectReview` 时，结果可能为身份未验证。目标环境的 SSH、Kubernetes 和认证插件未实测，需另行授权。

## 下一步

MVP 收口及 Cobra 接入另见[正式 CLI 转正规格](../2026-12-03-cli-graduation/issue.md)。已有本地验证与尚未完成的验收仍分别记录，本条链接不代表结项。

优先补齐托管文件外部改写后的恢复路径，再完善导入交互。按 [Plan 的验收标准](plan.md#验收标准) 和 [README 的本地验证步骤](../../../README.md#本地验证) 复测，在获准发布后运行 macOS / Ubuntu CI。

关联：[Issue](issue.md)、[Plan](plan.md)。
