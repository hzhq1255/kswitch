# docs-maintenance 评测

## 迭代

| 迭代 | 对比 | 结果 |
| --- | --- | --- |
| `iteration-1` | 有技能 vs 无技能 | 100% (11/11) vs 90% (10/11)；基线漏掉 `check_docs.py` |
| `iteration-2` | 新技能 vs 迭代 1 技能 | 100% (13/13) vs 85.7%；新增「审计现有页面」清单后，能稳定发现选项顺序与取消路径错误 |

## 用例

- `eval-0-current-contract`：为 `kubenav current` 补契约页并登记索引。
- `eval-1-audit-drift`：审计现有契约页，修正被植入的漂移（`ns` 摘要错误分类、`probe --all` 退出码），并检查选项顺序和取消路径。

## 产物

每个 `eval-*/<配置>/run-1/` 包含：

- `outputs/changes.diff`：该次运行产生的文档改动；
- `grading.json`：逐条断言、通过情况与证据；
- `eval_metadata.json`：提示与断言定义。

`benchmark.json` / `benchmark.md` 是聚合结果，`review.html` 是可离线打开的评审页。

## 重跑

评测副本在仓库外创建，每个配置一份独立副本，避免相互污染。流程：

1. 复制仓库工作树，初始化 git，得到干净基线。
2. 按用例植入漂移（仅 `eval-1`）。
3. 并行运行两个配置，要求只在副本内读写。
4. 收集改动与结论，按 `eval_metadata.json` 评分，再用 skill-creator 的 `aggregate_benchmark.py` 和 `generate_review.py` 生成对比。

不要把真实 `~/.kube`、配置库或凭据带入评测副本。
