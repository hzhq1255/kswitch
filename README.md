# KSwitch

KSwitch 按 Kubernetes context 管理 kubeconfig。每个条目有独立 ID、分组、标签和描述；同名 context 可以来自不同文件。CLI、终端管理界面和 zsh 插件都使用 `kswitch`。

## 安装

支持 macOS 和 Linux。需要 Go 1.25 或更新版本及 C 编译器（macOS Command Line Tools，Linux 的 GCC 或 Clang）。SQLite 随源码构建，不需要单独安装。使用 SSH 导入时需安装 OpenSSH 客户端；切换搜索不需要 fzf。

```sh
git clone --branch mvp https://github.com/hzhq1255/kswitch.git
cd kswitch
mkdir -p "$HOME/.local/bin"
GO111MODULE=on CGO_ENABLED=1 go build -o "$HOME/.local/bin/kswitch" ./cmd/kswitch
```

在 `~/.zshrc` 中把 `$HOME/.local/bin` 加入 `PATH`。要使用 `-e`、补全或 kube-ps1 集成，在 `compinit` 之后加载这个仓库的插件：

```zsh
export PATH="$HOME/.local/bin:$PATH"
source /path/to/kswitch/kswitch.plugin.zsh
```

已有 Oh My Zsh `kswitch` 插件的用户可将其切换到同版本的代码，继续使用 `plugins=(... kswitch)`。如果用上面的 `source` 方式，先从插件列表移除旧版 `kswitch`，避免加载两个版本。旧插件没有二进制依赖；新版需要 `PATH` 中的二进制。CLI 本身无需 Oh My Zsh 或 kubectl。

从同一版本更新二进制和插件。`kswitch help` 的命令及选项列表与 zsh 的静态补全候选来自同一份命令定义；条目补全和 kube-ps1 的数据格式不变。

```sh
kswitch                               # 在内置选择器中搜索并切换
kswitch dev                           # 兼容旧用法；重名时选择具体条目
kswitch use 9abd…                     # 用 ls 输出中的完整 ID 消除歧义
kswitch -e dev                        # 经 zsh 包装函数作用于当前会话
kswitch use --env dev                 # 与 -e 相同
kswitch current                       # 查看实际生效的 context 和来源
kswitch current --get-config-name      # 只输出配置名称
kswitch current --get-context          # 只输出 context 名称
kswitch current --get-user             # 只输出 kubeconfig 的用户引用名
kswitch current --get-cluster          # 只输出 kubeconfig 的集群引用名
kswitch ls --group dev west           # 按分组过滤，再搜索名称、分组或标签
kswitch show dev
kswitch edit dev
kswitch tui                           # 打开全屏终端管理界面
```

切换选择器的标题会标明「全局默认」或「当前会话」。条目按名称显示，列表下方是当前选中项的详情。直接输入可按名称、分组或标签筛选；按 `↑` / `↓` 移动、`Enter` 确认、`Esc` 取消。非交互输入仍使用编号菜单。完整 ID 可从 `ls` 获取并传给脚本，不在切换列表中显示。

`current --get-*` 每次只接受一个选项，成功时输出一行，不带字段标签。`--get-config-name` 对受管配置返回条目名称，对库外配置返回 context 名称。当前 context 未配置用户时，`--get-user` 输出空行；它不会向集群查询实际身份。

首次运行时，KSwitch 会在 `~/.config/kswitch/config.json`（有 `XDG_CONFIG_HOME` 时在其 `kswitch` 子目录）生成默认设置：

```json
{
  "language": "zh-CN"
}
```

CLI 和 TUI 共用 `language`：`zh-CN` 为简体中文，`en` 为英文，`auto` 按 `LC_ALL`、`LC_MESSAGES`、`LANG` 中第一个非空值选择。编辑文件后，下次运行即生效。`KSWITCH_HOME` 只切换配置库，不影响语言；库的备份和恢复不会更改此设置。供 zsh 使用的路径、补全和提示符数据不翻译。中文版 `ls --status` 接受中文状态或原英文状态，例如 `kswitch ls --status 未探测`。

在 `kswitch tui` 中，用 `Tab` 或 `←` / `→` 在左侧操作栏和右侧目录之间切换；`↑` / `↓` 移动，`Enter` 打开详情或执行选中的操作。`/` 搜索，`g` 按分组筛选，`s` 按探测状态筛选，`x` 清除筛选。对选中条目按 `e` 编辑、`p` 探测、`u` 切换全局默认、`d` 删除。`a` 导入，`b` 备份，`r` 恢复，`?` 看快捷键，`q` 退出。

导入时用空格勾选 context。导入预览、删除和恢复的确认框默认选中取消，确认时用方向键选中执行项再按 `Enter`；预览较长时用 `PgUp` / `PgDn` 翻页。`Esc` 关闭或取消当前弹窗。

全局切换原子更新 `~/.kube/config` 软链。若它是普通文件，KSwitch 会拒绝切换；将文件安全保留到其他位置后再切换。`-e` 只设置当前 zsh 进程的 `KUBECONFIG`，用 `unset KUBECONFIG` 回到全局默认。`current` 按 Kubernetes 客户端的规则合并 `KUBECONFIG` 多路径，也可查看库外配置。`KUBE_PS1_CLUSTER`、`KUBE_PS1_CONTEXT` 和 `KUBE_PS1_NAMESPACE` 来自实际生效配置。

