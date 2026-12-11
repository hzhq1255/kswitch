# 版本与发布

KubeNav 使用[语义化版本](https://semver.org/lang/zh-CN/) `MAJOR.MINOR.PATCH`，标签格式为 `vMAJOR.MINOR.PATCH`。本文规定版本判定、更新日志和发布流程。

## 版本判定

当前仍处于 `0.x`：不兼容变更提升 `MINOR`，兼容的功能提升 `MINOR`，修复提升 `PATCH`。进入 `1.0.0` 后按标准规则：不兼容提升 `MAJOR`，兼容功能提升 `MINOR`，兼容修复提升 `PATCH`。

判定以[兼容契约](architecture.md#兼容契约)为准，至少覆盖：

| 变更 | 版本影响 |
| --- | --- |
| 破坏 CLI 参数、退出码语义、`__complete`/`current --prompt`/`-e` 输出格式 | 不兼容 |
| 破坏库布局、SQLite 结构、备份归档、事务恢复或摘要规则 | 不兼容 |
| 破坏 zsh 插件协议或受支持插件/二进制组合 | 不兼容 |
| 新增命令、选项、兼容的输出字段或平台 | 兼容功能 |
| 仅修复、文案或文档 | 修复 |

同一版本可以有多个修复；不确定时按影响面更大的类别判定，并在更新日志中写明。

## 更新日志

`CHANGELOG.md` 是发布的唯一说明来源：

- 每个行为变更在 `[Unreleased]` 下记录，分类使用 `新增`、`变更`、`修复`、`废弃`、`移除`、`安全`。
- 发布时把 `[Unreleased]` 改为 `[X.Y.Z] - YYYY-MM-DD`，并在顶部保留新的空 `[Unreleased]`。
- 条目写用户可观察的行为，不写内部实现细节；兼容性或迁移要求要明确。
- Release 工作流按标签读取对应版本段落作为发布说明，段落缺失会让发布失败。

## 发布流程

1. 在 `main` 上确认 CI 通过，工作区干净。
2. 按上文判定版本号，更新 `CHANGELOG.md` 并提交。
3. 在 `main` 的最新提交上创建附注标签：

   ```sh
   git tag -a v0.2.0 -m "KubeNav 0.2.0"
   git push origin v0.2.0
   ```

4. 标签推送触发 `.github/workflows/release.yml`：构建 `linux/darwin` × `amd64/arm64`，生成校验和，发布 GitHub Release。
5. 检查发布页：四个归档、`checksums.txt` 和发布说明均存在，并与标签对应。

## 自动化边界

工作流负责构建、打包、校验和与发布说明；版本号、更新日志和标签由维护者决定。已发布的标签和 Release 不移动、不覆盖；需要修正时提升 `PATCH` 重新发布。
