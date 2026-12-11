# directory 复用 activation 命名空间类型 架构评审

- 评审范围：`main...HEAD`（`feature/review-me`，提交 `54bc157`）
- 评审时间：2026-12-11
- 结论：**阻断**

## 变更概览

| 项 | 内容 |
| --- | --- |
| 涉及包 | `internal/commands/directory`（新增）、`internal/commands/activation`（仅被 import） |
| 受影响入口 | 无。CLI / TUI / zsh / 库格式 / 备份 / 机器协议均未变化 |
| 新增文件 | `internal/commands/directory/bridge.go`（8 行） |
| 依赖或格式变化 | 新增命令包之间的生产代码依赖：`directory → activation` |

## 结论摘要

| 级别 | 数量 | 是否阻断 |
| --- | --- | --- |
| P0 | 1 | 是 |
| P1 | 1 | 是 |
| P2 | 1 | 否 |
| P3 | 1 | 否 |

一句话说明：新增文件让 `directory` 直接 import 另一个命令包 `activation`，被仓库自带的边界检查判为违规，且该函数没有任何调用方。修复 P0/P1 后（最简做法是删除该文件）才建议提交。

## 发现

### P0 命令包之间直接 import，穿透架构边界

- 位置：`internal/commands/directory/bridge.go:3`
- 事实：新文件 `import "github.com/hzhq1255/kubenav/internal/commands/activation"`，`go list` 显示 `internal/commands/directory` 的 Imports 中已出现 `internal/commands/activation`。
- 依据：
  - `docs/architecture.md#包职责与依赖`：`internal/commands`「按下表分组；不解析 shell 参数，不反向依赖终端」；`docs/architecture.md:69` 进一步写明探测「通过自己定义的生效配置读取接口复用 `activation`，两个包不直接互相 import」。
  - `AGENTS.md`「修改代码」：跨模块业务调用走 Go 接口，调用方只依赖所需能力。
  - `.agents/skills/architecture-review/scripts/check_boundaries.py` 显式规则：命令包之间不互相 import。
- 影响：
  - `directory` 是 `ls`/`show`/`edit` 的目录读模型，`activation` 是 `use`/`current`/`rm`/`ns` 的生效环境与全局锁用例。两者本应只在 `terminal` 组装层交汇，现在被编译期绑在一起，`directory` 的任何改动都可能牵动激活用例，反之亦然。
  - 该约束是仓库明确的可检查规则，本次已使 `check_boundaries.py` 从 0 违规变为 1 处违规（`ERROR internal/commands/directory -> internal/commands/activation`，退出码 1）。虽然 CI 未运行该脚本，但规则本身是长期约定，不能因为 CI 不拦就放行。
- 修复方向：删除 `bridge.go`。`terminal` 已经可以直接消费 `activation.NamespaceChange`（见 `internal/terminal/namespace_test.go:24`），不需要 `directory` 代转；若将来目录侧确实需要命名空间信息，应由 `directory` 返回自己的值类型（如 `Item.Namespace`），由 `terminal` 适配，或按 `probe` 的做法在调用方定义小接口。

### P1 新增能力没有调用方、没有测试，属于未接入的死代码

- 位置：`internal/commands/directory/bridge.go:5-8`
- 事实：
  - `grep -rn "NamespaceChangeForReview"` 在整个仓库只命中定义本身，无任何调用方。
  - 变更没有任何测试、CLI/TUI 接线、帮助或文档改动；`internal/commands/directory` 仍为 `[no test files]`。
  - 提交信息为 `feat(directory): reuse activation namespace change`，但实际没有产生任何可观察行为。
- 依据：`docs/coding-rules.md#变更完整性`——「一项变更从现有使用入口到真实副作用都要可用」；`AGENTS.md`「任务边界与修改原则」——不引入与当前目标无关的抽象。同时命中 SKILL 的「投机抽象」信号（为「以后可能复用」预置包装）。
- 影响：合并后仓库多一个无人使用的导出 API，后续读者难以判断它是待接入功能还是历史残留；它还把「目录查询需要返回激活结果」这一未经论证的假设固化进包边界。
- 修复方向：如果没有明确的调用场景，删除即可；如果确有场景，应作为完整变更提交——在具体入口接入、补测试，并在报告中说明为何需要跨用例复用该类型。

