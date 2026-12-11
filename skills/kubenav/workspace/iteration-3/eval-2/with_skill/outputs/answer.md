# 全局默认已切换，为什么另一个 pane 的 kubectl 还在老集群

## 结论

`kubenav use NAME` 只改**全局默认**——它原子地重新指向 `~/.kube/config`。而那个还在老集群的 pane，几乎肯定在这个 shell 里存在一个**已 export 的 `KUBECONFIG`**（通常是之前在那个 pane 里跑过 `kubenav -e NAME`），`KUBECONFIG` 的优先级高于全局默认文件，所以那个 pane 的 kubectl 继续读它自己的配置。

先别怀疑切换失败：只要当前 shell 里 `KUBECONFIG` 为空，`kubenav current` 显示的就是全局默认。

## 本次现场证据

在我这个 shell 里：

```
$ echo "KUBECONFIG=[$KUBECONFIG]"
KUBECONFIG=[]

$ kubenav current
上下文：kubernetes-admin@kubernetes
API 地址：https://198.51.100.99:6443
命名空间：caas-system
配置文件（按优先级）：/Users/example/.kube/config
生效上下文来源：/Users/example/.kube/config
托管条目：198.51.100.99 (b73129fcef470f0c9822d6c245d1734b)
```

即：没有 `KUBECONFIG` 遮蔽时，生效源就是 `~/.kube/config` 这个全局默认，指向受管条目 `198.51.100.99`。也就是说 `use` 对「无遮蔽的 shell」是生效的。要定位问题 pane，需要在那**同一个 pane** 里跑同样两条命令，看 `KUBECONFIG` 是否有值、`生效上下文来源` 是否已经不是 `~/.kube/config`。

## 判断路径（在那个 pane 里按顺序看）

1. `echo $KUBECONFIG`
   - 有值（一般是 `~/.config/kswitch/...` 下的会话文件路径）→ 命中主因，见下面的修法。
   - 为空 → 再往下看。
2. `kubenav current`
   - 看 `配置文件（按优先级）` 和 `生效上下文来源`：若来源不是 `~/.kube/config`，说明被别的文件抢占（比如该 pane 自己的 `KUBECONFIG`，或同名环境变量由 tmux 注入）。
   - 若来源是 `~/.kube/config` 但仍是老集群 → 这才是切换本身没落地，见「排除项」。
3. 报错文字对照：`default kubeconfig is not a symlink` 表示 `~/.kube/config` 是普通文件，`use` 的「重新指向」语义就失效了；`kubenav use` 名称有歧义时会打开 picker，按 `Esc` 退出返回码 `2`，等于**什么也没切**——确认切换真的成功，用退出码判断，不要看输出文案。

## 修法

### 首选：让那个 pane 回到跟随全局默认

在出问题的 pane 里执行：

```sh
unset KUBECONFIG
kubenav current   # 应显示 /Users/example/.kube/config 为生效来源、目标为新集群
kubectl config current-context
```

`unset` 只影响这个 shell 会话，不写任何文件，安全可逆（重新 `kubenav -e NAME` 就能再把它钉到某个条目）。

### 备选：显式把这个会话切到新集群

```sh
kubenav -e <新集群条目名或ID>
```

注意这是**会话级**切换，不会改全局默认；而且它需要 zsh 包装函数（插件）才能导出 `KUBECONFIG` 到父 shell，否则它只打印路径。所以用它之后这个 pane 又会带上 `KUBECONFIG`，将来再改全局默认时它还是不会跟——这正是你现在遇到的循环。

### 如果新开的 pane 也带着旧值

说明 `KUBECONFIG` 被 tmux 服务器环境记住了（tmux 新 pane 会继承 server 的全局环境）。检查并清掉：

```sh
tmux show-environment -g KUBECONFIG      # 报 "unknown variable" 就说明干净
tmux set-environment -g -u KUBECONFIG    # 有值时才需要
```

之后新开的 pane 才真正从 `~/.kube/config` 取值。

## 容易误判的两点

- **提示符显示老集群 ≠ kubectl 连老集群。** `kube-ps1` / 插件的 `precmd` 钩子只刷新 `KUBE_PS1_*` 变量，shell 里变量是启动时快照的，不会因为别处改了 `~/.kube/config` 自动更新。用 `kubenav current --prompt` 单独验证，再对比 `kubectl config current-context`；两者不一致时先怀疑提示符钩子加载顺序（插件要在其他 kube-ps1/kswitch 钩子之后加载）。
- **`kubenav ns` 是共享写入，不是按 pane 隔离。** 它把命名空间写进受管条目 YAML，所有使用该条目的终端一起变。若你希望「这个 pane 用 A 集群、那个 pane 用 B 集群」，正确做法是保持全局默认一致、只在需要隔离的会话用 `-e`（此时它必然带 `KUBECONFIG`，也就必然不跟随全局默认——这是设计取舍，不是 bug）。

## 一句话记住

`KUBECONFIG` > `~/.kube/config`。`use` 改后者，`-e` 改前者。只要 pane 里有 `KUBECONFIG`，它就不受 `use` 影响；`unset KUBECONFIG` 让它重新归队。
