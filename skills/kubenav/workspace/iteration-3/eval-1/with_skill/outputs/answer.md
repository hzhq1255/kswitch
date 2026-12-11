# probe 里「状态可用 / 身份异常」两种提示的含义

先说结论：`probe` 的状态列回答的是「API Server 能不能用」（靠 `GET /version`），身份列只是附带信息（靠 `SelfSubjectReview`）。两列测的不是一回事，所以完全可能状态可用、身份列报警。

- **接口不可用** = 集群太老/禁用了身份回显接口，**不是故障，不用处理**。
- **认证失败** = 凭据被 API Server 拒绝（401），**这一行是真失败，需要你换/刷新凭据**。

---

## 状态列为「可用」意味着什么，以及为什么能和身份列不一致

`/version` 这个接口在多数集群上允许匿名访问（或至少不校验用户身份），所以只要网络通、TLS 握手成功、API Server 进程正常应答，状态列就是 `available`。它证明的只有这些：

- 地址和端口可达，没有被防火墙/代理挡住；
- 证书链能验证通过（否则会是 `TLS error`）；
- 服务端返回了合法的版本信息。

它**不证明**你带的 token/证书有效，也不证明你有任何 RBAC 权限。身份列才是拿你的凭据去问「我是谁」，所以两列出现分歧是正常的。

---

## 情况一：身份检查列显示「接口不可用」

对应英文输出 `identity review API unavailable`。

**含义**：集群上不存在 `SelfSubjectReview` 这个接口，或者当前身份没权限访问它。常见于 1.27 及更早的集群，以及部分托管集群/裁剪过的发行版。kubenav 会按 `v1 → v1beta1 → v1alpha1` 依次尝试，只有遇到 `404/405/410`（接口不存在/方法不支持/已移除）才降级；三个版本都没有，就显示这条提示。

**需要你做什么**：什么都不用做。

- 这是一条信息性提示，不是错误：状态列仍然是 `available`，`probe` 退出码是 `0`；
- 只有身份检查返回 `401` 才算失败，接口缺失不算；
- 如果你确实想知道当前身份，可以绕过 probe，自己问集群：
  - 较新集群：`kubectl auth whoami`
  - 老集群看不了「我是谁」，只能看能干什么：`kubectl auth can-i --list`

**唯一值得留意的场景**：如果这台机器上的集群其实是新版本（≥1.28），却仍然报接口不可用，那通常不是版本问题，而是 `system:basic-user` 之类的基础 ClusterRole 被收紧了——这是集群侧的权限设计，与本机 kubeconfig 无关，仍然不需要你改 kubenav 里的任何东西。

---

## 情况二：身份检查列显示「认证失败」

对应英文输出 `authentication failed`（`SelfSubjectReview` 返回 `401`）。

**含义**：网络、TLS、API Server 都正常（否则状态列先报错了），问题出在**你这份 kubeconfig 里带的凭据本身不被接受**。典型原因：

1. token 过期（云厂商托管集群的短期 token 最常见，一般 15 分钟到几小时）；
2. 客户端证书过期，或证书里的 CN/O 与集群的认证配置不匹配；
3. 该 entry 的用户是从别处拷来的、指向已删除或已轮换的 ServiceAccount/用户；
4. 原 kubeconfig 依赖 `exec` 或 `auth-provider` 插件动态取 token，而 **kubenav 在 import / probe / backup / namespace 列举时一律不执行这些外部程序**——于是请求带着空凭据或过期凭据发出去，得到 401。

**需要你做什么**：替换或刷新凭据，而不是改 kubenav 的库结构。

1. 先在集群侧重新登录，拿到新的 token 或证书（云 CLI 的 `get-credentials`、集群发的 kubeconfig、或重新签发证书）。
2. 回到本机刷新这个 entry，保持 ID、分组、标签不变：

   ```sh
   kubenav import --refresh <新的或原来的 kubeconfig 文件>
   ```

   `--refresh` 会保留 ID、路径和管理元数据，同时清掉旧的 probe 结果，正好对应「凭据换了、历史探测结论作废」。
3. 重新确认：

   ```sh
   kubenav probe <名称|ID>
   ```

   状态和身份都正常即完成；只有身份列变正常、状态仍可用，则说明凭据已生效。

补充几点判断口径：

- 这一行在脚本里是**真失败**：`probe` 对「服务不可用」或「身份返回 401」判定为失败，退出码非 `0`，CI/巡检应当据此告警，不能当成噪音忽略。
- 如果你的 kubeconfig 本来靠 `exec` 插件取 token，注意每次凭据过期后都要在**外部**先完成登录，再 `--refresh` 把新凭据固化进受管 YAML；不要手改 `~/.config/kswitch` 下的受管 YAML，改了会触发 digest mismatch，反而卡住 refresh、backup 和命名空间切换。
- 确认是凭据问题还是权限问题：401 是「我不认识你」（本情况），403/`permission denied` 是「认识你但不许你这么干」，后者属于 RBAC，不是换凭据能解决的。

---

## 两台终端为什么会不一样

同一台机器上不同终端可能生效不同的配置：全局默认走 `~/.kube/config` 符号链接，而之前执行过 `kubenav -e` 的终端会导出一个 `KUBECONFIG` 指向自己的会话配置，且它的优先级高于全局默认。所以「一个终端接口不可用、另一个认证失败」很正常——它们大概率连的不是同一个集群，或者用的是同一集群但不同身份的 entry。

对照办法：

```sh
kubenav current        # 实际生效的配置、server、user、namespace
echo $KUBECONFIG       # 是否被某个 shell 覆盖
```

如果确实想让某台终端回到全局默认，在那个终端里 `unset KUBECONFIG` 即可。

---

## 一句话对照

| 身份列提示 | 英文 | 含义 | 要做什么 |
| --- | --- | --- | --- |
| 接口不可用 | `identity review API unavailable` | 集群缺 `SelfSubjectReview`（1.27 及更早常见） | 不用处理，状态仍可用、退出码 0；想查身份用 `kubectl auth whoami` / `can-i --list` |
| 认证失败 | `authentication failed`（401） | 凭据被拒绝：token/证书过期，或依赖 exec 插件而 kubenav 不执行它 | 外部重新登录拿新凭据，再 `kubenav import --refresh`，然后重跑 `probe` |

注意 `probe` 的人类可读表格是展示用输出，样式可能变；脚本里请依赖退出码（`0` 成功 / `1` 错误 / `2` 取消），不要解析表格文字。
