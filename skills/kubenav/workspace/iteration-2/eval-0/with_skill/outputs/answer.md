# `kubenav ns team-a` 能不能只改这个终端？

**不能。** `kubenav ns` 的写入目标是“当前生效的受管条目”的 YAML 文件，而不是会话状态：

- 你现在的 `~/.kube/config` 是指向 `/Users/example/.config/kswitch/configs/b73129fcef470f0c9822d6c245d1734b.yaml` 的符号链接（条目 `198.51.100.99`，当前 namespace `caas-system`）。
- `ns` 会把 `team-a` 写进这个文件，于是**全局默认**变成 team-a；所有没自己设 `KUBECONFIG` 的终端（包括以后新开的）都会跟着变。
- 实测依据：`kubenav --help` 里 `ns` 没有任何会话/局部范围开关；`kubenav __command_metadata flags ns` 返回为空；只有 `use` 有 `-e/--env`。`-e` 切的是“整个 kubeconfig”，也没有 namespace 参数。

所以 `kubenav ns team-a` 属于全局操作，别用它来满足“只影响本终端”的需求。

---

## 方案 A（推荐）：会话级 kubeconfig 副本 + 导出 `KUBECONFIG`

思路：把当前生效配置复制到库外的私有临时目录，只改副本里的 namespace，然后在本 shell 里 `export KUBECONFIG=<副本>`。不动受管 YAML，因此也不会触发 digest mismatch。

```sh
# 1. 建私有目录（0700），复制当前生效配置（0600）
d=$(mktemp -d "${TMPDIR%/}/kubenav-session-XXXXXX") && chmod 700 "$d"
cp ~/.kube/config "$d/kubeconfig" && chmod 600 "$d/kubeconfig"

# 2. 只改副本里的 context namespace
kubectl --kubeconfig "$d/kubeconfig" config set-context --current --namespace=team-a

# 3. 只作用于当前 shell
export KUBECONFIG="$d/kubeconfig"
```

退出时清理：

```sh
unset KUBECONFIG; rm -rf "$d"
```

### 已实测的效果

- 副本内 `kubectl config view --minify` 的 namespace = `team-a`
- `KUBECONFIG=$d/kubeconfig kubenav current --get-namespace` → `team-a`
- `KUBECONFIG=$d/kubeconfig kubenav current --prompt` 第三行 → `team-a`（zsh 插件的 `precmd` 照常显示，因为它读的就是 `current --prompt`）
- 操作后全局 `kubenav current --get-namespace` 仍是 `caas-system`，未受影响

### 注意

- 该终端里 `kubenav current` 会把配置显示为**未受管**；`kubenav ns` 在这种会话里会被拒绝（要求受管条目）。改 namespace 就用上面的 `kubectl ... set-context`，或临时 `kubectl -n`。
- 在这个终端里再执行 `kubenav -e <条目>` 会覆盖 `KUBECONFIG`，team-a 丢失，需要重跑步骤 2/3。
- 副本里有凭据：目录 0700、文件 0600，退出即删；不要放到共享目录。
- 其他终端、以及以后新开的终端都不会继承这个 `KUBECONFIG`，保持 `caas-system` / 全局默认。

---

## 方案 B：做一个 team-a 专用受管条目，只在本终端 `-e` 它

适合希望本终端继续用 `kubenav ns` / TUI / 受管语义的情况。

```sh
# 1. 用方案 A 的副本当导入源（副本里已是 team-a）
kubenav import --name '198.51.100.99-team-a' \
  --context 'kubernetes-admin@kubernetes' --no-edit "$d/kubeconfig"

# 2. 仅本终端切到该条目（zsh 插件会 export KUBECONFIG）
kubenav -e '198.51.100.99-team-a'
```

- 其他终端和新终端仍走全局默认，不受影响。
- 代价：库里多一条重复条目（所有终端 `ls` 可见，但只有执行过 `-e` 的会话在用），凭据也复制了一份。
- 注意：该条目仍是“共享条目”，如果有多个终端都 `-e` 它，对它的 `ns` 改动会同步给这些会话——只是范围比全局默认小，并非严格单终端。

---

## 方案 C：最轻量，不改任何 kubeconfig

只在命令上带 namespace，或给本 shell 加别名：

```sh
alias k='kubectl -n team-a'
```

完全无状态、零影响，但 `helm`、脚本、`kubectl config view` 等不会自动继承，需要自己传 `-n team-a`。

---

## 不要做的事

不要手工编辑 `~/.config/kswitch/configs/b73129fcef470f0c9822d6c245d1734b.yaml`。受管 YAML 归 KubeNav 所有，手改会造成 digest mismatch，之后的 `ns`、`--refresh`、`backup` 都会被拒绝，只能从备份恢复。

如果哪天确实想全局切到 team-a，那才是 `kubenav ns team-a`（明确会影响所有终端）。
