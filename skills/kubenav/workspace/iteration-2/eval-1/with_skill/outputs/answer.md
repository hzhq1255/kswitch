# probe「状态列可用」但身份列两种不同提示，分别是什么意思

结论先说：这两条提示指向**两个不同的检查项**，一个是「不算失败的兼容性提示」，一个是「真的凭据问题」。

- 状态列（`available`）只看 `GET /version`：API server 应答了、版本调用成功了。
- 身份列是**附带信息**，靠 `SelfSubjectReview`（按 `v1 → v1beta1 → v1alpha1` 依次尝试，仅在 `404/405/410` 时降级）。

所以「状态列可用」并不覆盖身份列的表态，两者可以同时出现且不矛盾。

## 一、「接口不可用」（identity review API unavailable）

含义：这台终端连的集群**没有 `SelfSubjectReview` 这个接口**，常见于 1.27 及更早版本。

- 这是**信息性提示，不是失败**。服务仍然报告可用，`probe` 对该行返回成功（退出码 0）。
- 原因不是你的配置、凭据或网络，而是集群版本提供的 API 面里就没有这个能力。KubeNav 只在 404/405/410 时降级尝试旧版本，全部不存在才落到这条提示。

需要你做什么：**不需要任何操作**。不影响切换、`ns`、备份等任何功能。如果确实想知道当前身份，用 `kubectl auth whoami`（或对老集群用 `kubectl auth can-i --list`）另查即可。

## 二、「认证失败」（authentication failed / 身份返回 401）

含义：身份接口**被调用到了，但返回 401**——也就是这套凭据在这个 API server 上认证不通过。

这是**真的失败**：`probe` 判定该行失败（这是唯一让行失败的身份侧原因；另一类是服务本身不可用）。注意区分：

- 出现在**状态列**的 `authentication failed`：`GET /version` 就是 401，整个条目不可用。
- 出现在**身份列**的认证失败：`/version` 通了（可能允许匿名读版本），但带凭据的身份校验被拒。同样说明凭据不可用，别把它当成「跟接口不可用一样无所谓」。

需要你做什么（按顺序）：

1. **先确认这台终端到底在用哪个条目**。在报「认证失败」的终端里执行 `kubenav current` 和 `echo $KUBECONFIG`。之前跑过 `kubenav -e` 的 shell 会一直带着自己的 `KUBECONFIG`，它优先于全局默认——很容易出现「我在另一台机器上切过了，这台却还在旧条目/旧集群」。
2. **看凭据类型**：`kubenav show NAME|ID`，确认 user 用的是静态证书/token，还是 `exec` / `auth-provider`。
   - 如果是 `exec` / `auth-provider`：KubeNav 在 import、probe、backup、`ns` 中**从不执行**这些外部认证程序。这种情况下 probe 拿不到有效凭据，就会表现成 401。处理办法是在该 shell 里先用 `kubectl` 正常走一遍登录（例如 `kubectl get ns` 触发插件），或把这套凭据换成静态 token/证书后重新导入。
   - 如果是静态 token / 客户端证书：多半是**过期或被轮换**。核对有效期，拿到新凭据后用 `kubenav import --refresh FILE` 覆盖更新（refresh 保留 ID、路径和管理元数据，并清掉旧的 probe 结果）。
3. **横向对比**：`kubenav probe OTHER --timeout 5s` 试一个已知能用的条目。若它能通过，问题范围就锁定在这个条目的凭据上；若全都 401，更可能是这台机器的时间偏差、代理/中间设备改写了请求，或凭据整体被吊销。
4. 修好后重跑 `kubenav probe NAME` 确认身份列不再报认证失败。

## 为什么同一份库在两台终端显示不同

最可能是两台终端**绑定的不是同一个条目或同一个集群**（`KUBECONFIG` 覆盖 + 各自 `-e` 过的历史）。第一步永远是 `kubenav current` 对齐实际生效的 context/server/user，再谈凭据。

## 一个容易误读的点

`available` 只证明「API server 应答了、版本调用成功了」。RBAC 权限、能否读写工作负载、能否列 namespace，都不在 probe 的结论里。`ns` 在集群不可达或无权限时会回退到本地已知 namespace 并说明原因，这同样不是 probe 失败。

## 边界提醒

以上判断都基于 `probe` 的定义。若要在脚本里分支，不要解析 `probe` 的表格文本（人类表格的样式会变），按退出码判断（`0` 成功、`1` 错误、`2` 取消）。
