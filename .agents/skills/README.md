# 仓库开发技能

这些技能服务于 KubeNav 本身的开发流程，不面向 kubenav 的终端用户。

| 技能 | 用途 | 何时用 |
| --- | --- | --- |
| [architecture-review](architecture-review/SKILL.md) | 以维护者视角评审改动，按 P0/P1 阻断 | 功能、修复或重构完成后，提交/PR 前 |
| [docs-maintenance](docs-maintenance/SKILL.md) | 维护 `docs/` 的契约页与场景手册，校验索引和链接 | 行为变化后、补写文档、审计文档漂移 |

## 交付顺序

1. 实现并验证行为。
2. 按 `architecture-review` 评审；P0/P1 清零。
3. 按 `docs-maintenance` 同步 [`docs/reference`](../../docs/reference/README.md) 与 [`docs/guides`](../../docs/guides/README.md)。
4. 更新 `CHANGELOG.md` 的 `[Unreleased]`，再提交。

两个技能都默认只读或只改文档；修复代码需要单独授权。

## 评测

每个技能下的 `evals/evals.json` 保存回归提示，`workspace/` 归档每轮评测的产物、评分和评审页。修改技能后按 `workspace/README.md` 的方式重跑，避免说明与实际行为脱节。
