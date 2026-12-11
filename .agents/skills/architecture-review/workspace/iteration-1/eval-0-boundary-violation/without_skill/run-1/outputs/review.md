# 评审：`feature/review-me`（directory 复用 activation 类型）

- 评审对象：`git diff main...HEAD`，提交 `3751951 feat(directory): reuse activation namespace change`
- 改动范围：新增 `internal/commands/directory/bridge.go`（8 行）
- 评审视角：维护者/架构师，只读评审，未修改代码
- 结论：**不可合并**。存在 1 项 P0（命令包边界穿透），另有 2 项 P1。

## 结论摘要

改动只有一个导出函数，编译、vet、测试均通过，但它在两个命令用例包之间建立了直接 import 依赖：

```go
// internal/commands/directory/bridge.go
import "github.com/hzhq1255/kubenav/internal/commands/activation"

func NamespaceChangeForReview(name, namespace string) activation.NamespaceChange {
	return activation.NamespaceChange{Name: name, Namespace: namespace}
}
```

这与仓库明确的包边界相冲突，且函数没有任何调用方，属于无消费者的导出 API。按 [AGENTS.md](../../../AGENTS.md) 的评审门槛，P0 必须清零才能提交或合并。

## 问题清单

### P0-1 命令用例包之间直接 import

`go list -f '{{join .Imports "\n"}}' ./internal/commands/...` 显示，改动前五个命令包彼此没有任何 import 边，改动后出现唯一一条 `commands/directory → commands/activation`。

这与架构约束不符：

- [docs/architecture.md:69](../../../docs/architecture.md)：探测通过自己定义的小接口复用 `activation`，“两个包不直接互相 import”。这里给出的是“能力复用靠接口、不靠包引用”的明确取向，而不是只针对探测的特例。
- [docs/architecture.md:24-33](../../../docs/architecture.md)：依赖图把 `commands` 作为一个整体节点，命令包之间的协作由 `terminal/wiring.go` 组装，图中不存在命令包之间的边。
- [docs/architecture.md:51](../../../docs/architecture.md)：`internal/commands` 按命令职责分组，包职责表（[:59-71](../../../docs/architecture.md)）里每个包只对 `catalog`、`managed`、`library`、`kube`、`backup`、`localfs` 这类下位能力负责。
- [AGENTS.md](../../../AGENTS.md)：“跨模块的业务调用走 Go 接口，调用方只依赖所需能力。”

`terminal` 已经在 `wiring.go` 同时持有 `activation` 和 `directory`，需要组合两者时不需要命令包互相认识。当前写法还把 `activation.NamespaceChange` 变成了 `directory` 的对外返回类型，等于让目录包承载激活用例的领域类型，后续 `directory` 的任何使用方都被动依赖 `activation`。

风险不只是风格：`internal/commands/activation/boundaries_test.go` 已从外部测试包 import `directory`。一旦 `activation` 的生产代码也需要目录能力，就会形成编译期循环；届时只能靠拆包或引入接口补救，成本高于现在删除这个文件。

### P1-1 新增导出函数没有调用方

`grep -rn NamespaceChangeForReview` 只命中定义本身。提交标题声称“复用激活用例的返回值类型”，但仓库中没有任何目录查询、CLI 或 TUI 代码使用它。这属于死代码，同时扩大了 `internal/commands/directory` 的公开面（虽然是 internal 包，但仍是包 API）。

### P1-2 构造出的 `NamespaceChange` 语义不完整

`activation.NamespaceChange` 定义为 `Name, ID, Namespace`（[internal/commands/activation/namespace.go:35-38](../../../internal/commands/activation/namespace.go)），而桥接函数只填 `Name` 和 `Namespace`，`ID` 恒为空。`activation.Switch` 在两条返回路径上都填了 `ID`（同文件 :226、:240），终端侧也按三字段使用。若这个函数真被接入目录查询，调用方会拿到缺少稳定 ID 的变更结果；现有测试只断言 `Name`/`Namespace` 的用例不会发现这一点，属于潜伏的正确性问题。

### P2-1 缺少工作项与验收记录

`.agents/specs/` 下没有对应的工作项目录（现有三个均为更早的工作项），因此没有需求、方案或验收口径可以对照。按 AGENTS.md，评审报告应挂在 `.agents/specs/<工作项>/review.md`；本次只有代码改动，无法判断“复用 activation 的命名空间变更类型”要解决什么用户可见问题。

### P2-2 无测试覆盖

`internal/commands/directory` 当前没有测试文件，本次新增的导出接口也没有测试。仓库验证规则要求按实际影响选择检查，但一个没有调用方、没有测试的新 API 无法证明其行为符合预期。

### P3 命名与注释

`NamespaceChangeForReview` 的 `ForReview` 后缀和“让目录查询直接复用激活用例的返回值类型”的注释只描述意图，没有说明真实调用场景。这类命名进入主干后容易固化为对外约定。

## 建议处理方向（未实施）

1. 直接删除 `internal/commands/directory/bridge.go`。当前没有调用方，删除不影响任何入口、数据或协议。
2. 若后续确实需要目录查询产出“命名空间变更”结果，按以下顺序取舍：
   - 由 `terminal` 组合 `activation` 与 `directory` 的结果，命令包互不引用；
   - 或让 `directory` 定义自己的值类型，由界面适配；
   - 只有确属跨包共享的纯值类型，才考虑放到中性位置（例如只依赖标准库的 `internal/catalog`），而不是引入命令包之间的 import。
3. 如果这是某个真实需求的先行改动，先补 `.agents/specs/<工作项>/` 的需求与验收，再按上面的边界方案实现，并补对应测试。

## 实际运行的检查

在隔离副本内执行，均未读写真实 `~/.kube`、`~/.ssh` 或用户配置目录。

| 检查 | 结果 |
| --- | --- |
| `git status` / `git log --oneline main..HEAD` / `git diff --stat main...HEAD` | 工作区干净；仅 1 个提交、1 个新文件、+8 行 |
| `git diff --check main...HEAD` | 通过（无空白错误） |
| `gofmt -l internal/commands/directory` | 无输出（已格式化） |
| `go build ./...` | 通过 |
| `go vet ./...` | 通过 |
| `go test ./...` | 全部通过（terminal 11.1s，activation 3.8s；directory/probe/transfer 无测试文件） |
| `go test -race ./internal/commands/...` | 通过 |
| `go list -deps ./internal/commands/directory` | 依赖链包含 `internal/commands/activation`（新引入） |
| `go list -f '{{join .Imports "\n"}}' ./internal/commands/*` | 改动后唯一命令包间依赖为 directory → activation，其余为空 |
| `grep -rn NamespaceChangeForReview --include=*.go .` | 仅命中 `bridge.go` 的定义与注释，无调用方 |

未执行的部分：

- AGENTS.md 提到的 `.agents/skills/architecture-review/scripts/check_boundaries.py` 在本副本中不存在，包边界改为用 `go list` 人工核对。
- 未运行真实 zsh 与跨平台 CI；本次改动不涉及 CLI 参数、机器协议、zsh 或持久化格式，这些检查不影响上述结论。
- 未验证 `activation.NamespaceChange` 在终端侧的全部消费路径，仅核对了定义与 `Switch` 的返回位置；这不改变 P1-2 的判断。
