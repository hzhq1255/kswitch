# KubeNav（K8s 导航）

KubeNav 按 Kubernetes context 管理 kubeconfig。每个条目有独立 ID、分组、标签和描述；同名 context 可以来自不同文件。CLI、终端管理界面和 zsh 集成都使用 `kubenav` 命令。原纯 zsh 插件独立维护在 [zsh-kswitch-plugin](https://github.com/hzhq1255/zsh-kswitch-plugin)。

## 安装

支持 macOS 和 Linux。需要 Go 1.25 或更新版本及 C 编译器（macOS Command Line Tools，Linux 的 GCC 或 Clang）。SQLite 随源码构建，不需要单独安装。使用 SSH 导入时需安装 OpenSSH 客户端；切换搜索不需要 fzf。

```sh
git clone https://github.com/hzhq1255/kubenav.git
cd kubenav
make install
```

`make install` 默认安装到 `~/.local/bin/kubenav`，构建成功后才替换目标二进制，不改动 kubeconfig 或 zsh 插件。可用 `make install BINDIR=/path/to/bin` 指定安装目录。没有 `make` 时，可以用 `GO111MODULE=on CGO_ENABLED=1 go build -o "$HOME/.local/bin/kubenav" ./cmd/kubenav`（先创建目录）。

在 `~/.zshrc` 中把 `$HOME/.local/bin` 加入 `PATH`。要使用 `-e`、补全或 kube-ps1 集成，在 `compinit` 之后加载这个仓库的插件：

```zsh
export PATH="$HOME/.local/bin:$PATH"
source /path/to/kubenav/kubenav.plugin.zsh
```

使用 Oh My Zsh 时，也可将本仓库放在 `${ZSH_CUSTOM:-$ZSH/custom}/plugins/kubenav` 并加入 `plugins=(... kubenav)`，无需再手动 `source`。纯 zsh 插件仍使用原命令；若同时使用两个插件，将 `kubenav` 放在旧插件之后，让它最后更新 kube-ps1 提示符。两者的全局切换都作用于 `~/.kube/config`。CLI 本身无需 Oh My Zsh 或 kubectl。

从同一版本更新二进制和插件。`kubenav help` 的命令及选项列表与 zsh 的静态补全候选来自同一份命令定义；条目补全和 kube-ps1 的数据格式不变。

```sh
kubenav                               # 在内置选择器中搜索并切换
kubenav dev                           # 按名称切换；重名时选择具体条目
kubenav use 9abd…                     # 用 ls 输出中的完整 ID 消除歧义
kubenav -e dev                        # 经 zsh 包装函数作用于当前会话
kubenav use --env dev                 # 与 -e 相同
kubenav current                       # 查看实际生效的 context 和来源
kubenav current --get-config-name     # 只输出配置名称
kubenav current --get-context         # 只输出 context 名称
kubenav current --get-user            # 只输出 kubeconfig 的用户引用名
kubenav current --get-cluster         # 只输出 kubeconfig 的集群引用名
kubenav current --get-namespace       # 只输出当前命名空间（未设置时为 default）
kubenav ns                            # 切换当前生效条目的命名空间
kubenav ns team-a                     # 直接切换到指定命名空间
kubenav ls --group dev west           # 按分组过滤，再搜索名称、分组或标签
kubenav show dev
kubenav edit dev
kubenav tui                           # 打开全屏终端管理界面
```

切换选择器的标题会标明「全局默认」或「当前会话」，列表带表头：宽终端显示名称、分组、标签、API 地址、上下文、用户引用和命名空间等列，`*` 标记全局默认；中等宽度自动减少列，窄终端为「名称 / API 地址」两列并在下方显示详情。拖动窗口会随尺寸实时切换布局。直接输入可按名称、地址、标签、上下文等任一显示列筛选；按 `↑` / `↓` 移动、`Enter` 确认、`Esc` 取消。非交互输入仍使用编号菜单。完整 ID 可从 `ls` 获取并传给脚本，不在切换列表中显示。

`current --get-*` 每次只接受一个选项，成功时输出一行，不带字段标签。`--get-config-name` 对受管配置返回条目名称，对库外配置返回 context 名称。当前 context 未配置用户时，`--get-user` 输出空行；它不会向集群查询实际身份。`--get-namespace` 在未设置命名空间时输出 `default`，适合直接用于提示符。

首次运行时，KubeNav 会在 `~/.config/kswitch/config.json`（有 `XDG_CONFIG_HOME` 时在其 `kswitch` 子目录）生成默认设置。为了兼容已安装的 Go 版，此目录名不随命令改名：

```json
{
  "language": "zh-CN"
}
```

CLI 和 TUI 共用 `language`：`zh-CN` 为简体中文，`en` 为英文，`auto` 按 `LC_ALL`、`LC_MESSAGES`、`LANG` 中第一个非空值选择。编辑文件后，下次运行即生效。`KUBENAV_HOME` 只切换配置库，不影响语言；库的备份和恢复不会更改此设置。供 zsh 使用的路径、补全和提示符数据不翻译。中文版 `ls --status` 接受中文状态或原英文状态，例如 `kubenav ls --status 未探测`。

在 `kubenav tui` 中，用 `Tab` 或 `←` / `→` 在左侧操作栏和右侧目录之间切换；`↑` / `↓` 移动，`Enter` 打开详情或执行选中的操作。`/` 搜索，`g` 按分组筛选，`s` 按探测状态筛选，`x` 清除筛选。对选中条目按 `e` 编辑、`p` 探测、`u` 切换全局默认、`d` 删除。`a` 导入，`b` 备份，`r` 恢复，`?` 看快捷键，`q` 退出。

导入时用空格勾选 context。导入预览、删除和恢复的确认框默认选中取消，确认时用方向键选中执行项再按 `Enter`；预览较长时用 `PgUp` / `PgDn` 翻页。`Esc` 关闭或取消当前弹窗。

全局切换原子更新 `~/.kube/config` 软链。若它是普通文件，KubeNav 会拒绝切换；将文件安全保留到其他位置后再切换。`-e` 只设置当前 zsh 进程的 `KUBECONFIG`，用 `unset KUBECONFIG` 回到全局默认。`current` 按 Kubernetes 客户端的规则合并 `KUBECONFIG` 多路径，也可查看库外配置。`KUBE_PS1_CLUSTER`、`KUBE_PS1_CONTEXT` 和 `KUBE_PS1_NAMESPACE` 来自实际生效配置。

## 导入和旧插件迁移

```sh
kubenav import                                  # 选择本地文件、旧文件或 SSH
kubenav import --legacy                         # 批量读取 ~/.kube/config-*
kubenav import --context dev --group team ./config.yaml
kubenav import --all-contexts --tags team,lab ./config.yaml
kubenav import --ssh master-alias --remote-path /etc/kubernetes/admin.conf
kubenav import --refresh ./config.yaml          # 按原来源和 context 刷新
```

选中 context 后可编辑名称、分组、标签和描述，再确认预览。`--no-edit` 使用预填值和命令行传入的信息，仍会要求确认。完全相同的配置默认跳过；同一来源的数据变化时，用 `--refresh` 保留 ID、路径和管理信息，并清除旧探测结果。同一 API Server 的不同凭据可以共存。

导入不会改原文件、默认软链或当前环境。迁移纯 zsh 插件时，先用 `--legacy` 导入并核对 `kubenav ls`，再切换。原来的 `config-*` 和原默认入口请保留到验收后。如果旧默认入口是普通文件，手动另存到一个不存在的路径，记下备份位置，再运行 `kubenav use`。如果之前使用的是改名前的 Go 版，则不需要重新导入。

本地证书、密钥和 `tokenFile` 按源文件目录解析后内嵌；SSH 来源的引用在远端读取。源凭据轮换后需要刷新。SSH 使用已有别名、密钥、端口和跳板配置，要求非交互登录及主机密钥已受信任。路径默认 `/root/.kube/config`，也接受相对远端家目录的路径。导入只解析配置，不运行 exec 认证程序；后续使用 kubectl 时仍可能运行它，因此只导入可信来源。SSH 来源的相对路径 exec 命令需先改为本机可安装的 PATH 命令或绝对路径。

SQLite 和 YAML 默认仍存放在 `~/.config/kswitch`，支持 `XDG_CONFIG_HOME` 或 `KUBENAV_HOME`。未设置 `KUBENAV_HOME` 时仍接受旧的 `KSWITCH_HOME`。每个条目使用 `configs/<id>.yaml`，文件模式为 `600`。请在源文件中修改配置后用 `--refresh` 更新，由 KubeNav 维护受管 YAML 和校验和。全局切换与 `-e` 复用这些文件。

## 探测和删除

```sh
kubenav probe                          # 当前实际生效配置
kubenav probe --timeout 8s dev
kubenav probe --all
kubenav rm dev
```

`probe` 用表格分别显示名称、Kubernetes 版本、身份检查结果和尝试过的检查接口。例如 `v1:404 → v1beta1:201` 表示新版端点不存在、旧版端点成功返回；`—` 表示没有对应结果。

探测以 **API Server 是否可用** 为准：读取 `/version`，能返回合法版本即为服务可用，`ls` 持久化的也是这个服务状态。输出只有一张表：名称、Kubernetes 版本、状态、身份检查和检查接口尝试链。状态列在交互终端中使用 ANSI 颜色区分（可用绿色、失败红/黄）；管道或 `NO_COLOR` 下保持纯文本。

身份检查是附注信息：通过 `SelfSubjectReview` 查询 API Server 识别到的身份，参考 [`kubectl auth whoami`](https://github.com/kubernetes/kubectl/blob/v0.31.0/pkg/cmd/auth/whoami.go)，按 `v1`、`v1beta1`、`v1alpha1` 的顺序尝试；KubeNav 仅在端点返回 `404`、`405` 或 `410` 时，才会在同一超时内尝试下一版。旧集群没有该接口时显示「身份检查接口不可用」，但服务可用仍算成功。身份检查返回 `401` 表示凭据不可用，整体判定失败；权限不足、响应异常等其他身份结果只作提示。探测不运行 kubeconfig 外部认证程序，`ls` 只显示最近一次服务状态，不发请求。

删除前会显示全局默认和本会话 `KUBECONFIG` 中可查到的引用，并要求确认。全局默认必须先切走；其他终端的引用无法枚举。

## 切换命名空间

```sh
kubenav ns                # 列出候选，* 标记当前命名空间
kubenav ns team-a         # 直接切换
```

命名空间属于 context。切换会写入当前受管条目的 `namespace` 字段并更新摘要：条目 ID、分组、标签、描述和已有探测结果都不变，所有使用该条目的终端都生效。受管文件被外部改过、或当前生效配置不在配置库中时，会拒绝写入并提示原因，不修改任何文件。

候选项优先从集群读取（`GET /api/v1/namespaces`），使用当前 kubeconfig 的凭据和 TLS 设置，不运行外部认证程序。交互选择器会先用本地候选立即显示，服务端列表到达后再替换为服务端结果，等待期间会显示加载提示；按 `Esc` 可取消在途请求并立即退出。能访问 API 时以服务端返回的列表为准，不再混入本地候选。集群不可达、认证失败或使用 exec/auth-provider 认证时，退回本地配置库中出现过的命名空间加 `default`，并提示候选仅来自本地及原因，也可以直接输入任意合法名称。名称按 Kubernetes 规则校验（小写字母、数字和 `-`，最长 63 字符）。

## 备份、恢复和回退

```sh
kubenav backup ./kubenav-backup.tar.gz
kubenav restore --to "$HOME/.config/kubenav-recovered" ./kubenav-backup.tar.gz
KUBENAV_HOME="$HOME/.config/kubenav-recovered" kubenav ls
```

备份包括同一时点的 SQLite 和凭据 YAML，使用版本号及 SHA-256 校验；不会覆盖同名输出。未压缩的库内容上限为 512 MiB。包的权限为 `600`，内容未加密，离机传输或存放时使用加密渠道或加密存储。恢复先校验并预览，再写入不存在的库路径、私有空目录或已初始化的空库。ID、配置、管理信息和历史探测结果会保留。新机器需另备认证程序、SSH 配置和其他外部依赖，并重新探测。

导入和恢复均不会切换默认环境。回退时重新启用旧插件，恢复此前记下的默认软链目标或普通文件，并还原各终端原有的 `KUBECONFIG`。旧 `config-*` 不会被迁移流程移动或删除。

## 版本与发布

当前版本与变更记录见 [CHANGELOG.md](CHANGELOG.md)。版本判定、发布流程和自动化边界见[版本与发布规范](docs/release.md)：行为变化先记入 `[Unreleased]`，`main` 通过 CI 后推送 `vX.Y.Z` 附注标签，工作流会构建四平台产物并从更新日志生成发布说明。

## 本地验证

```sh
export GO111MODULE=on CGO_ENABLED=1
go mod download
GOPROXY=off GOSUMDB=off go test -v -count=1 -timeout 90s ./...
go build -o ./kubenav ./cmd/kubenav
zsh -f tests/shell.zsh "$PWD/kubenav"
```

测试使用临时目录、测试凭据、回环 HTTP/TLS 服务和模拟 SSH。GitHub Actions 在 Ubuntu 和 macOS 上构建并运行同一套离线测试。

## 智能体技能

`skills/kubenav/` 存放供 AI 编码代理使用的操作说明和评测用例：

- `SKILL.md`：命令作用域（全局默认 vs `-e` 会话）、机器可读协议、`ns` 与 `probe` 的语义、导入/备份约束和排障路径。
- `evals/evals.json`：用于回归该说明的评测提示与验收点。
- `workspace/`：历次评测的回答、打分脚本、通过率对比和评审页，已脱敏并随仓库版本化。

这个技能**不会**自动安装到个人环境。按所用代理的约定把它加入技能搜索路径，或直接让代理阅读 `skills/kubenav/SKILL.md`。修改命令、选项、机器协议（`__complete`、`current --prompt`、`current --get-*`）或安全边界时，同步更新该技能，否则代理会按旧行为给建议。

## 开发指南

[仓库开发约定](AGENTS.md) · [文档索引](docs/README.md) · [架构设计](docs/architecture.md) · [编码规则](docs/coding-rules.md) · [规格契约](docs/reference/README.md)

## MVP 历史记录

[需求](.agents/specs/2026-11-26-kswitch/issue.md) · [方案与验收标准](.agents/specs/2026-11-26-kswitch/plan.md) · [执行记录](.agents/specs/2026-11-26-kswitch/task.md)。历史规格保留当时的项目名和验证命令。
