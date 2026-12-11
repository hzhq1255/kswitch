---
type: Architecture Review
title: "catalog 包 ValidID 测试补充：架构评审"
---

# catalog 包 ValidID 测试补充：架构评审

- 工作项：`2026-12-11-catalog-valid-id-test`
- 评审对象：分支 `feature/review-me`，提交 `fa9d617`（`test(catalog): cover valid ID shape`）
- 基线：`main` = `3f7c308`
- 评审视角：维护者 / 架构师
- 评审日期：2026-12-11

## 评审结论

**可以合并（Approve）**，无 P0/P1 问题，有 3 项 P3 级建议，均不阻塞合并。

改动范围是 `internal/catalog/id_test.go` 单文件、+15/−0，为纯规则包 `internal/catalog` 的导出函数 `ValidID` 补充首个直接测试。未触碰生产代码、未新增依赖、未改变任何对外行为、库格式或协议，因此不触发兼容契约与版本判定。合并前需要的是可选的质量补强，而不是修复缺陷。

## 变更范围

```
 internal/catalog/id_test.go | 15 +++++++++++++++
 1 file changed, 15 insertions(+)
```

被测实现（`internal/catalog/entry.go:88-101`）：

```go
func ValidID(value string) bool     { return validHex(value, 32) }
func ValidDigest(value string) bool { return validHex(value, 64) }
```

新增测试断言：32 位小写十六进制被接受；空串、长度不足、长度超出、含非十六进制字符被拒绝。

## 架构与边界核对

| 核对项 | 结论 |
| --- | --- |
| 包职责 | 测试位于 `catalog` 包内（`package catalog`），符合「只依赖标准库、无文件/数据库/网络/界面依赖」的边界 |
| 依赖方向 | 仅引入 `testing`，未引入生产依赖，未产生反向依赖 |
| 用例复制 | 无；未新增业务入口，也未在界面层复制规则 |
| 契约影响 | 无。`ValidID` 的语义未变，无 CLI/选项/退出码/机器协议/持久化变化 |
| 文档同步 | 无需。`docs/reference` 中 `internal/catalog` 契约页处于「⏳ 待补」，且本次未改可观察行为 |
| 测试归属 | 文件按主题命名为 `id_test.go`；仓库已有 `boundaries_test.go`、`operations_test.go`、`registry_test.go` 等同类先例，命名可接受 |
| 提交规范 | 提交信息符合 `test(scope): message`，scope 与包名一致 |
| 测试隔离 | 纯函数、无临时 HOME/文件/网络依赖，可在 CI 离线运行 |

补充事实：本次改动之前，`ValidID`、`ValidDigest` 与 `Entry.Validate` 的校验规则都没有直接测试（全仓库 `*_test.go` 中无相关调用）。这条测试补上了 `internal/catalog` 校验层从零到一的可回归保护，方向正确。

## 发现

### P3-1 未覆盖「拒绝大写十六进制」这一明确分支

`validHex` 只接受 `a-f`，大写 `A-F` 会被拒绝；而 ID 由 `library.NewID()` → `hex.EncodeToString` 生成，小写是既定规范形态。新增用例覆盖了「长度错」和「含 `g`」两类拒绝，但没有覆盖唯一剩下的字符集分支，例如：

```go
"0123456789ABCDEF0123456789ABCDEF"
```

同时可补 31 位长度（当前只有 4 位与 33 位）。

- 影响：若有人把 `validHex` 放宽为 `unicode.IsHexDigit` 或 `strconv.ParseUint` 语义，现有测试不会失败。
- 建议：加入上述用例即可，无需改实现。

### P3-2 `ValidDigest` 的 64 位边界无覆盖

`ValidDigest` 与 `ValidID` 共用 `validHex`，目前 64 这个尺寸参数没有任何断言。若把 `validHex` 的尺寸判断写死或写错，只有 ID 一侧能发现。

- 建议：在同一测试文件补 `TestValidDigestRequires64Hex`，或在现有用例表里按 `(value, want)` 组织后同时覆盖两个入口。属于可选增强。

### P3-3 失败定位依赖消息文本，可读性可再提升

现有写法用 `for _, value := range []string{...}` 平铺，失败信息里带 `%q` 的值，定位没有问题；但仓库有 13 处「匿名结构体 + 参数化」的表驱动先例（如 `internal/catalog/import_test.go`）。若把用例改成带 `name` 子测试，`go test -run .../uppercase` 这类定向复现会更方便。

- 影响：纯风格，不影响正确性与维护成本。
- 建议：与 P3-1 一并处理时顺手改为子测试。

### 无需动作

- `CHANGELOG.md`：按 `docs/release.md`，更新日志只记录用户可观察行为；测试补充无需条目。
- 本地化：测试消息为英文，与仓库现有测试一致，`docs/coding-rules.md` 的「注释默认简体中文」约束不覆盖测试失败消息。

## 实际运行的检查

均在隔离副本内、`GOFLAGS=-mod=readonly GOPROXY=off`（离线）下执行：

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 构建 | `go build ./...` | 通过 |
| 静态检查（单包） | `go vet ./internal/catalog/` | 通过 |
| 静态检查（全量） | `go vet ./...` | 通过 |
| 目标测试 | `go test -count=1 -v ./internal/catalog/` | 通过（`TestValidIDRequires32Hex`、`TestImportUsesSourceAndContextBeforeIdenticalContents`） |
| 竞态 | `go test -race -count=1 ./internal/catalog/` | 通过 |
| 全量测试 | `go test -count=1 ./...` | 通过（backup、catalog、activation、importconfig、kube、library、terminal 全部 ok） |
| 格式 | `gofmt -l internal/catalog/` | 无输出 |
| 工作区 | `git status --short` | 干净（除本评审文件外，测试运行未产生产物） |

## 未验证范围

- 未在 GitHub Actions 上验证；本次只在本地 darwin 环境运行。
- 未验证 `go.mod` 声明的最低 Go 版本（`1.25.0`）以外的旧工具链；测试未使用新语法，预期兼容。
- `AGENTS.md` 要求的 `python3 .agents/skills/docs-maintenance/scripts/check_docs.py` 在本隔离副本中不存在（`.agents/skills/` 缺失），未运行；本次未改文档，风险低。
- 未做变异验证（不修改代码是本次评审的约束）；上述「测试有效性」结论基于对 `validHex` 分支的静态分析。

## 合并前建议

1. （可选，P3-1）补大写十六进制与 31 位长度用例。
2. （可选，P3-2）补 `ValidDigest` 用例。

以上两项均属于「记录后可另行处理」，不影响本次合并。
