# `internal/library`

> 核对基准：2026-12-11 / `main@ec7cce4`

配置库的持久化层：活动库布局、SQLite 目录、私有受管 YAML、库锁、摘要校验和跨资源事务恢复都由本包独占。

## 职责

| 负责 | 不负责 |
| --- | --- |
| 打开和初始化库根目录、校验权限与布局 | 解析命令参数、选择条目、渲染界面 |
| 读写 `kswitch.db`（schema v1，STRICT 表） | 判断业务冲突、决定预览内容 |
| 读写信封文件 `configs/<id>.yaml`（`0600`） | 生成 kubeconfig 内容 |
| 库锁、事务清单和中断后的回滚/完成 | 备份归档格式（属于 `internal/backup`）|
| 摘要计算与校验 | 探测协议（属于 `internal/kube`）|

## 布局

```
<root>/                        # 真实目录，模式 0700
├── kswitch.db                 # 目录记录；不含凭据正文
├── configs/<id>.yaml          # 受管 kubeconfig，模式 0600
├── config.json                # 语言偏好；仅当库根就是默认配置目录时存在，不属于整库快照
├── .transaction/              # 进行中的文件事务清单
└── .transaction-retired/      # 已完成事务的退役清单
```

根目录默认 `~/.config/kswitch`（XDG 感知），`KUBENAV_HOME` 覆盖，未设置时回退 `KSWITCH_HOME`。根必须是真实目录而非软链，且模式为 `0700`；父目录存在时，缺失的根会以 `0700` 创建。语言偏好始终读默认配置目录（或 `XDG_CONFIG_HOME/kswitch`）的 `config.json`，不随 `KUBENAV_HOME` 移动。

## 不变量

- **身份只用 ID。** 名称、context 名和 API 地址都可能重名或被修改，不能作为唯一键。
- **SQLite 不存凭据正文。** 目录只保存 `id`、`digest`、`context`、管理信息、来源和探测历史。
- **摘要是内容指纹。** `Digest` 为受管 YAML 的 SHA-256；写入时必须与 `Change.Entry.Digest` 一致，单文件上限 16 MiB。
- **跨资源写入走同一事务。** SQLite 与文件变更通过事务清单协调；中断后依据 SQLite 中的事务标识判断回滚或继续，无法判断时保留日志、不继续写库。
- **锁顺序固定。** 同时需要全局默认锁和库锁时，先取全局默认锁；库锁只协调 KubeNav 进程，不覆盖外部编辑器。
- **不绕过本包改写受管文件。** 外部修改会被摘要校验发现，并明确报错。

## 接口

| 接口 | 用途 |
| --- | --- |
| `Transaction` | 事务内读取、列出和提交条目变更（`Apply`） |
| `SnapshotReader` | 读取同一时点的目录与 YAML 快照，供备份使用 |
| `RestoreStage` | 在私有临时目录解包并校验恢复内容，再发布到空库 |

调用方只依赖所需能力，不传数据库会话或 `Store` 给业务模块。

## 常见改动

| 改动 | 约束 |
| --- | --- |
| 新增目录字段 | 同时更新 schema、`entryColumns`、扫描与写入路径；旧库要能打开，必要时先定义迁移 |
| 调整写入顺序 | 说明中断后如何判定回滚或完成，以及重试会看到什么；补 `store_test.go` 的故障注入用例 |
| 新增文件类型 | 明确权限、大小上限和摘要规则；不要放进 `configs/` 之外的可执行路径 |
| 修改锁或恢复 | 用旧版遗留的中断状态验证两个方向；同版本自测不能替代旧样例 |

## 验证

- `go test ./internal/library -count=1`
- 涉及并发或恢复时补 `go test -race ./internal/library`
- 旧库、旧备份和中断状态用固定样例验证，见[编码规则：验证](../../coding-rules.md#验证)

## 相关文档

- [架构设计：配置库与外部文件](../../architecture.md#配置库与外部文件)
- [架构设计：兼容契约](../../architecture.md#兼容契约)
