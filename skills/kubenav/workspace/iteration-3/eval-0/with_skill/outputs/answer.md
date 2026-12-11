# 只想在这个终端切到 team-a：`kubenav ns team-a` 做不到

## 结论

**做不到。** `kubenav ns team-a` 会把新命名空间写进**当前生效条目的受管 YAML**，这份 YAML 是所有终端共享的（全局默认 `~/.kube/config` 就是它的符号链接），所以：

- 其他正在用同一个条目的终端会跟着变；
- 以后新开的终端也会是 `team-a`；
- 它没有 `--session` / `--local` / `-e` 之类的会话级开关。`kubenav ns` 只接受一个命名空间参数（其余参数只有 `--help`），不存在"仅本终端"的变体。

当前状态（只读检查得到，可作为对照基线）：

| 项目 | 值 |
| --- | --- |
| 全局默认条目 | `198.51.100.99`（ID `b73129fcef470f0c9822d6c245d1734b`） |
| 当前命名空间 | `caas-system` |
| 全局默认目标 | `~/.kube/config` → `~/.config/kswitch/configs/b73129fcef470f0c9822d6c245d1734b.yaml`（符号链接） |
| 本 shell `KUBECONFIG` | 未设置 |

也就是说，`ns` 改的就是这个 `ab34af16….yaml`，改完全局默认和所有终端立刻一起变。

另外提醒：**不要先试一下 `kubenav ns team-a` 再说**。它不是预览，是立即写入；事后想恢复得再跑一次 `kubenav ns caas-system`，而这期间所有终端已经"被动换库"了。

---

## 方案 A（推荐，临时/一次性）：给这个终端一份私有 kubeconfig 副本

完全不碰受管库，不动 `~/.kube/config`，不改任何条目；只在这个 shell 进程里 `export KUBECONFIG`。

受管 YAML 是自包含的（导入时 CA/cert/key/token 已内嵌），所以整份复制即可用。

在本终端执行：

```zsh
# 1. 私有临时目录 + 副本（副本含凭据，务必 0600）
work=$(mktemp -d) && chmod 700 "$work"
cp ~/.kube/config "$work/kubeconfig"      # 跟随符号链接，复制的是真实内容
chmod 600 "$work/kubeconfig"

# 2. 只改这份副本的命名空间
KUBECONFIG="$work/kubeconfig" kubectl config set-context --current --namespace=team-a

# 3. 只在本 shell 生效（若已有 KUBECONFIG，则前置优先，保留其余条目）
export KUBECONFIG="$work/kubeconfig${KUBECONFIG:+:$KUBECONFIG}"
```

验证（都是只读命令）：

```zsh
kubenav current --get-namespace        # 期望：team-a
kubectl config view --minify -o jsonpath='{..namespace}{"\n"}'
echo "$KUBECONFIG"                     # 指向 $work/kubeconfig
```

- `kubenav current` 此时会显示生效配置是 `$work/kubeconfig`、命名空间 `team-a`。注意这份配置**不是受管条目**，所以在这个 shell 里 `kubenav ns …` 会被拒绝（这是正确行为，不是故障）。
- zsh 插件的 prompt 钩子读的是 `kubenav current --prompt`，会跟随 `KUBECONFIG`，因此提示符在你这个终端里显示 `team-a`，别的终端不受影响，不需要卸载插件。

退出/还原：

```zsh
unset KUBECONFIG        # 立刻回到全局默认（caas-system）
rm -rf "$work"          # 副本里有凭据，不用了就删
```

注意点：

- **新开的终端窗口不受影响**：它们拿不到这个 `export`，`KUBECONFIG` 仍为空，走全局默认。（由本 shell 派生的子 shell、tmux split 会继承，这是 shell 语义，不是 kubenav 的行为。）
- 这个 shell 里再跑 `kubenav -e <名字>` 会让插件改写 `KUBECONFIG`，临时隔离就失效了；`unset KUBECONFIG` 可回到全局默认。
- `KUBECONFIG` 支持多路径，靠前优先，所以第 3 步用前置拼接而不是直接覆盖，避免丢掉你可能已有的配置。

## 方案 B（长期/多终端，走 kubenav 原生能力）：单独建一个 team-a 条目，再 `-e` 只切本会话

想把 team-a 也纳进 kubenav 管理（能 `ls` 看到、能 `probe`、能在任意终端 `-e` 切换），就为它建独立条目。关键点：**独立条目 + `-e`，全程不碰全局默认**。

```zsh
# 1. 以当前全局默认为基础，做一份 namespace=team-a 的 kubeconfig
tmp=$(mktemp -d); chmod 700 "$tmp"
cp ~/.kube/config "$tmp/team-a.yaml"; chmod 600 "$tmp/team-a.yaml"
kubectl --kubeconfig "$tmp/team-a.yaml" config set-context --current --namespace=team-a

# 2. 作为新条目导入（import 只新增条目，不改全局默认、不改源文件；会预览并要你确认）
kubenav import --name 198.51.100.99-team-a --no-edit "$tmp/team-a.yaml"

# 3. 只切当前 zsh 会话（需要 kubenav 的 zsh 包装函数）
kubenav -e 198.51.100.99-team-a

# 4. 验证
kubenav current --get-config-name     # 期望：198.51.100.99-team-a
kubenav current --get-namespace       # 期望：team-a
```

- 先确认插件已加载：`type kubenav` 应显示为 shell 函数而**不是**二进制路径。没有插件时 `-e` 只会打印一个路径，改不了当前 shell。
- 之后在这个条目上跑 `kubenav ns <其他>` 只影响这个条目，`caas-system` 的那个条目和全局默认都不动。
- 新开的终端默认仍是 `caas-system`（`KUBECONFIG` 为空 → 全局默认），符合"不影响以后新开的终端"。
- 代价：同一集群会有两条记录、凭据各存一份，后续轮换/刷新要维护两处。建议加标记便于区分，例如 `kubenav edit 198.51.100.99-team-a` 设 `group=team-a` 或 `tags=team-a`，`ls` 里就不会认错。

---

## 怎么选

| 场景 | 选择 |
| --- | --- |
| 就这个终端临时干活，关掉即结束 | 方案 A（私有副本，零库改动，最好回退） |
| 长期在这个集群固定用 team-a，多终端分别切入 | 方案 B（独立条目 + `-e`） |
| 只是偶尔一两条命令 | 都不用改配置：`kubectl -n team-a …` |

## 不要做的事

- 不要为了"只改本终端"去跑 `kubenav ns team-a`——它是共享写入。
- 不要手改 `~/.config/kswitch/configs/<ID>.yaml`：会触发 digest mismatch，导致 `ns`、`backup`、刷新全部被拒，只能从备份恢复。方案 A 复制的是副本，不触碰受管文件。
- 若已经误跑过 `kubenav ns team-a`：`kubenav ns caas-system` 把它改回去（同样会影响所有用该条目的终端，但这是恢复原状的正确做法），再按上面的方案做隔离。
