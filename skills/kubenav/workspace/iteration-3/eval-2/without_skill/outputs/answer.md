# 为什么另一个 pane 的 kubectl 还连老集群

## 原因：`use` 改的是全局默认，另一个 pane 的 shell 环境没变

`kubenav use <名称>`（不带 `-e`）切换的是**全局默认** kubeconfig，也就是写 `~/.kube/config` 那一份。它影响的是之后新启动、且没有额外覆盖的进程。

而已经开着的 pane 属于**另一个 shell 进程**，它的环境在启动时就固定了。KubeNav 的会话切换（`kubenav use -e`）依赖 zsh 包装函数把会话值写回当前 shell 的环境（典型是 `KUBECONFIG` 指向该会话的 kubeconfig）。所以：

- 老 pane 里的 `KUBECONFIG` 仍然指向切换前的那份会话配置（或者它在启动时就已导出）；
- `kubectl` 读取配置时优先看 `KUBECONFIG`，而不是全局 `~/.kube/config`；
- 结果就是新 pane/新 shell 是新集群，老 pane 还是老集群。

可以用两条命令确认当前 pane 到底读的是哪份：

```zsh
echo "$KUBECONFIG"
kubenav current
```

`echo` 输出非空路径，说明这个 shell 有会话级覆盖；`kubenav current` 会打印“配置文件（按优先级）”和“生效上下文来源”，能直接看出实际生效的是哪个文件。空输出则说明回落到 `~/.kube/config`。

## 怎么让那个 pane 切过来

在**那个 pane 里**执行会话切换，而不是在别的 pane 里再跑一次全局 `use`：

```zsh
kubenav -e <名称|ID>
# 等价写法
kubenav use -e <名称|ID>
```

关键点：`-e` 必须经过 zsh 包装函数执行，它才会把新的会话值应用到**当前 shell**。如果报错提示需要 zsh 包装函数 / 当前 shell 未加载，说明该 pane 没加载 shell 集成，先加载（按你的安装方式，例如 `eval "$(kubenav shell-init zsh)"` 或对应的插件入口），或者直接开一个新 pane——新 shell 会读取刚切换好的全局默认。

切换后在同一 pane 复核：

```zsh
kubenav current
kubectl config current-context
```

## 两个容易混淆的点

- `kubenav use` = 改全局默认，只对后续新进程生效；`kubenav use -e` = 改当前 zsh 会话，立即影响这个 pane 的 `kubectl`。
- 临时绕过会话覆盖可以 `unset KUBECONFIG` 回落到全局默认，但这只是手工兜底，会丢掉该 pane 的会话状态，优先用 `-e`。

同一 tmux 里的 pane 之间不共享 shell 环境变量，这正是切换不能“自动串过去”的根本原因；tmux 只共享终端复用，不共享进程环境。