## 导入和旧插件迁移

```sh
kswitch import                                  # 选择本地文件、旧文件或 SSH
kswitch import --legacy                          # 批量读取 ~/.kube/config-*
kswitch import --context dev --group team ./config.yaml
kswitch import --all-contexts --tags team,lab ./config.yaml
kswitch import --ssh master-alias --remote-path /etc/kubernetes/admin.conf
kswitch import --refresh ./config.yaml          # 按原来源和 context 刷新
```

选中 context 后可编辑名称、分组、标签和描述，再确认预览。`--no-edit` 使用预填值和命令行传入的信息，仍会要求确认。完全相同的配置默认跳过；同一来源的数据变化时，用 `--refresh` 保留 ID、路径和管理信息，并清除旧探测结果。同一 API Server 的不同凭据可以共存。

导入不会改原文件、默认软链或当前环境。迁移旧插件时，先用 `--legacy` 导入并核对 `kswitch ls`，再切换。原来的 `config-*` 和原默认入口请保留到验收后。如果旧默认入口是普通文件，手动另存到一个不存在的路径，记下备份位置，再运行 `kswitch use`。

本地证书、密钥和 `tokenFile` 按源文件目录解析后内嵌；SSH 来源的引用在远端读取。源凭据轮换后需要刷新。SSH 使用已有别名、密钥、端口和跳板配置，要求非交互登录及主机密钥已受信任。路径默认 `/root/.kube/config`，也接受相对远端家目录的路径。导入只解析配置，不运行 exec 认证程序；后续使用 kubectl 时仍可能运行它，因此只导入可信来源。SSH 来源的相对路径 exec 命令需先改为本机可安装的 PATH 命令或绝对路径。

SQLite 和 YAML 默认存放在 `~/.config/kswitch`，支持 `XDG_CONFIG_HOME` 或 `KSWITCH_HOME`。每个条目使用 `configs/<id>.yaml`，文件模式为 `600`。请在源文件中修改配置后用 `--refresh` 更新，由 KSwitch 维护受管理的 YAML 和校验和。全局切换与 `-e` 复用这些文件。

## 探测和删除

```sh
kswitch probe                          # 当前实际生效配置
kswitch probe --timeout 8s dev
kswitch probe --all
kswitch rm dev
```

探测独立读取 `/version`，并通过 `SelfSubjectReview` 检查 API Server 识别到的身份，不创建持久资源。身份检查优先用 `authentication.k8s.io/v1`；接口返回 `404`、`405` 或 `410` 时，在同一超时内尝试 `v1beta1`，以兼容 Kubernetes 1.27 等旧集群。两个接口都不可用时报告「身份检查接口不可用」；认证失败、权限不足、无效响应、服务端错误和其他意外 HTTP 状态分别报告。能读版本不代表认证成功；`available` 也不代表有业务资源权限。探测不运行 kubeconfig 外部认证程序。`ls` 只显示最近一次结果，不发请求。

删除前会显示全局默认和本会话 `KUBECONFIG` 中可查到的引用，并要求确认。全局默认必须先切走；其他终端的引用无法枚举。

## 备份、恢复和回退

```sh
kswitch backup ./kswitch-backup.tar.gz
kswitch restore --to "$HOME/.config/kswitch-recovered" ./kswitch-backup.tar.gz
KSWITCH_HOME="$HOME/.config/kswitch-recovered" kswitch ls
```

备份包括同一时点的 SQLite 和凭据 YAML，使用版本号及 SHA-256 校验；不会覆盖同名输出。未压缩的库内容上限为 512 MiB。包的权限为 `600`，内容未加密，离机传输或存放时使用加密渠道或加密存储。恢复先校验并预览，再写入不存在的库路径、私有空目录或已初始化的空库。ID、配置、管理信息和历史探测结果会保留。新机器需另备认证程序、SSH 配置和其他外部依赖，并重新探测。

导入和恢复均不会切换默认环境。回退时重新启用旧插件，恢复此前记下的默认软链目标或普通文件，并还原各终端原有的 `KUBECONFIG`。旧 `config-*` 不会被迁移流程移动或删除。

## 本地验证

```sh
export GO111MODULE=on CGO_ENABLED=1
go mod download
GOPROXY=off GOSUMDB=off go test -v -count=1 -timeout 90s ./...
go build -o ./kswitch ./cmd/kswitch
zsh -f tests/shell.zsh "$PWD/kswitch"
```

测试使用临时目录、测试凭据、回环 HTTP/TLS 服务和模拟 SSH。GitHub Actions 在 Ubuntu 和 macOS 上构建并运行同一套离线测试。

## 开发指南

[仓库开发约定](AGENTS.md) · [架构设计](docs/architecture.md) · [编码规则](docs/coding-rules.md)

## MVP 设计与进度

[需求](.agents/specs/2026-11-26-kswitch/issue.md) · [方案与验收标准](.agents/specs/2026-11-26-kswitch/plan.md) · [执行记录](.agents/specs/2026-11-26-kswitch/task.md)
