# `kubenav ns team-a` 能只影响当前终端吗？

## 结论

**不能。** `kubenav ns` 没有“仅当前会话”开关，它写入的是当前生效的 kubeconfig（`~/.kube/config`）和托管条目，属于**全局、持久**的修改：同一台机器上的其他终端下一次执行 `kubectl` 就会读到 `team-a`，以后新开的终端也是 `team-a`。

对照帮助可以确认这一点：

```
  kubenav ns [命名空间]                切换当前生效的命名空间
  kubenav use [名称|ID]              切换环境；-e 需要 zsh 包装函数
    -e, --env                切换当前 zsh 会话
```

`use` 明确提供了 `-e`（只切当前 zsh 会话），而 `ns` **没有任何会话级选项**。再看当前状态：

```
$ kubenav current
上下文：kubernetes-admin@kubernetes
命名空间：caas-system
配置文件（按优先级）：/Users/example/.kube/config
生效上下文来源：/Users/example/.kube/config
托管条目：198.51.100.99 (b73129fcef470f0c9822d6c245d1734b)
$ kubenav ls
... b73129fcef470f0c9822d6c245d1734b  198.51.100.99 ... 命名空间 caas-system
```

`kubenav ns team-a` 改的是这个托管条目 + `~/.kube/config` 里 context 的 `namespace` 字段。`kubectl` 每条命令都会重新读文件，所以其他终端会立刻跟着变成 `team-a`；而且这不是“临时设置”，要恢复得再全局执行一次 `kubenav ns caas-system`（又会影响到所有人）。

顺带说明：`team-a` 本身是合法命名空间名（小写字母、数字、连字符，首尾是字母），`ns` 不会因为它报错——这里的问题只是作用范围，不是名称。

## 可行做法：只在当前终端覆盖 namespace

思路：`kubectl` 认 `KUBECONFIG` 环境变量（支持冒号分隔的多文件合并，**前面文件的同名对象优先**）。在当前终端里导出 `KUBECONFIG`，指向一个“只改了 namespace”的小覆盖文件再接上原配置，`~/.kube/config` 一个字节都不改，因此不影响其他终端和以后新开的终端。

### 方案 A（推荐）：覆盖文件 + 会话内 `KUBECONFIG`

1. 取当前 context / cluster / user 引用名：

```sh
kubenav current --get-context   # kubernetes-admin@kubernetes
kubenav current --get-cluster   # kubernetes
kubenav current --get-user      # kubernetes-admin
```

2. 生成覆盖文件（不复制任何证书、token）：

```sh
cat > ~/.kube/ns-team-a.yaml <<'YAML'
apiVersion: v1
kind: Config
current-context: kubernetes-admin@kubernetes
contexts:
- name: kubernetes-admin@kubernetes
  context:
    cluster: kubernetes
    user: kubernetes-admin
    namespace: team-a
YAML
chmod 600 ~/.kube/ns-team-a.yaml
```

3. 只在**当前终端**导出（不要写进 `~/.zshrc`）：

```sh
export KUBECONFIG=$HOME/.kube/ns-team-a.yaml:$HOME/.kube/config
```

4. 在当前终端验证：

```sh
kubectl config view --minify -o jsonpath='{..namespace}'   # team-a
kubectl get ns                                              # 应当能正常访问
```

已经验证过的关键行为（`kubectl` v1.37.3）：合并时**同名 context 是整体覆盖，不是字段级合并**。也就是说覆盖文件里必须把 `cluster`、`user` 一起写全；只写 `namespace: team-a` 会得到 `{"cluster":"","namespace":"team-a","user":""}` 这种坏配置。

- 优点：不复制凭据；`~/.kube/config` 由 kubenav 继续维护时（换证书、刷新条目）仍然自动生效。
- 代价：多一个手写文件；如果哪天 kubenav 把 context 改名了，覆盖文件要跟着改。

### 方案 B：会话内复制一份完整 kubeconfig

配置较复杂（多 context、`file:` 相对路径引用证书）时更省心，一次性生成自包含副本：

```sh
export KUBESESS=$(mktemp -d "${TMPDIR:-/tmp}/kubesess.XXXXXX")
chmod 700 "$KUBESESS"
kubectl config view --raw --flatten --minify > "$KUBESESS/config"
chmod 600 "$KUBESESS/config"
export KUBECONFIG="$KUBESESS/config"
kubectl config set-context --current --namespace=team-a
```

说明：
- `--raw` 保留证书/密钥数据（不加会被 REDACTED）；`--flatten` 把 `file:` 引用内联，副本才自包含；`--minify` 只保留当前 context（如果需要会话内还能切 context，去掉它）。
- `--flatten` 不会内联 `exec` 认证插件，若凭据走 `exec`（如云厂商 CLI），命令里的相对路径会失效，需要改成绝对路径，或直接用方案 A。
- 副本含明文凭据，放在 700 目录、600 文件；会话结束清理：`rm -rf "$KUBESESS"`（也可以把 `export KUBECONFIG=` 清掉）。

### 方案 C：不改配置，只在命令/函数层面带 `-n`

只跑几条命令时最轻：

```sh
kubectl -n team-a get pods
# 或者本终端内定义一个包装函数
k() { command kubectl -n team-a "$@"; }
```

缺点是每个调用点都得记得带（或用包装函数），不是“这个终端的默认行为”。

## 隔离性验证

在同一终端：

```sh
kubectl config view --minify -o jsonpath='{..namespace}'   # team-a
```

另开一个**没有**导出 `KUBECONFIG` 的终端：

```sh
kubectl config view --minify -o jsonpath='{..namespace}'   # 仍是 caas-system
kubenav current --get-namespace                            # 仍是 caas-system
```

再新开一个终端确认同样还是 `caas-system`，就说明只影响了目标终端。

## 注意事项

- 导出 `KUBECONFIG` 之后，**这个终端里的 `kubenav` 也会读这份合并配置**（实测：`KUBECONFIG` 指向不存在的文件时，`kubenav current` 直接报“当前或所选上下文不存在”）。所以这个终端里执行 `kubenav current --get-namespace` 会显示 `team-a`，这是环境变量带来的视图，不代表全局被改了；要管理全局默认（`kubenav ns` / `use` / `edit` 等），请在没导出 `KUBECONFIG` 的终端里操作，避免搞不清改的是库还是会话副本。
- 千万不要把 `export KUBECONFIG=...` 写进 `~/.zshrc`/`~/.zprofile`，那等于把“只影响本终端”变成“影响所有新终端”。
- 若已经执行过 `kubenav ns team-a`，回滚也是全局的：`kubenav ns caas-system`。恢复后各终端和新终端都会回到 `caas-system`。
- 方案 A/B 都是纯本地 `kubectl` 侧手段，不写入 kubenav 的托管库，也不会改动 `kubenav ls` 里那条目的命名空间字段。
