# 在 tmux 里临时切到 staging（只影响当前会话）

## 操作

在那个 tmux pane 的 shell 里执行：

```zsh
kubenav -e staging
# 等价写法
kubenav use --env staging

# 不带名称会打开选择器，标题为「当前会话」，可搜索后回车
kubenav -e
```

成功时输出类似 `已切换当前会话：/Users/you/.config/kswitch/configs/<id>.yaml`。

原理：`kubenav` 的 zsh 包装函数调用二进制拿到校验过的受管配置文件路径，然后只在这个 shell 进程里 `export KUBECONFIG=...`。因此：

- 不改 `~/.kube/config` 软链，也不改全局默认；
- 其他 tmux pane / 窗口 / 其他终端各自有独立的环境变量，不受影响；
- 只对该 shell 及其后启动的 `kubectl` 等子进程生效。

前提是这个 shell 已加载 `kubenav.plugin.zsh`（或作为 Oh My Zsh 插件启用）。用 `type kubenav` 确认输出是 `kubenav is a shell function`；如果直接执行到二进制，`-e` 只会打印路径而不会切换，此时要么先 source 插件，要么自己导出：

```zsh
export KUBECONFIG="$(kubenav use -e staging)"
```

注意 `kubenav staging` 或 `kubenav use staging`（不带 `-e`）是**全局切换**，会改所有终端的默认环境，别用。

## 确认这个会话当前用的 context

```zsh
kubenav current
```

重点看这几行：

- `配置文件（按优先级）：` —— 出现 `~/.config/kswitch/configs/<id>.yaml` 说明会话级 `KUBECONFIG` 已生效；只显示 `~/.kube/config` 说明还是全局默认。
- `上下文：` / `生效上下文来源：` —— 实际生效的 context 和它来自哪个文件。
- `托管条目：` —— 命中的 KubeNav 条目名和 ID。

脚本里取值：

```zsh
kubenav current --get-context      # 只输出 context 名
kubenav current --get-config-name  # 受管条目名称（库外配置则为 context 名）
echo "$KUBECONFIG"                 # 直接看会话覆盖指向哪个文件
```

`kubenav current` 按 Kubernetes 客户端规则合并 `KUBECONFIG` 的多路径，所以它反映的正是当前 pane 的真实生效值。

## 用完还原

```zsh
unset KUBECONFIG
```

之后该会话回到全局默认（`~/.kube/config` 当前指向的条目）。

## 两个容易踩的点

1. **命名空间不是会话级的**：`kubenav ns xxx` 会写进共享的受管 YAML，所有使用该条目的终端一起变。只想在这个 pane 换 namespace，用 `kubectl -n xxx ...`，或把该 YAML 复制到临时目录后指向副本。
2. **新开的 tmux pane 不会继承**：`export` 只作用于当前进程，`tmux new-window` / 新 pane 拿到的是 tmux server 的环境。请在真正要用的 pane 里执行，或在新 pane 里再执行一次。

补充：本机当前库里没有名为 `staging` 的条目（现有名称如 `devops`、`dr`、`zeus`、`198.51.100.99` 等）。先 `kubenav ls` 或 `kubenav ls staging` 确认准确名称；重名时用 `kubenav ls` 输出里的完整 ID：`kubenav -e <ID>`。

本次只做了只读检查（`kubenav --help`、`kubenav current`、`kubenav ls`），未执行任何切换或修改。
