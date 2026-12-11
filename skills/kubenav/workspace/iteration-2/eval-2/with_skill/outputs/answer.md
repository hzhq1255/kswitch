# 为什么另一个 pane 还在老集群

## 结论

`kubenav use` 只做一件事：把**全局默认** `~/.kube/config` 这个符号链接原子地指向新的托管条目。它无法修改**已经在运行的 shell 进程**里的环境变量。

kubectl 每次调用时按这个优先级选配置：

1. `$KUBECONFIG`（环境变量，冒号分隔的路径列表）
2. `~/.kube/config`（全局默认，即那个符号链接）

所以只要那个 pane 的 shell 里有导出的 `KUBECONFIG`，它就一直读自己那份文件，全局默认怎么切都跟它无关。这通常来自：

- 之前在那个 pane 里跑过 `kubenav -e <名字>`（zsh 插件会 `export KUBECONFIG=<库里的 yaml>`）；
- tmux **server** 的全局环境里残留了 `KUBECONFIG`，之后新建的 pane/window 会继承它；
- direnv / `.envrc`、手工 `export`、或某个 `kubectl` 包装函数/别名里写死了 `--kubeconfig`；
- pane 实际在 bash/ssh/容器里，`-e` 的 zsh 包装根本不生效。

kubectl 本身不缓存 kubeconfig，重启 tmux、重开 pane 都不是必需的——问题在环境变量，不在进程状态。

## 本机实测（只读检查）

```
$ echo "KUBECONFIG=[$KUBECONFIG]"
KUBECONFIG=[]

$ kubenav current
上下文：kubernetes-admin@kubernetes
API 地址：https://198.51.100.99:6443
配置文件（按优先级）：/Users/example/.kube/config
托管条目：198.51.100.99 (b73129fcef470f0c9822d6c245d1734b)

$ readlink ~/.kube/config
/Users/example/.config/kswitch/configs/b73129fcef470f0c9822d6c245d1734b.yaml

$ tmux show-environment -g | grep -i kubeconfig
KUBECONFIG=/Users/example/.config/kswitch/configs/b7fee419db86d57e51bdf60882a75a95.yaml
```

对照 `kubenav ls`：`ab34af16…` 是 `198.51.100.99`（当前全局默认），而 `5be84a4d…` 是 `legacy-cluster` → `https://198.51.100.99:6443`，也就是**老集群**。

也就是说：全局默认已经切到新集群，但 tmux server 的全局环境里还留着一份指向老集群的 `KUBECONFIG`。凡是从这个环境创建出来的 pane 都会带着它，于是 kubectl 继续连老集群。当前这三个 pane（ttys025 / ttys012 / ttys014）的 shell 环境里此刻都没有 `KUBECONFIG`，所以它们其实已经跟随全局默认了；如果你看的是之后新开的窗口/pane，或者那个 pane 里更早 export 过，就会是老集群。

## 怎么切过来

先在那个 pane 里确认到底是谁在起作用：

```sh
echo $KUBECONFIG
kubenav current            # 会列出「配置文件（按优先级）」和生效来源
kubectl config view --minify -o jsonpath='{.clusters[0].cluster.server}'
```

### 方案 A：让这个 pane 跟随全局默认（推荐）

```sh
unset KUBECONFIG
```

之后该 pane 每次调用 kubectl 都读 `~/.kube/config`，以后你再用 `kubenav use` 换集群，它会自动跟上。提示符会在下一次 `precmd` 时刷新为新集群。

### 方案 B：给这个 pane 单独钉一个条目

```sh
kubenav -e 198.51.100.99     # 按名字，或直接给 32 位 ID
```

这只会改当前 zsh 会话的 `KUBECONFIG`，不碰全局默认。注意它依赖 zsh 插件里的 `kubenav` 包装函数；没有插件时只会在 stdout 打印路径、改不了父 shell，此时用：

```sh
export KUBECONFIG="$(command kubenav -e 198.51.100.99)"
```

### 顺带清掉根因，避免新 pane 又继承老集群

```sh
tmux set-environment -gu KUBECONFIG     # 只影响之后新建的 pane，已存在的 pane 不变
```

如果确认是 direnv/别名导致的，就改对应的 `.envrc` 或函数，而不是每次手工 `unset`。

## 两个容易误判的情况

- **提示符显示老集群，但 kubectl 已经连新集群。** 那是 `precmd` 里 `kube-ps1` 变量没刷新：先跑 `kubenav current --prompt` 看是否正常；确认插件在其它 kube-ps1/kswitch hook 之后加载。
- **pane 里是 bash、ssh 或容器内。** `kubenav -e` 的 zsh 包装在那里不起作用，需要在对应 shell 里手工 `export KUBECONFIG=<路径>`，或把 kubeconfig 拷进容器；容器内的 kubeconfig 与宿主机符号链接没有关系。

## 验证

在那个 pane 里重新执行：

```sh
kubenav current
kubectl config current-context
kubectl cluster-info
```

`kubenav current` 的「配置文件（按优先级）」应只剩 `~/.kube/config`，API 地址应是 `https://198.51.100.99:6443`。本次排查为只读操作，未执行 `use`/`-e`/`ns`/`import`/`backup`/`restore`/`rm`，也未修改任何 pane 的环境或 tmux 设置。
