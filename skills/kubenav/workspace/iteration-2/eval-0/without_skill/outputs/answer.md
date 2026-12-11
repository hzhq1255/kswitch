# `kubenav ns team-a` 做不到“只在这个终端生效”

## 结论

不能。当前 kubenav 的命名空间不是会话级状态，而是**受管条目的 context 字段**。`kubenav ns team-a` 会把这个字段写进配置库里的受管 YAML，而 `~/.kube/config` 只是指向它的软链，`-e` 会话又把 `KUBECONFIG` 指向同一个文件。所以它会影响：

- 本终端；
- 所有用全局默认（`~/.kube/config`）的终端；
- 所有用 `-e` 切到**同一个受管条目**的终端；
- 以后新开的终端（写入是持久的）。

依据（本地只读查看）：

- `kubenav current` 显示 `~/.kube/config` 是 `~/.config/kswitch/configs/b73129fcef470f0c9822d6c245d1734b.yaml` 的软链，托管条目是 `198.51.100.99`，当前命名空间 `caas-system`。
- README「切换命名空间」一节写明：切换会写入当前受管条目的 `namespace` 字段，“所有使用该条目的终端都生效”。
- `internal/commands/activation/namespace.go` 的 `Switch` 是在库事务里改写受管 YAML 并更新摘要，不区分调用方是哪个终端；`env`（`KUBECONFIG`）只用来定位“当前是哪个条目”，定位到同一个条目就写同一份数据。
- 反向也成立：如果生效配置不来自受管条目，`Switch` 直接拒绝（`current kubeconfig is not a managed entry`）。

kubenav 真正按终端隔离的只有一件事：`KUBECONFIG` 环境变量（`-e` 就是只对本 zsh 进程 export，`unset KUBECONFIG` 回到全局默认）。命名空间没有对应的会话级开关。

## 方案 A（推荐）：本终端用一份私有 kubeconfig 副本

副本只通过 `KUBECONFIG` 生效，环境变量不会跨终端、也不会进新开的 shell。已在本机验证：改副本后 `kubenav current` 显示 `team-a` 且来源是副本路径，`~/.kube/config` 仍是 `caas-system`，`kubectl` 用副本可以正常访问集群。

一次性做法：

```zsh
dir="${TMPDIR:-/tmp}/kubenav-ns-$$"
mkdir -p "$dir" && chmod 700 "$dir"
cp -L "${KUBECONFIG:-$HOME/.kube/config}" "$dir/config"
chmod 600 "$dir/config"                       # 副本内含内嵌凭据
kubectl --kubeconfig "$dir/config" config set-context --current --namespace=team-a
export KUBECONFIG="$dir/config"
kubenav current --get-namespace               # team-a
```

想常用就放个函数（避免重复输入）：

```zsh
kns-local() {                      # 用法：kns-local team-a
  emulate -L zsh
  local dir="${TMPDIR:-/tmp}/kubenav-ns-$$-$RANDOM"
  mkdir -p "$dir" && chmod 700 "$dir"
  cp -L "${KUBECONFIG:-$HOME/.kube/config}" "$dir/config" || return 1
  chmod 600 "$dir/config"
  kubectl --kubeconfig "$dir/config" config set-context --current --namespace="$1" || return 1
  export KUBECONFIG="$dir/config"
  print -r -- "本终端 namespace=$1，副本：$KUBECONFIG"
}
```

退出隔离：

```zsh
old="$KUBECONFIG"          # 先记住副本路径
unset KUBECONFIG           # 回到全局默认（caas-system）
[[ -n "$old" && -f "$old" ]] && rm -rf "${old%/*}"
```

要注意的点：

- 这个终端里 `kubenav ns ...` 会被拒绝（副本不在配置库里），这是预期行为，不是故障；改命名空间就用上面的 `kubectl config set-context`。
- `kubenav -e ...` 会把 `KUBECONFIG` 重新指向受管条目，隔离当场失效，需要重做一次副本。
- `kubenav use`（不带 `-e`）仍然切全局默认，别在这个终端里顺手敲。
- 副本是快照：受管条目 `--refresh` 或凭据轮换后要重新生成，否则可能用旧凭据。`KUBECONFIG` 是多路径列表时不要直接 `cp -L`，按单文件路径手工处理。
- 提示符会正确跟着走：`kubenav current --prompt` 在副本下输出 `team-a`（已验证），kube-ps1 读的是实际生效配置。

## 方案 B：给该集群建一个专用条目，本终端用 `kubenav -e` 指过去

想要保留 kubenav 的库管理（摘要校验、`--refresh`、`ls` 可见）就走这条，代价是库里多一份同集群条目：

```zsh
cp -L ~/.kube/config /tmp/team-a.yaml
kubectl --kubeconfig /tmp/team-a.yaml config set-context --current --namespace=team-a
kubenav import /tmp/team-a.yaml --name 198.51.100.99-team-a --no-edit   # 确认后入库
kubenav -e 198.51.100.99-team-a                                          # 只对本 zsh 进程生效
```

- `kubenav -e` 只 `export KUBECONFIG=<受管条目文件>`，新开终端不受影响，其他终端仍走全局默认。
- 这个专用条目自己的命名空间可以用 `kubenav ns` 改——但那只影响“选中它”的终端，等于把它当作 “team-a 视图”。
- 需要注意：两条目指向同一集群，源文件刷新时两份都要 `--refresh`；`ls` 里会多出一行，容易和主条目混淆。不要用 import 的 `--name` 覆盖原条目。

## 方案 C：只约束 kubectl（最省事但覆盖面小）

```zsh
k() { kubectl -n team-a "$@" }
```

只对经过 `k()` 的调用有效；helm、kustomize、脚本、CI、提示符全都不认。除非只手工敲 `kubectl`，否则不建议把它当成“切命名空间”。

## 选择建议

- 只是这个终端里临时干活：方案 A，最轻、零副作用，退出 `unset KUBECONFIG` 即还原。
- 长期要在一个终端固定用 team-a、且希望 kubenav 统一管凭据刷新：方案 B。

顺带说明：如果确实想确认“没影响别人”，在另一个终端或新开窗口跑 `kubenav current --get-namespace`，应仍是 `caas-system`。本次只做了只读检查（`kubenav current` / `--prompt`、复制配置到临时目录验证），没有执行 `ns`、`use`、`-e`、`import` 等会改库或改环境的命令。
