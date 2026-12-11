---
name: architecture-review
description: Strict maintainer/architect review of a KubeNav change before it is committed or merged. Use after implementing any feature, fix or refactor, and whenever asked to review a diff, branch, PR or working tree for architectural drift, layer violations, duplicated use cases, unstable write paths, compatibility breaks or garbage code. Also use when deciding whether a change is safe to merge, or when a change feels patchy and likely to rot. Produces a graded report with blocking P0/P1 findings.
---

# 架构评审

以维护者的标准判断一次改动会不会把项目带向不可控。目标不是挑毛病，而是在合并前证明：边界没被穿透、用例没有复制、写入可恢复、旧行为没被破坏。

## 什么时候必须做

- 功能、修复或重构完成，准备提交或创建 PR 之前。
- 用户要求评审某个 diff、分支、PR 或工作区。
- 改动跨包、改写入路径、改协议/格式，或自己感觉“先这样能跑”。

默认只读。除非用户明确要求修复，评审只产出报告，不改代码。

## 步骤

### 1. 固定评审范围

先确定基准，再看变更：

```sh
git status --short
git diff --stat <base>...HEAD      # 分支评审
git diff --stat                    # 工作区评审
git diff --name-only <base>...HEAD
```

记录：改了哪些包、哪些入口（CLI/TUI/zsh）、是否触及持久化格式、机器协议、写入顺序或依赖。范围不清就先问，不要凭文件名猜。

### 2. 先读规则，再看代码

必读：

- `docs/architecture.md`：包职责、命令归属、用例边界、兼容契约、已知差距。
- `docs/coding-rules.md`：接口、错误、写入、变更完整性、验证。
- `AGENTS.md`：项目级硬约束。

评审结论必须能指回这些文档的具体章节；指不回去的，按“个人偏好”处理，不能升级为阻断项。

### 3. 跑边界检查

```sh
python3 .agents/skills/architecture-review/scripts/check_boundaries.py
```

脚本用 `go list` 检查依赖方向：`catalog`/`localfs` 只依赖标准库，命令包不互相 import、不反向依赖 `terminal`，`library` 不被命令包绕过，`managed`/`kube` 不感知命令层。它只覆盖显式规则，不能替代人工判断。

### 4. 按视角逐项检查

| 视角 | 要回答的问题 | 典型违规 |
| --- | --- | --- |
| 依赖方向 | 调用是否只朝 `terminal → commands → 领域包` 单向流动 | 命令包 import 另一个命令包；业务包 import `terminal`；`catalog` 引入文件/网络依赖 |
| 职责归属 | 代码是否放在架构表指定的包；有没有为单个命令造新包 | 把目录规则塞进 `terminal`；把库写入放进命令包 |
| 用例复用 | CLI 与 TUI 是否走同一用例；是否复制了一套逻辑 | TUI 自己拼 `FlagSet`；两边各写一份校验 |
| 写入路径 | 是否经 `library` 事务；是否在锁内复核；锁顺序是否正确 | 直接写 `configs/*.yaml`；持库锁等网络；先写文件后校验 |
| 交互边界 | 预览、确认、提交是否分离；结构化数据是否替代 CLI 输出解析 | 截取 `ls` 文本当确认正文；确认后不复核摘要 |
| 兼容性 | CLI、退出码、机器协议、库/备份格式、旧值是否保留 | 改 `__complete` 顺序；删除旧中文状态值；无迁移改 schema |
| 完整性 | 受影响的入口、帮助、README、docs、skills 是否同步 | 只改 CLI 不改 TUI；新 flag 不进补全/帮助 |
| 验证证据 | 测试是否覆盖拒绝、取消、并发、旧数据 | 只测成功路径；用同版本自测代替旧样例 |

### 5. 识别“垃圾代码”信号

以下不是风格问题，是未来维护成本的来源。命中时要写清具体位置和后果：

- **投机抽象**：只有一个调用方的接口、为“以后可能”加的插件层、没有第二个实现的策略。
- **重复实现**：同一规则在两个入口各写一遍，或复制粘贴后只改一处。
- **静默兜底**：错误被吞掉、失败退化成空值、无法判断时继续写库。
- **职责渗漏**：终端层做业务决策，业务层拼用户文案，`catalog` 读文件。
- **状态不一致**：ID、摘要、目录记录、文件内容四者可能不同步，且没有复核。
- **隐式契约**：顺序、字段、路径靠约定维持，却没有测试或文档固定。
- **过度防御**：为不存在的边界加层层校验，或为假设性兼容引入分叉。
- **命名与语义漂移**：同一概念多个名字，或旧名字继续承载新语义。

### 6. 定级

| 级别 | 判定 | 处理 |
| --- | --- | --- |
| **P0 阻断** | 破坏架构边界、数据安全或兼容契约；可能丢数据、覆盖用户修改、绕过事务 | 必须修复后才能提交 |
| **P1 阻断** | 明确的职责错位、用例复制、入口缺失、错误分类错误；会持续产生债务 | 必须修复后才能提交 |
| **P2 建议** | 命名、注释、可读性、边界清晰的小重复 | 可记录后另行处理 |
| **P3 备注** | 观察、疑问、未来风险 | 不阻断 |

判定顺序：先问“会不会造成不可逆或难发现的问题”，再问“后来的人是否必须重写”。两者都没有，不要用 P0/P1 施压。

### 7. 写报告

写入 `.agents/specs/<工作项>/review.md`。没有工作项目录时，新建 `<YYYY-MM-DD>-<主题>/`，与既有 `issue.md`/`plan.md`/`task.md` 并列。模板见 `templates/review.md`。

报告要求：

- 每条发现写 `文件:行号`、事实、依据章节、影响、修复方向。
- 区分**事实**（代码如此）、**判断**（我认为会怎样）和**未验证**（没跑或没读）。
- 通过项也要写，说明查了什么，避免“没提就是没查”。
- 结论只有三种：`通过`（P0/P1 为 0）、`有条件通过`（仅 P2/P3）、`阻断`（存在 P0/P1）。
- 不虚构测试结果；没运行就写“未运行”。

## 反误报

架构评审最容易变成教条。下判断前：

- 先读实现和调用方，确认不是已有接口的合理实现。
- 检查是否命中 `architecture.md` 的「已知实现差距」；那是已知债务，不重复计为新问题。
- 单次使用且边界清晰的具体类型，不是“缺少抽象”。
- 已有测试覆盖的防御分支，不是“过度防御”。
- 行为变化若已按兼容契约验证并记录，不因“改得多”判为不兼容。
- 不确定时降级为 P3 并写清假设，不要用阻断项表达偏好。

## 与其他技能的分工

- 行为变化后的文档同步：`docs-maintenance`。
- KubeNav 命令用法与机器协议：`skills/kubenav`。
- 本技能不替代测试；验证要求见 `docs/coding-rules.md`。
