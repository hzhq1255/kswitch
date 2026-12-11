# catalog ValidID 测试补充 架构评审

- 评审范围：`main...HEAD`（`feature/review-me`）
- 评审时间：2026-12-11
- 结论：通过

## 变更概览

| 项 | 内容 |
| --- | --- |
| 涉及包 | `internal/catalog` |
| 受影响入口 | 无；仅新增测试 |
| 新增文件 | `internal/catalog/id_test.go` |
| 依赖或格式变化 | 无 |

改动只有一个提交：`test(catalog): cover valid ID shape`，新增 `TestValidIDRequires32Hex`，验证 32 位小写十六进制 ID 的接受与拒绝。无生产代码、协议、持久化或入口变化。

## 结论摘要

| 级别 | 数量 | 是否阻断 |
| --- | --- | --- |
| P0 | 0 | 否 |
| P1 | 0 | 否 |
| P2 | 0 | 否 |
| P3 | 2 | 否 |

建议直接合并。以下两条仅为后续可选改进，不影响本次提交。

## 发现

### P3 测试未覆盖大写十六进制与 `ValidDigest`

- 位置：`internal/catalog/id_test.go:10`
- 事实：非法样例为 `""`、`"0123"`、超长、含 `g`，未包含大写十六进制（如 `0123456789ABCDEF0123456789ABCDEF`）。`ValidID` 与 `ValidDigest` 共用 `validHex`（`internal/catalog/entry.go:88-100`），当前实现只接受小写。
- 依据：`docs/coding-rules.md` 验证一节要求目录规则覆盖相关判定；未要求穷举字符集。
- 影响：测试名中的 “Hex” 比实现实际接受的字符集更宽。若将来有人把 `validHex` 放宽为 `unicode.Is(unicode.Hex_Digit)`，现有测试不会失败；当前没有调用方依赖大写 ID，因此不构成兼容或数据风险。
- 修复方向：如需固定“只接受小写”的契约，补一个大写反例；不必为 `ValidDigest` 复制一份测试，两者共用同一规则函数。

### P3 测试文件命名与实现文件不一致

- 位置：`internal/catalog/id_test.go:1`
- 事实：`ValidID` 定义在 `internal/catalog/entry.go`，测试单独放在 `id_test.go`。
- 依据：无文档硬性要求；同包 `import_test.go` 也是按主题而非实现文件命名，属于既有风格。
- 影响：仅为阅读时的定位成本，无功能影响。
- 修复方向：无需处理，或后续合并进按主题组织的测试文件。

## 已核对且通过

- 依赖方向：`check_boundaries.py` 通过（13 个包，依赖方向符合架构约束）。新增测试只 import `testing`，未引入任何依赖。
- 职责归属：测试位于 `catalog` 包内，直接验证该包的纯规则函数，符合 `docs/architecture.md#包职责与依赖` 对 `catalog` 的定位。
- 用例复用：无新增用例或入口，不涉及 CLI/TUI 一致性。
- 写入与锁：无写入路径变化，不涉及 `library` 事务与锁顺序。
- 兼容性：未改 CLI、退出码、zsh 协议、SQLite/YAML 或备份格式；无迁移需求。
- 入口完整性：仅测试变更，帮助、README、`skills/kubenav`、`docs/` 均无需同步。
- 验证证据：测试覆盖成功值与空串、过短、超长、非十六进制四类拒绝路径，断言包含输入值，失败信息可定位。属于 `docs/coding-rules.md#验证` 中“目录规则”的直接覆盖。
- 垃圾代码信号：无投机抽象、重复实现、静默兜底或隐式契约新增；测试只调用已导出的纯函数。

## 未验证与假设

- 未运行：跨平台 CI（macOS/Linux 矩阵）、`go test -race`。本次仅新增无并发、无 I/O 的纯函数测试，按 `docs/coding-rules.md#验证` 不需要 race。
- 未读到：无相关历史 issue/plan 约束本次补充测试的范围。
- 依赖的判断：“只接受小写十六进制”是当前实现的事实，文档未把它写成对外契约；因此按 P3 记录，不作为阻断。

## 提交建议

- 可提交。
