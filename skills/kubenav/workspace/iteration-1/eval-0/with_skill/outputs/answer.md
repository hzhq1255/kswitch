# 在 tmux 里临时切到 staging（只影响这个会话）

## 结论

用 `kubenav -e <名称|ID>`，不要用 `kubenav use`。

- `kubenav -e staging`：只给**当前 shell** 导出 `KUBECONFIG`，指向库里的受管 YAML，**不碰 `~/.kube/config` 全局默认**。
- `kubenav use staging` / 直接 `kubenav`：改的是全局默认软链接，会影响所有终端。你这个场景要避开。

## 前提：zsh 插件已加载

`-e` 靠 `kubenav.plugin.zsh` 里的同名 wrapper 函数才能在父 shell 里 `export KUBECONFIG`。没有插件时 `-e` 只会打印路径、不改环境。

tmux 里每个 pane 是独立的 shell 进程，所以在 pane 里 export 的变量只属于这个 pane，不会漏到其他 pane 或窗口。

## 操作步骤

1. 先确认条目名（库里的名称不一定就是 `staging`）：

   ```sh
   kubenav ls staging
   ```

2. 切换：

   ```sh
   kubenav -e staging
   ```

   - 匹配多个条目时会弹出选择器，`Esc` 取消（退出码 `2`）。
   - 要脚本化或避免歧义，用稳定 ID：`kubenav -e cfe6f10f049bb5384fe87262a2862a25`。

3. 如果这个 shell 没装插件（`-e` 只打印了路径、`echo $KUBECONFIG` 没变），手动兜底：

   ```sh
   export KUBECONFIG="$(command kubenav -e staging)"
   ```

   非 wrapper 模式下 `-e` 的 stdout 只有路径，可以直接赋值。

## 怎么确认这个会话现在用的是哪个 context

```sh
kubenav current
```

会输出生效的 context、API Server、user、namespace，以及关键的来源信息：

```
上下文：kubernetes-admin@kubernetes
API 地址：https://198.51.100.99:6443
用户引用：kubernetes-admin
命名空间：caas-system
配置文件（按优先级）：/Users/example/.config/kswitch/configs/<id>.yaml
生效上下文来源：...
托管条目：198.51.100.99 (b73129fcef470f0c9822d6c245d1734b)
```

- 看 `配置文件（按优先级）` 这一行：如果它是 `~/.config/kswitch/configs/<32位ID>.yaml` 而不是 `~/.kube/config`，说明这个 shell 走的是会话级切换。
- 只看单个值（适合脚本/提示符）：

  ```sh
  kubenav current --get-context      # 例：kubernetes-admin@kubernetes
  kubenav current --get-config-name  # 例：198.51.100.99
  echo "$KUBECONFIG"
  ```

- 装了插件时，`precmd` 钩子会把名称/context/namespace 推到提示符（`KUBE_PS1_*`），切换后下一行提示符就会变。

## 影响面和注意点

1. **同一 tmux 会话的其他 pane 不受影响**，因为它们各自持有自己的环境；新开的 pane 从 tmux server 继承环境，也不会带上你这次 export。不要用 `tmux set-environment -g KUBECONFIG ...`，那才会污染全局。
2. 想让**这个 tmux 会话后续新开的 pane** 也用它，可以 `tmux set-environment -t <会话名> KUBECONFIG <路径>`，只对指定会话生效，且只影响之后创建的 pane。
3. **`-e` 指向的是库里那份受管 YAML，不是副本。** 所以在这个会话里再跑 `kubenav ns <ns>`，会把 namespace 写回该条目，所有使用同一条目的终端都会看到变化。想彻底隔离，就别在临时会话里改 namespace；确实要改，先 `kubenav backup <文件>` 存一份。
4. 别对这个库做 `rm`、`restore`、`import` 之类的操作，尤其 `rm` 会拒绝删除全局默认，容易误判当前状态。

## 用完恢复

```sh
unset KUBECONFIG
```

或者直接关掉那个 pane。`~/.kube/config` 全程没被动过，其他终端和默认配置保持原样。

## 本次验证说明

只做了只读检查：读取了 `kubenav help`、`kubenav ls`、`kubenav current`（含 `--prompt` / `--get-*`），并核对了仓库里的 `kubenav.plugin.zsh` 与 `internal/commands/activation/switch.go`（`ShellPath` 返回 `~/.config/kswitch/configs/<id>.yaml`）。按要求**没有**执行 `kubenav use`、`kubenav -e`、`ns`、`import`、`backup`、`restore`、`rm`，也没有改动任何 kubeconfig。

另外，当前这台机器的库（`kubenav ls`）里没有名为 `staging` 的条目，条目多是 IP/host 名（如 `devops`、`dr`、`zeus`、`198.51.100.99`）。实际执行时请先 `kubenav ls <关键词>` 找到真实名称或用 `kubenav show` 拿 ID 再切换。
