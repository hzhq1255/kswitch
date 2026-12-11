# `kubenav probe`

> 核对基准：2026-12-11 / `main@ec7cce4`

检查 API Server 是否可用。判定依据是 `/version` 能否返回合法版本；身份检查只作为附注列，不改变服务可用性结论。

## 语法

```sh
kubenav probe [NAME|ID] [--timeout DURATION]
kubenav probe --all [--timeout DURATION]
```

| 选项 | 默认 | 说明 |
| --- | --- | --- |
| `--all` | `false` | 探测全部受管条目，不能同时给名称 |
| `--timeout` | `5s` | 单次探测超时，必须大于 `0` 且不超过 `1m` |

选项必须写在位置参数之前（标准库 `flag` 语法）：`kubenav probe --timeout 8s dev`。`kubenav probe dev --timeout 8s` 会按参数错误处理。

## 行为

- **无参数**：探测当前实际生效的配置，可能是库外路径或多文件合并结果。
- **指定名称或 ID**：按受管规则读取并校验该条目，先核对文件与摘要，再核对单 context 和引用。
- **`--all`**：遍历全部受管条目，逐行输出结果。

探测过程不运行 kubeconfig 的 `exec` 或 `auth-provider`，不额外放宽 TLS 校验，也不跟随重定向。

### 服务状态

`/version` 返回合法版本即 `available`，这是唯一决定状态列的值。状态会写入条目的「上次探测」历史。

### 身份检查

通过 `SelfSubjectReview` 查询 API Server 识别到的身份，参考 `kubectl auth whoami`：

- 按 `v1` → `v1beta1` → `v1alpha1` 顺序尝试；
- 只有在端点返回 `404`、`405` 或 `410` 时，才在同一个探测超时内尝试下一版；
- 端点不存在时显示「身份检查接口不可用」，这不判失败；
- 身份检查返回 `401` 时整体判定为认证失败；
- 权限不足、响应异常等其他身份结果只作提示。

### 状态取值

| 英文值 | 中文界面 | 含义 |
| --- | --- | --- |
| `available` | 可用 | 服务可用 |
| `authentication failed` | 认证失败 | 凭据被拒绝（含身份检查 `401`） |
| `permission denied` | 权限不足 | 身份检查允许但版本接口受限 |
| `TLS error` | TLS 错误 | TLS 握手或证书校验失败 |
| `network unavailable` | 网络不可达 | 连接失败 |
| `timeout` | 超时 | 超出探测超时 |
| `invalid config` | 配置无效 | 受管 YAML 或 kubeconfig 无法解析 |
| `external authentication required` | 需要外部认证 | 配置依赖 `exec`/`auth-provider`，探测不执行 |
| `invalid service response` | 服务响应无效 | `/version` 返回无法解析的内容 |
| `unexpected service HTTP status` | 服务返回意外 HTTP 状态 | `/version` 返回非成功状态码 |

身份列另有 `identity unverified`、`identity review API unavailable`、`invalid identity review response`、`identity review server error` 和 `unexpected identity review HTTP status` 等提示值。

## 输出

只有一张表：名称、Kubernetes 版本、状态、身份检查和尝试链。交互终端下状态列使用 ANSI 颜色（可用为绿色，失败为红/黄）；管道输出和 `NO_COLOR` 下保持纯文本。人读表格不是稳定解析格式，脚本请读取 `ls --status` 的枚举值或改用 `current --get-*`。

## 退出码

| 情况 | 退出码 |
| --- | --- |
| 全部成功 | `0` |
| 单个目标失败 | `1` |
| `--all` 中任意一项失败 | `1`（提示 `one or more checks did not succeed`） |
| 被取消 | 任务取消的退出码 |

`--all` 的部分失败不会中断其余条目，表格仍会输出所有已探测行；不要用整体退出码判断某一行是否可用。

## 错误与边界

- 条目摘要不匹配或受管 YAML 被外部修改时拒绝探测，不采纳手改内容。
- 探测结果保存前复核条目 ID 和当前摘要，避免把旧凭据的结果写到刷新后的条目。
- 历史结果只说明上次探测时的服务状态，不能证明当前文件可用。

## 相关文档

- [架构设计：切换与状态](../../architecture.md#切换与状态)
- [`ns`](ns.md)
