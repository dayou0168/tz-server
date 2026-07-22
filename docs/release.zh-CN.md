# GitHub Actions 与 Release 资产

安装服务端请直接阅读[完整安装教程](installation.zh-CN.md)；已有 1.0.1 或旧布局请阅读[升级与回滚](upgrade-rollback.zh-CN.md)。本文只解释发布资产和 Actions 边界。

## 当前事实

截至 2026-07-22 的 1.0.2 集成事实：

- 仓库为私有仓库，默认分支是 `main`。
- 1.0.2 从 commit `a4072ec72e467307c0ae6e175df2b7f251fc6096` 构建并发布。
- `.github/workflows/release-linux-amd64.yml` 支持在 `main` 上手动验证，并在推送 `v1.0.2` tag 时创建 Release。
- annotated tag `v1.0.2`、tag Actions run 和 GitHub Release 均已完成并验证。

正式资产已从 GitHub Release 重新下载，并在 Linux 上通过 SHA256、解包结构、包内 manifest、ELF `--version` 和 secret scan。

`tz-server-1.0.2-linux-amd64.tar.gz` 是已编译服务端主包，`gramsrv-official-seed-1.0.2.tar.gz` 是独立的官方 Reaction + 贴纸素材包，二者必须一起下载并由 `SHA256SUMS.txt` 校验。Release 页面中的 `Source code (zip/tar.gz)` 是 GitHub 自动生成的源码快照，不是安装包。当前 `v1.0.2` 没有发布 gramsrv Docker image。

GitHub hosted Actions 的运行分钟数、cache 或 artifact 配额只影响新 run/候选产物，不影响用户直接下载已经发布的 Release 资产。

## 1.0.2 发布回填表

| 字段 | 当前值 |
|---|---|
| Release URL | <https://github.com/dayou0168/tz-server/releases/tag/v1.0.2> |
| Release tag | annotated `v1.0.2` |
| Release commit | `a4072ec72e467307c0ae6e175df2b7f251fc6096` |
| GitHub Actions run | <https://github.com/dayou0168/tz-server/actions/runs/29913581409>，attempt 2 成功 |
| Linux amd64 资产 | `tz-server-1.0.2-linux-amd64.tar.gz`，85,345,933 bytes，SHA256 `7dd575acf51d5ab9f7827113c9a14565d0a58f7803e3ae07e7bbba4632b52a9d` |
| 官方 seed 资产 | `gramsrv-official-seed-1.0.2.tar.gz`，25,472,562 bytes，SHA256 `d26e8cd555619a2f6ef90c660a8d10784bc629115be2c7df029548c56eb68951` |
| SHA256 文件 | `SHA256SUMS.txt`，202 bytes，SHA256 `7d5107a2ebf27065818188a5ea8e47570da187f77ab37fa3e2ea33afc098e567` |
| 发布时间 | `2026-07-22T11:06:35Z` |
| 测试服务器部署版本 | `1.0.2` / `a4072ec72e467307c0ae6e175df2b7f251fc6096` |

历史 1.0.1 包名、哈希和本地候选哈希不得替代以上正式 Release 值。

## Actions 应承担的发布职责

当前 workflow 承担以下职责：

1. 在 `main` 上接受 `workflow_dispatch` 候选验证，并在 `v1.0.2` tag 上构建正式 Release，记录完整 commit。
2. 使用 `go.mod` 声明的 Go 1.25.0 和满足 Vite 8 要求的 Node.js 构建 Admin Web。
3. 执行 `npm test`、`npm run build`、`go test ./...` 和必要的 PostgreSQL/Redis 集成测试。
4. 构建 Linux `gramsrv` 与 `gramsrv-admin`，在 Core 中写入 commit、branch/tag、tree state 和 UTC build time。
5. 打包许可证、README、CHANGELOG、docs、语言包和 migration；排除 `.env`、数据库 dump、RSA 私钥、token、secret、完整邀请 hash 与运行时 blob。
6. 生成资产的 SHA256 文件，并把资产和校验文件附加到同一个 GitHub Release。
7. 在干净 Linux 环境解包，验证文件清单、二进制启动、schema 96 和健康检查。

手动 run 只生成候选 artifact；只有 tag run 成功并创建 GitHub Release 后才算正式发布。

## Fork 后启用 Actions 与发布

仓库不依赖原维护者电脑、测试服务器目录、缓存或私有 artifact。Fork 后按以下步骤启用自己的发布链：

