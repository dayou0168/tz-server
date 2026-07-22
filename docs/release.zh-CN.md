# GitHub Actions 与 Release 资产

## 当前事实

截至 2026-07-22 对 `dayou0168/tz-server` 的核验：

- 仓库为私有仓库，默认分支是 `main`。
- `main` 指向 `440fe4d1562922e7fdcbe34c3eea47a87d106d1f`。
- 仓库当前没有 `.github/workflows`，GitHub Actions 列表为空。
- GitHub Releases 当前为空，没有可声明为正式 1.0.2 的资产。

因此，本文件只能规定发布和验证方法，不能声明尚未生成的资产名、Release URL 或 SHA256。最终事实由发布工程模块回填到本文件和 [PROJECT_STATE.md](PROJECT_STATE.md)。

## 1.0.2 发布回填表

| 字段 | 当前值 |
|---|---|
| Release tag | 待发布工程回填 |
| Release commit | 待发布工程回填 |
| GitHub Actions run | 待发布工程回填 |
| Linux amd64 资产 | 待发布工程回填 |
| SHA256 文件 | 待发布工程回填 |
| 发布时间 | 待发布工程回填 |
| 测试服务器部署版本 | 待部署工程回填 |

历史 1.0.1 包名或哈希不得复制为 1.0.2 值。候选文件只有在同一 Release 页面发布、哈希校验通过并完成内容审计后，才可写入最终表格。

## Actions 应承担的发布职责

当前仓库还没有 workflow。若发布工程增加 Actions，建议至少完成：

1. 只从受保护的 1.0.2 tag 构建，记录完整 commit。
2. 使用 Go 1.25 和满足 Vite 8 要求的 Node.js 构建 Admin Web。
3. 执行 `npm test`、`npm run build`、`go test ./...` 和必要的 PostgreSQL/Redis 集成测试。
4. 构建 Linux `gramsrv` 与 `gramsrv-admin`，在 Core 中写入 commit、branch/tag、tree state 和 UTC build time。
5. 打包许可证、README、CHANGELOG、docs、语言包和 migration；排除 `.env`、数据库 dump、RSA 私钥、token、secret、完整邀请 hash 与运行时 blob。
6. 生成资产的 SHA256 文件，并把资产和校验文件附加到同一个 GitHub Release。
7. 在干净 Linux 环境解包，验证文件清单、二进制启动、schema 96 和健康检查。

workflow 真正合入前，文档不得写成“Actions 已自动发布”。

## 下载与 SHA256 验证

在 GitHub Release 页面确认仓库、tag、commit 和资产来自同一发布后：

```bash
gh release view <tag> -R dayou0168/tz-server
gh release download <tag> -R dayou0168/tz-server --pattern '*linux-amd64*'
sha256sum -c <asset>.sha256
```

Windows PowerShell 可计算单文件哈希：

```powershell
Get-FileHash -Algorithm SHA256 .\<asset>
```

计算值必须与 Release 中的校验文件逐字符一致。聊天消息、旧版本文档或本地候选包中的哈希都不能替代 Release 校验文件。

解包前后还要检查：

```bash
tar -tzf <asset>
tar -xzf <asset> -C <empty-directory>
find <empty-directory> -type f -print0 | sort -z | xargs -0 sha256sum
```

包内不得出现 `.env`、`server_rsa.pem`、数据库 dump、生产域名凭据、Admin token、session key、TURN secret 或完整邀请 hash。

## 从源码自行构建

没有正式 Release 时，可以从已确认 commit 自建，但必须标注为“本地构建”，不能冒充官方资产。完整命令见[安装文档第 11 节](installation.zh-CN.md#11-从源码自行构建)。

最低要求：

- checkout 到明确 tag 或完整 commit，工作树干净；
- 重建 Admin Web 后再构建 `gramsrv-admin`，确保嵌入的是当前 `dist`；
- 执行测试并保留结果；
- 对本地产物生成独立 SHA256；
- 部署记录写明源码 commit、构建主机、Go/Node 版本和 UTC 时间。

## 发布完成后的文档更新

发布工程模块输出后，只更新已验证事实：

- 本文回填表；
- [PROJECT_STATE.md](PROJECT_STATE.md) 的 GitHub 与部署状态；
- [CHANGELOG.md](../CHANGELOG.md) 的发布日期和 tag；
- [README.zh-CN.md](../README.zh-CN.md) 中的发布状态入口。

不需要改代码来完成这些事实回填，但必须重新执行相对链接、版本一致性、敏感信息和 `git diff --check` 验证。
