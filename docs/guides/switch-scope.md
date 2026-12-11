# 切换作用域对照

> 核对基准：2026-12-11 / `main@ec7cce4`

KubeNav 有三个容易混淆的“切换”作用域。选错会让改动波及不该影响的终端或共享条目。

| 作用域 | 命令 | 改什么 | 影响谁 | 何时用 |
| --- | --- | --- | --- | --- |
| 全局默认 | `kubenav use NAME`、裸 `kubenav NAME` | `~/.kube/config` 软链 | 所有未设置 `KUBECONFIG` 的终端 | 换常用集群 |
| 当前会话 | `kubenav -e NAME`（需 zsh 包装） | 当前 shell 的 `KUBECONFIG` | 只有当前终端及其子进程 | 临时对比、并行操作 |
| 命名空间 | `kubenav ns NAMESPACE` | 受管条目 YAML 中的 `namespace` | 所有使用该条目的终端 | 整个条目确实要换命名空间 |

关键点：`ns` 写的是共享条目，不是会话状态。

## 场景一：换默认集群

```sh
kubenav use prod
kubenav current --get-config-name   # prod
```

新开的终端和没有自定义 `KUBECONFIG` 的终端都会使用它。

## 场景二：只在当前终端用另一个集群

```sh
kubenav -e staging
export KUBECONFIG=$(kubenav -e staging)
kubenav current --get-config-name   # staging
```

第二条命令的前提是已加载 `kubenav.plugin.zsh` 的包装函数；`kubenav -e` 本身只打印路径。没有包装函数时，`export` 这一步由你自己完成。

子进程无法反向修改父 shell，所以不要在 `$(...)` 里期望它自动生效。

## 场景三：只想让当前终端换命名空间

`kubenav ns team-a` **不能**做到这一点，它会把共享条目的命名空间改掉，其他终端也会跟着变。

正确做法是给该命名空间建一个独立条目，再只在当前会话切换：

```sh
# 准备一份 context 名与现有条目不同的 kubeconfig
kubenav import --name prod-team-a prod-team-a.yaml
export KUBECONFIG=$(kubenav -e prod-team-a)
kubenav current --get-namespace     # team-a
```

导入按受管 YAML 摘要去重，内容完全相同会以 `identical to` 跳过；复制条目时必须同时修改 context 名，否则不会产生新条目。

如果不想进库，也可以直接复制一份 kubeconfig 到临时路径，改好 `namespace` 后 `export KUBECONFIG=<临时路径>`。

## 验证

| 想确认 | 命令 |
| --- | --- |
| 全局默认是哪个条目 | `kubenav current --get-config-name`（无 `KUBECONFIG` 时）|
| 当前终端实际用哪份配置 | `echo "$KUBECONFIG"` |
| 当前命名空间 | `kubenav current --get-namespace` |
| 条目列表与状态 | `kubenav ls` |

`current` 读取的是实际生效配置，可能是库外文件或多文件合并；能读到配置不代表它通过了库内摘要校验。

## 常见失败

| 现象 | 原因 |
| --- | --- |
| `-e` 打印了路径，但终端没变化 | 包装函数未加载，或没有执行 `export` |
| `ns` 报“受管条目已在 KubeNav 外发生变化” | 受管 YAML 被外部修改，先恢复或重新导入 |
| `ns` 报“不属于受管条目” | 当前生效的是库外配置，先 `use` 到受管条目 |
| 导入提示 `identical to` | 内容与已有条目相同；换 namespace 时需同时改 context 名 |