1. 在 fork 的 **Actions** 页启用 workflows。
2. 在 **Settings -> Actions -> General -> Workflow permissions** 选择 **Read and write permissions**。workflow 自身已声明 `contents: write`，tag run 需要该权限创建 Release 和上传资产。
3. 从 fork 的 `main` 打开 **Actions -> Release Linux amd64 -> Run workflow**，先执行 `workflow_dispatch`。该 run 只生成候选 artifact，不创建 Release。
4. 候选验证通过后，从同一已验证 commit 创建并推送 annotated tag `v1.0.2`。tag run 会创建 `v1.0.2` Release。

workflow 只读取 Git checkout 内的 `release-inputs/gramsrv-official-seed-1.0.2.tar.gz` 和对应 lock；seed 原字节、release 脚本、compose、systemd、Nginx、env 示例及安装/升级/回滚脚本都由 Git 跟踪。Fork 不需要访问 `dayou0168` 的本机路径、测试服务器、Telegram session 或重新抓取素材。

正式 Release 生成后，可从 fork 自己的 Release URL 下载并全新安装：

```bash
OWNER="your-github-name"
gh auth status
gh release download v1.0.2 -R "$OWNER/tz-server" \
  --pattern 'tz-server-1.0.2-linux-amd64.tar.gz' \
  --pattern 'gramsrv-official-seed-1.0.2.tar.gz' \
  --pattern 'SHA256SUMS.txt'
sha256sum -c SHA256SUMS.txt
mkdir tz-server-1.0.2-unpack
tar -xzf tz-server-1.0.2-linux-amd64.tar.gz -C tz-server-1.0.2-unpack
sudo tz-server-1.0.2-unpack/tz-server-1.0.2-linux-amd64/deploy/scripts/install.sh \
  --server-name chat.example.com \
  --advertise-ip 203.0.113.10 \
  --seed-archive "$PWD/gramsrv-official-seed-1.0.2.tar.gz"
```

将示例域名和 IP 替换为实际值；安装脚本会在目标机生成运行时 secrets，不从 fork 或发布包读取生产凭据。

## 下载与 SHA256 验证

在 GitHub Release 页面确认仓库、tag、commit 和资产来自同一发布后：

```bash
gh release view v1.0.2 -R dayou0168/tz-server
gh release download v1.0.2 -R dayou0168/tz-server \
  --pattern 'tz-server-1.0.2-linux-amd64.tar.gz' \
  --pattern 'gramsrv-official-seed-1.0.2.tar.gz' \
  --pattern 'SHA256SUMS.txt'
sha256sum -c SHA256SUMS.txt
```

Windows PowerShell 可计算单文件哈希：

```powershell
Get-FileHash -Algorithm SHA256 .\tz-server-1.0.2-linux-amd64.tar.gz
Get-FileHash -Algorithm SHA256 .\gramsrv-official-seed-1.0.2.tar.gz
```

计算值必须与 Release 中的校验文件逐字符一致。聊天消息、旧版本文档或本地候选包中的哈希都不能替代 Release 校验文件。

解包前后还要检查：

```bash
tar -tzf tz-server-1.0.2-linux-amd64.tar.gz
mkdir tz-server-1.0.2-verify
tar -xzf tz-server-1.0.2-linux-amd64.tar.gz -C tz-server-1.0.2-verify
(cd tz-server-1.0.2-verify/tz-server-1.0.2-linux-amd64 && sha256sum -c MANIFEST.sha256)
```

包内不得出现 `.env`、`server_rsa.pem`、数据库 dump、生产域名凭据、Admin token、session key、TURN secret 或完整邀请 hash。

## 从源码自行构建

没有正式 Release 时，可以从已确认 commit 自建，但必须标注为“本地构建”，不能冒充官方资产。完整命令见[安装文档的源码构建与开发运行](installation.zh-CN.md#b-从源码构建与开发运行)。仓库 Compose 只启动 PostgreSQL/Redis，不能启动 gramsrv 本体。

最低要求：

- checkout 到明确 tag 或完整 commit，工作树干净；
- 重建 Admin Web 后再构建 `gramsrv-admin`，确保嵌入的是当前 `dist`；
- 执行测试并保留结果；
- 对本地产物生成独立 SHA256；
- 部署记录写明源码 commit、构建主机、Go/Node 版本和 UTC 时间。

## 发布事实维护

后续维护只更新已经重新验证的事实：

- 本文回填表；
- [PROJECT_STATE.md](PROJECT_STATE.md) 的 GitHub 与部署状态；
- [CHANGELOG.md](../CHANGELOG.md) 的发布日期和 tag；
- [README.zh-CN.md](../README.zh-CN.md) 中的发布状态入口。
- [installation.zh-CN.md](installation.zh-CN.md) 和 [upgrade-rollback.zh-CN.md](upgrade-rollback.zh-CN.md) 的真实脚本参数与资产入口。

不需要改代码来完成这些事实回填，但必须重新执行相对链接、版本一致性、敏感信息和 `git diff --check` 验证。
