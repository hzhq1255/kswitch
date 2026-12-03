---
type: Work Item Plan
title: "KSwitch MVP 收口与正式 CLI 转正：方案"
---

# KSwitch MVP 收口与正式 CLI 转正：方案

- ID：`2026-12-03-cli-graduation`
- 状态：planned

## MVP 收口

以当前 [MVP 验收记录](../2026-11-26-kswitch/task.md)为准，区分本地核心流程验收和正式发布验收。结项前把已验证行为与剩余项逐一登记：导入向导文件补全、TUI 批量元数据转入后续体验改进；macOS/Ubuntu 离线 CI 纳入正式 CLI 发布门槛；真实 SSH、探测及迁移回滚保留为需授权的目标环境验收，不以模拟通过代替。受管 YAML 修复及路径解析缺口仍单列，不并入 Cobra 迁移。

## Cobra 接入边界

- 在 `internal/terminal` 组装 Cobra 根命令和各子命令；`cmd/kswitch/main.go` 仍是唯一启动文件。复用现有命令能力接口，不让用例、TUI 或存储依赖 Cobra。接入完成后移除被替代的手工分派和重复参数定义，不长期维护两套路由。
- 常规命令、参数、帮助与补全候选以同一份命令定义为准。保留中英文用户输出；帮助布局可调整，机器输出不得混入 Cobra 的提示、帮助或诊断。
- 保留裸 `kswitch`、`kswitch <名称>`、子命令优先、`-e`/`--env`，以及退出码 `0` 成功、`1` 失败、`2` 取消。兼容路由留在 CLI 边界，不改变切换规则。检查 Cobra/pflag 对参数顺序、重复 `--context` 和 `--` 的处理，现有合法调用不能失效。
- 保留 `__complete` 的 ID/名称对、`current --prompt` 的字段顺序与语言偏好旁路、`-e` 的路径输出及现有 zsh 包装协议。只有当前 shell 的包装函数执行 `export KUBECONFIG`；不把生成补全和父 shell 环境应用混为一件事。

## 实施与验收

1. 先构建拆分后的本地 `dev` 工作区作为对照，并记录已有未提交变更；不能只用旧 HEAD 代替该基线。
2. 先迁 `use`、`current` 和补全入口，验证裸调用、名称冲突、`-e`、成功/失败/取消和机器输出，再迁其余命令。用同一合成库比较迁移前后的代表性 stdout、stderr、退出码和文件状态。
3. 逐字节比对 shell 机器输出；用非交互输入、真实 zsh 和现有 TUI 集成测试验证两种入口仍共用业务接口。检查新增命令的 flags 能从定义体现在帮助和补全，不需维护第二份常规命令列表。
4. 在临时 HOME 下运行构建、`go vet ./...`、全量普通和竞态测试及 `tests/shell.zsh`。正式发布前在 macOS 和 Ubuntu CI 验证离线流程；现有 push 触发不含 `dev`，通过 PR 或经授权的手动触发取得结果。推送、合并和真实环境测试不在本工作项的默认授权范围。

关联：[Issue](issue.md)、[Task](task.md)。