### P2 构造函数遗漏 `ID` 字段，复用类型时不完整

- 位置：`internal/commands/directory/bridge.go:6-7`
- 事实：`activation.NamespaceChange` 定义为 `Name, ID, Namespace string`（`internal/commands/activation/namespace.go:36-38`），而 `NamespaceChangeForReview` 只填 `Name` 和 `Namespace`，`ID` 恒为空。
- 依据：`docs/architecture.md#配置库与外部文件`——稳定 ID 是条目身份；`docs/coding-rules.md#Go 代码`——共享操作接受 ID 和值类型。
- 影响：该函数当前无人调用，所以暂无实际故障；一旦被用于展示或后续提交，消费方会拿到空 ID，而 `NamespaceChange` 的既有生产路径（`namespace.go:226`、`namespace.go:240`）总是带 `ID`，形成隐式的「有时有 ID、有时没有」契约。
- 修复方向：随 P0/P1 一起删除；若保留，签名必须包含 ID 或明确说明为何允许为空，并由测试固定该行为。

### P3 注释描述的复用方向与架构约定相反

- 位置：`internal/commands/directory/bridge.go:5`
- 事实：注释写「让目录查询直接复用激活用例的返回值类型」，即把「目录依赖激活」当作设计意图。
- 依据：`docs/architecture.md:69` 给出的复用方向是「调用方定义接口、两个包不直接 import」。
- 影响：注释会把错误方向固化为后续实现的依据；这是判断而非已验证的运行影响。
- 修复方向：删除该文件时一并消失；如保留，注释应说明调用方和边界理由。

## 已核对且通过

- 依赖方向：人工核对确认存在 1 处违规（P0）；`python3 .agents/skills/architecture-review/scripts/check_boundaries.py` 退出码 1。其余规则（`catalog`/`localfs` 纯标准库、业务包不依赖 `terminal`、`cmd` 只依赖 `terminal`）未被本次改动触碰。
- 职责归属：未新增业务规则，未把库写入放进命令包；问题在于把「类型搬运」放进了 `directory`。
- 用例复用：`terminal` 直接使用 `activation.NamespaceChange` 的既有路径未被破坏，`probe` 的接口隔离方式未被复制成 import。
- 写入与锁：本变更不涉及写入、事务或锁顺序。
- 兼容性：无 CLI、退出码、机器协议、SQLite/YAML、备份格式变化，旧库和旧备份不受影响。
- 入口完整性：无新增命令或选项，因此不涉及补全、帮助、README、zsh 协议；反过来说也没有任何入口接入该函数（P1）。
- 验证证据：`gofmt -l` 无输出；`go build ./...`、`go vet ./...`、`go test ./...` 均通过。构建与测试通过只能说明代码可编译、既有行为未回归，不能证明包边界正确。
- 工作区：`git status --short` 评审前为空，变更仅 1 个新增文件，未混入无关改动。

## 未验证与假设

- 未运行：`go test -race ./...`（本次无并发或共享用例改动，未追加）；`zsh -f tests/shell.zsh`（无 zsh 协议变化）。
- 未读到：不存在与本变更对应的工作项 `issue.md`/`plan.md`，因此无法核对「为什么需要目录侧复用该类型」的原始需求；上述 P1 判断基于「代码中无调用方」这一事实。
- 依赖的判断：`go build` 首次执行时 Go 工具链拉取了模块依赖到本副本内的临时 `GOPATH`（`GOPROXY` 未禁用），后续命令已在 `GOPROXY=off` 下复跑，结果一致。未触碰真实 `~/.kube`、`~/.config/kswitch`、`~/.ssh`。

## 提交建议

- **修复 P0、P1 后再提交。** 最小修复是删除 `internal/commands/directory/bridge.go`，删除后重新运行 `check_boundaries.py`（应回到 0 违规）与 `go build ./... && go vet ./... && go test ./...`。
- 若产品上确实需要把命名空间切换结果交给目录视图，请补充需求说明和调用方，改由 `terminal` 组装或在 `directory` 内定义自有值类型，不要恢复命令包之间的 import。
