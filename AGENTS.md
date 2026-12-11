# KubeNav 开发指南

适用于整个仓库。对外行为先看 [README](README.md)，修改前阅读[架构设计](docs/architecture.md)和[编码规则](docs/coding-rules.md)。`.agents/specs/` 保存工作项的需求、方案和验收记录；长期架构与编码约定维护在 `docs/`。

## 修改代码

- `cmd/kubenav` 只保留 `main.go`。`internal/terminal` 负责 CLI/TUI 适配、注册和组装；按命令职责组织 `internal/commands`，相关命令可同包。独立规则或有多个调用方的能力可单独成包，不要求对应子命令。
- CLI 和 TUI 复用同一用例；新交互用结构化数据，别借用 CLI 参数或输出。需要用户确认的操作先预览，确认后在锁内复核写入条件。
- 跨模块的业务调用走 Go 接口，调用方只依赖所需能力；具体实现不作为用例接口返回，预览和结果用值类型。
- 核心切换在 Go 内完成，不依赖 zsh 插件。shell 适配器只应用二进制返回的会话值，并提供补全和提示符。
- 活动库布局、受管 YAML、SQLite 和事务恢复由 `library` 管理；`backup` 负责版本化交换格式。保留稳定 ID、摘要检查和旧库、备份兼容性。
- 源码和测试注释默认用简体中文。检查用户文案的中英文；zsh 数据协议和持久化字段不翻译。
- `skills/kubenav/` 是面向编码代理的使用说明与评测，`skills/kubenav/workspace/` 归档脱敏后的评测产物；命令、选项、机器协议或安全边界变化时同步更新，避免文档与实现脱节。
- 在读取边界校验外部输入，预览、日志和错误不带凭据。导入和探测不执行 kubeconfig 中的外部认证程序。

## 文档

- `docs/` 分层维护：长期约束写在[架构设计](docs/architecture.md)和[编码规则](docs/coding-rules.md)；子命令与模块的行为契约在 `docs/reference/`；面向使用场景的步骤在 `docs/guides/`。入口见 [docs/README.md](docs/README.md)。
- 命令、选项、退出码、机器协议、副作用或包职责变化时，同步对应契约页和[规格契约索引](docs/reference/README.md)；用户工作流变化时增补场景手册。契约写已验证的行为，计划留在 `.agents/specs/`。
- 每页维护「核对基准」；不要复制架构规则表，链接过去避免两处漂移。交付前运行 `python3 .agents/skills/docs-maintenance/scripts/check_docs.py`。

## 架构评审

- 每次功能、修复或重构完成后、提交或创建 PR 前，按 [architecture-review](.agents/skills/architecture-review/SKILL.md) 做一次维护者视角评审，报告写入 `.agents/specs/<工作项>/review.md`。
- P0（边界穿透、数据安全、兼容破坏）和 P1（职责错位、用例复制、入口缺失）必须清零才能提交或合并；P2/P3 记录后可另行处理。
- 评审默认只读，依据是架构设计和编码规则，不以个人偏好阻断。修复需要单独授权。
- 依赖方向可先用 `python3 .agents/skills/architecture-review/scripts/check_boundaries.py` 检查，脚本通过不代表人工评审已完成。

## 版本与发布

- 版本遵循[语义化版本](docs/release.md)；不兼容变更按[兼容契约](docs/architecture.md#兼容契约)判定，不能只凭改动大小。
- 行为变化在 `CHANGELOG.md` 的 `[Unreleased]` 记录；发布时改为对应版本与日期。发布说明由工作流从该文件读取，缺失该版本段落会阻止发布。
- 发布前要求 `main` 的 CI 通过且工作区干净；标签只在 `main` 上以附注形式创建（`vX.Y.Z`），推送标签即触发构建与发布。
- 已发布的标签和 Release 不移动、不覆盖；需要修正时提升 `PATCH` 重新发布。
- 自动化只覆盖构建、打包、校验和与发布说明；版本号、更新日志和标签由维护者决定。

## 验证与交付

- 按[验证规则](docs/coding-rules.md#验证)运行相关检查，报告实际结果。用临时 HOME、测试库和模拟依赖，避免接入真实配置、已安装插件或内部环境。
- 按[变更完整性](docs/coding-rules.md#变更完整性)核对受影响的入口、共享逻辑、旧数据和失败路径。格式与协议改动按[兼容契约](docs/architecture.md#兼容契约)验证，不能用同版本自测代替。
- 如果变更涉及包职责或长期兼容规则，同步更新 `docs/`；如果对外用法改变，同步核对 README、命令帮助和受影响的 zsh 入口。
