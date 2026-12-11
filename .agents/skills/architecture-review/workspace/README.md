# architecture-review 评测

## 迭代

| 迭代 | 对比 | 结果 |
| --- | --- | --- |
| `iteration-1` | 有技能 vs 无技能 | 100% (10/10) vs 100% (10/10) |

基线模型本身能发现明显的边界违规，因此通过率没有差异；技能的价值在于稳定的流程和证据：

- 先跑 `scripts/check_boundaries.py`，把“命令包互相 import”变成可复现的失败，而不是只靠阅读；
- 固定报告结构、P0/P1 定级与阻断门槛；
- 对干净改动不虚构违规，只给 P3。

## 用例

- `eval-0-boundary-violation`：`directory` 包新增对 `activation` 的 import，应判阻断。
- `eval-1-clean-test`：仅新增 `catalog` 的 `ValidID` 测试，应通过或只有 P2/P3。

## 产物

每个 `eval-*/<配置>/run-1/` 包含：

- `outputs/review.md`：该次评审报告；
- `outputs/change.diff`：被评审的改动；
- `grading.json`：逐条断言与证据。

`benchmark.json` / `benchmark.md` 是聚合结果，`review.html` 是可离线打开的评审页。

## 重跑

在仓库外的副本里创建 `main` 和 `feature/review-me` 两个分支：前者是基线，后者按用例加入改动。要求评审者只读，不修改代码；评分时同时看结论、阻断项和证据，而不是只看是否“发现问题”。
