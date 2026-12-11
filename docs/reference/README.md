# 规格契约索引

本目录记录 KubeNav 当前的对外行为边界。规则来源是[架构设计](../architecture.md)，实现细则见[编码规则](../coding-rules.md)。

## 子命令

| 命令 | 用例包 | 契约页 |
| --- | --- | --- |
| `backup` | `commands/transfer` | ⏳ 待补 |
| `current` | `commands/activation` | ⏳ 待补 |
| `edit` | `commands/directory` | ⏳ 待补 |
| `import` | `commands/importconfig` | ⏳ 待补 |
| `ls` | `commands/directory` | ⏳ 待补 |
| `ns` | `commands/activation` | ✅ [ns](cli/ns.md) |
| `probe` | `commands/probe` | ✅ [probe](cli/probe.md) |
| `restore` | `commands/transfer` | ⏳ 待补 |
| `rm` | `commands/activation` | ⏳ 待补 |
| `show` | `commands/directory` | ⏳ 待补 |
| `tui` | `internal/terminal` | ⏳ 待补 |
| `use`、裸 `kubenav <名称>` | `commands/activation` | ✅ [use](cli/use.md) |
| `help`、`__complete`、`__command_metadata` | `internal/terminal` | ⏳ 待补 |

## 模块

| 包 | 职责摘要 | 契约页 |
| --- | --- | --- |
| `cmd/kubenav` | 进程入口，只做参数传递和退出码 | ⏳ 待补 |
| `internal/terminal` | CLI/TUI 组装、参数、本地化、机器输出 | ⏳ 待补 |
| `internal/commands/activation` | 生效环境、全局/会话切换、删除、命名空间 | ⏳ 待补 |
| `internal/commands/directory` | 目录读模型、搜索、管理信息更新 | ⏳ 待补 |
| `internal/commands/importconfig` | 来源读取、转换、预览与提交 | ⏳ 待补 |
| `internal/commands/probe` | 探测编排、取消与历史保存 | ⏳ 待补 |
| `internal/commands/transfer` | 整库备份、校验与恢复 | ⏳ 待补 |
| `internal/catalog` | 条目、来源、搜索与冲突规则（纯目录） | ⏳ 待补 |
| `internal/library` | SQLite、私有 YAML、锁、摘要、事务恢复 | ✅ [library](modules/library.md) |
| `internal/managed` | 按 ID 读取并校验受管条目 | ⏳ 待补 |
| `internal/kube` | kubeconfig 解析、合并、引用校验、API 探测 | ⏳ 待补 |
| `internal/backup` | v1 归档格式与校验 | ⏳ 待补 |
| `internal/localfs` | 文件系统基础操作 | ⏳ 待补 |

## 补写一页

1. 先读实现和现有测试，确认行为，不要按帮助文字推断。
2. 复制同类页面的结构：语法、选项、行为、输出与退出码、副作用、错误与边界、兼容性、相关文档。
3. 只写稳定、可观察的部分。人读表格和措辞不作为脚本契约；机器协议要单独列出字段和顺序。
4. 在本页状态列改为 ✅，并在[文档入口](../README.md)的维护流程下运行链接与索引检查。
