# 全局切了，另一个 tmux pane 还在老集群

## 结论

`kubenav use` 的“全局默认”只做一件事：原子地把 `~/.kube/config` 这个**软链接**指向新的受管 YAML（`~/.config/kswitch/configs/<id>.yaml`），它不修改任何其他 shell 进程的环境变量（`internal/commands/activation/switch.go` 的 `SwitchDefault` → `replaceDefault`）。

kubectl 是短命进程，每次启动都重新读配置，所以一个**没有固定 `KUBECONFIG`** 的 pane 在下一次 `kubectl` 调用时就应该看到新集群，不需要重开 pane、不需要重新 source。反过来，那个 pane 现在仍连老集群，基本只有三种可能：

1. **那个 pane 的 `KUBECONFIG` 仍指向旧的受管 YAML**（最常见）。在该 pane 里跑过 `kubenav -e <名字>`（`export KUBECONFIG=<旧 id>.yaml`），或 `.zshrc` / tmux 全局环境里带着它。`KUBECONFIG` 优先于全局软链（`current` 的实现就是“先读 KUBECONFIG，未设置或为空才用全局默认”），所以全局切换对它无效。
2. **`KUBECONFIG` 是从 tmux server 继承来的**。tmux 新开的 pane 会继承 server 的全局环境；如果当初是在某个已经 `-e` 过的 shell 里启动的 tmux，之后每个新 pane 都带着那份旧路径，看起来像“怎么切都切不过来”。
3. **pane 里跑的不是一次性 kubectl，而是长连接进程**：`kubectl get -w`、`kubectl proxy`、`kubectl port-forward`、`k9s`、`stern`、`watch kubectl ...`。它们按启动时的配置建立了到老 API Server 的连接，不会重新读文件。另外 `--kubeconfig <旧文件>` 参数、kubectl 的 alias/wrapper 也会盖掉全局默认。

## 先确认是哪种

在**出问题的那个 pane** 里执行（只读，不改任何状态）：

```sh
printenv KUBECONFIG          # 有值就是被固定住了，值就是它在用的文件
kubenav current              # 看“配置文件（按优先级）”：不是 ~/.kube/config 就说明被 KUBECONFIG 顶掉了
kubectl config view --minify -o jsonpath='{..cluster.server}{"\n"}'
```

如果 `KUBECONFIG` 为空、`current` 显示 `/Users/example/.kube/config`，但 kubectl 仍是老地址，就检查：

```sh
ls -l ~/.kube/config                       # 软链目标应是新条目对应的 configs/<新 id>.yaml
type kubectl; alias kubectl                # 是否被 alias/wrapper 加了 --kubeconfig
pgrep -fl 'kubectl|k9s|stern'              # 是否有长连接进程还挂着
```

排查继承来源：

```sh
tmux show-environment -g KUBECONFIG        # server 全局环境里有就会传染给新 pane
```

判断集群别看 context 名字：kubenav 允许不同来源的同名 context（例如两个都是 `kubernetes-admin@kubernetes`），`kubectl config current-context` 和提示符可能完全没变，只有 API 地址能区分。

## 怎么让它切过来

**要它跟随全局默认（推荐）**——清掉固定项即可，立即生效，不用重启 shell：

```sh
unset KUBECONFIG
kubenav current      # 应显示 /Users/example/.kube/config 和新 API 地址
```

**要这一 pane 单独用某个条目（会话级）**——必须由加载了插件的 zsh 包装函数执行，它才会 `export KUBECONFIG`：

```sh
kubenav -e <名称|ID>
```

注意：直接跑二进制（或 `command kubenav -e`）只会把校验后的路径打印出来，不会改当前 shell 的环境；非 zsh、非交互 shell 同理。

**清掉“传染源”**，避免以后每个新 pane 都带旧路径：

```sh
tmux set-environment -g -u KUBECONFIG
```

这只清 server 的全局环境，已经开着的 pane 不受影响，仍需各自 `unset KUBECONFIG`。同时检查 `.zshrc` 等启动文件里有没有 `export KUBECONFIG=...`。

**长连接进程**：`unset` 之后仍需退出并重开 `kubectl get -w` / `k9s` / `proxy` / `port-forward`，它们不会自己重连到新集群。

## 两点容易踩的坑

- `kubenav` 的全局切换只能改软链，**不能改其他 shell 的环境变量**（子进程无法修改父 shell 环境）。所以“我切了全局，别的 pane 必须跟着变”这个前提只在那些 pane 没有 `KUBECONFIG` 时成立；`kubenav rm` 之类操作也只能看到当前会话的 `KUBECONFIG` 引用，其他终端的引用无法枚举。
- 如果某天 `use` 报“default kubeconfig is not a symlink”，说明 `~/.kube/config` 被换成了普通文件（例如被某个工具直接写），那种情况下所有终端读的都是那份文件，全局切换会被拒绝而不是悄悄生效。
