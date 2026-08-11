# TZ/gramsrv 服务端 1.0.6

`gramsrv` 是 TZ 1.0.6 的服务端，使用 Go 实现 MTProto 接入、聊天与同步、媒体、管理后台和内嵌通话基础设施。它是独立的非官方 Telegram-like backend，与 Telegram 官方及其团队没有关联。

[v1.0.6 Release](https://github.com/dayou0168/tz-server/releases/tag/v1.0.6) · [宝塔 Compose 一键安装](deploy/compose/BAOTA_INSTALL.zh-CN.md) · [中文完整安装教程](docs/installation.zh-CN.md) · [升级与回滚](docs/upgrade-rollback.zh-CN.md) · [English README](README.md) · [更新日志](CHANGELOG.md)

## 下载前先看

当前正式版本是 `v1.0.6`。Release 页面中的文件用途不同：
[English README](README.md) · [官网](https://telesrv.net) · [OwpenGram 客户端](https://owpengram.org/) · [讨论群](https://t.me/telesrv_chat) · [频道](https://t.me/telesrv)

| Release 项目 | 正确含义 |
|---|---|
| `tz-server-1.0.6-linux-amd64.tar.gz` | 已编译的 Linux amd64 服务端安装包，不是源码 |
| `gramsrv-official-seed-1.0.6.tar.gz` | 官方 Reaction + 贴纸素材包；内容复用并校验自 1.0.2 seed |
| `ghcr.io/dayou0168/tz-server:1.0.6` | 宝塔使用的 PostgreSQL、Redis、Core、Admin 全容器镜像 |
| `ghcr.io/dayou0168/tz-server:core-1.0.6` | 面向外置 PostgreSQL/Redis 的精简核心镜像 |
| `SHA256SUMS.txt` | 同时校验上述两个必须一起下载的独立文件 |
| `Source code (zip)` / `Source code (tar.gz)` | GitHub 自动生成的源码快照，不是 Linux 安装包 |

生产新服务器请下载主包、seed 和 `SHA256SUMS.txt`，校验后执行主包内的 `deploy/scripts/install.sh --seed-archive ...`。新服务器无需 Telegram session，也无需重新抓取 seed。GitHub hosted Actions 配额不影响直接下载已经发布的 Release。

seed 负责初始化 Reaction/贴纸 catalog 与素材；聊天中上传或产生的媒体消息存放在运行时 blob 目录，两者不是同一类数据，必须分别备份。完整命令见[中文安装教程](docs/installation.zh-CN.md)。

## 版本与边界

| 项目 | 当前文档事实 |
|---|---|
| 服务端版本 | `1.0.6` |
| 权威仓库 | `dayou0168/tz-server` |
| 默认分支 | `main` |
| 协议基线 | canonical Layer 228，exact Layer 225-228 compatibility profiles |
| 数据库 schema | 最新 migration `0175` |
| 匹配客户端 | canonical Layer 228，客户端精确兼容层 225-228；本次服务端同步不要求重新编译客户端 |
| 发布状态 | `v1.0.6` 由 GitHub Actions 构建发布，资产与 SHA256 见 [`v1.0.6` Release](https://github.com/dayou0168/tz-server/releases/tag/v1.0.6) |

本仓库包含服务端源码、已构建的 Admin Web 静态资源，以及 Git 跟踪的 1.0.2 锁定官方 seed 原包；Release 同时提供独立 seed 资产。仓库不包含生产凭据、私钥、完整邀请 hash 或 Telegram session。
## 客户端生态

`gramsrv` 是这一套生态里的 server 侧实现，而客户端项目会让自建
Telegram-compatible 网络更容易被真实用户体验和验证。

我们也推荐关注 [OwpenGram](https://owpengram.org/)。它是一个支持多服务器的
Telegram-style 客户端项目，可以在官方网络、私有自建服务器和社区节点之间切换。
OwpenGram 内置了对 `gramsrv` server 的兼容支持，适合希望用同一个客户端连接多个
Telegram-compatible server 的用户。

## 项目特性

## 组件

| 组件 | 入口 | 职责 |
|---|---|---|
| Core | `cmd/telesrv` | MTProto、RPC、实时 updates、媒体、公开链接、Admin 写 API、migration 与后台任务 |
| Admin | `cmd/telesrv-admin` | 管理后台 Web/BFF、账号与记录查询，并代理受保护的 Admin 写操作 |
| PostgreSQL | `deploy/docker-compose.yml` | 开发 Compose 中的持久依赖；不会启动 gramsrv 本体 |
| Redis | `deploy/docker-compose.yml` | 开发 Compose 中的易失态依赖；不会启动 gramsrv 本体 |
| Nginx | 运维侧配置 | HTTPS、公开链接和 Admin UI 反向代理；MTProto 2398 通常直接暴露 |
| TURN/SFU | Core 内嵌 | 私聊通话 relay 与群通话媒体转发；不是单独的第三方服务进程 |

## 1.0.2 功能与修复

以下均可在当前 `main` 源码中找到。这里区分“1.0.2 包含的能力”和“相对 1.0.1 的新增修复”，避免把既有能力写成全新功能。

| 范围 | 1.0.2 状态 |
|---|---|
| 内部账号与密码登录 | Admin 可预创建内部账号、设置初始密码、重置密码；生产默认 `precreated_only`，禁止客户端自由注册 |
| 密码挑战修复 | 修复 Redis 密码登录 challenge 被错误消费导致的重试失败 |
| 实时消息 | 在线 fan-out、durable updates、离线 `updates.getDifference` 恢复和多 session 投递 |
| Reaction 与贴纸 | Reaction/sticker catalog、recent/top/default reactions，以及锁定官方 seed 导入；新服务器不需要 Telegram session 或重新抓取素材 |
| Admin 记录管理 | 私聊与群/频道记录查看、按消息批量软删除、整段历史软删除，以及带二次确认的物理清除 |
| XLSX 导出 | 私聊、账号维度私聊和群/频道记录导出为可读 XLSX；migration `0096` 扩展导出格式 |
| 发送方信息 | Admin 列表与 XLSX 展示发送方昵称和 `username`，便于同名账号辨识 |
| 富预览与头像隐私 | 站内邀请链接和 username 链接生成富预览；头像读取遵循隐私规则，非法或无权访问时受控返回 |
| 内嵌 TURN/SFU | 默认提供 TURN/STUN 和群通话 SFU building blocks；群语音媒体 E2E 仍列为未完成验证范围 |
| 状态 | 功能 | 当前已实现 |
|---|---|---|
| ✅ | MTProto server 接入层 | TCP transport、RSA key exchange、auth key、加密 session、salt、ack/resend、bad message、RPC dispatch、canonical Layer 228，以及 sparse exact Layer 225-228 compatibility profiles。 |
| ✅ | 登录与账号 | 开发验证码登录、sign-in、sign-up、log-out、授权设备、账号设置、SRP/password 状态、email/passkey 相关路径。 |
| ✅ | 用户与联系人 | 用户资料、username、头像、联系人导入/搜索、block/privacy 状态、presence、last seen。 |
| ✅ | 会话与同步 | dialog list、置顶、手动未读、folders/filters、草稿、read boundary、durable updates、在线 fan-out、离线 difference 恢复。 |
| ✅ | Chatlists 与公开链接 | 聊天文件夹分享、chatlist invite links、加入/导入流程、撤销邀请处理、公开 username 落地页，以及统一公开链接落地页。 |
| ✅ | 私聊消息 | send、history、read receipts、edit、delete、forward、reply、富文本实体、媒体/相册消息、reactions、scheduled/TTL 相关路径。 |
| ✅ | 富文本消息 | Telegram Desktop rich text message、富文本内容转换、send/edit/scheduled 流程、dialog/history 投影，以及 memory/PostgreSQL 持久化。 |
| ✅ | AI 输入框与 ChatBot | 输入框改写/润色、默认和自定义 tone、addstyle 预览、本地与外部 provider 链、流式 `@ChatBot` 草稿回复、Business AI 回复钩子。 |
| ✅ | 消息翻译 | Telegram `messages.translateText`、provider-backed 批量翻译、peer 语言设置、单账号限流，以及默认不记录正文的日志策略。 |
| ✅ | 超级群与频道 | create、join、leave、邀请链接、成员、管理员、forum topics、关联讨论组 guest 访问、history、send/edit/delete/read、reactions、公开搜索和预览。 |
| ✅ | 媒体与文件 | upload、download、本地 blob 存储、照片、文档、缩略图、规范 GIFv 转换、外链媒体抓取、网页预览、地图缩略图缓存、用户/频道头像。 |
| ✅ | Stickers 与 Reactions | sticker/reaction catalog、seed 支持、saved GIFs、recent reactions、top reactions、default reactions、reaction moderation 相关路径。 |
| ✅ | Gifts 与 Stars | 动态 star gift catalog、后台导入、收藏品/唯一礼物升级流程、预付升级跟踪，以及本地 stars ledger 基础。 |
| ✅ | Stars 购买 Premium | 内置 `@premiumbot`、Layer 228 自购/赠送 invoice、原子 Stars 结算、到期 entitlement、退款，以及 Bot API `giftPremiumSubscription`。详见 [docs/premium-stars.md](docs/premium-stars.md)。 |
| ✅ | Bots 与 Mini Apps | bot 服务基础、callbacks、inline helpers、webview/mini-app 路径、适配 `python-telegram-bot` 等库的最小 Bot API gateway、持久化 `getUpdates` 投递队列和 demo 工具。 |
| ✅ | 通话与直播 | 私聊通话信令基础、group call 状态、RTMP live stream、定时视频通话、频道 `join_as` 身份、SFU/TURN building blocks、liveness 与 expiry worker。 |
| ✅ | 管理与运维 | Admin API/UI backend、PostgreSQL migrations、Redis 易失态、retention workers、pprof/debug hooks、load-test helpers。 |
| ✅ | Desktop、Android、iOS 与 Web 兼容 | Telegram Desktop 是第一目标，Android、iOS 与 Web 兼容路径也由同一套 server 持续覆盖。 |

完整变化见 [CHANGELOG.md](CHANGELOG.md)。Admin API 的冻结契约见 [docs/tz-admin-api-v1.md](docs/tz-admin-api-v1.md)。

## 端口

生产环境只公开实际需要的端口。PostgreSQL、Redis、Admin API 和后端公开链接监听应保持 loopback 或内网可达。

| 端口 | 协议 | 组件 | 建议暴露范围 |
|---:|---|---|---|
| `22` | TCP | SSH | 仅运维来源 |
| `80` / `443` | TCP | Nginx、HTTPS | 公网 |
| `2398` | TCP | MTProto | 公网客户端 |
| `2399` | TCP | Admin 写 API，生产示例值 | loopback；代码默认关闭 |
| `2401` | TCP | 公开链接后端，生产示例值 | loopback，经 Nginx 暴露 |
| `2600` | TCP | Admin Web UI | loopback，经 Nginx/VPN 暴露 |
| `12399` | UDP | 内嵌 SFU | 使用群通话时公网 |
| `12400` | UDP | 内嵌 TURN/STUN | 使用通话时公网 |
| `12500-12999` | UDP | TURN relay | 使用 TURN relay 时公网 |
| `2400` | TCP | RTMP ingest | 使用频道直播时按需开放 |
| `5432` | TCP | PostgreSQL | loopback/容器网络 |
| `6399` | TCP | Redis 宿主映射 | loopback/容器网络 |

完整参数和端口约束见[中文配置参数手册](docs/configuration.zh-CN.md)。

## 仓库结构

```text
cmd/telesrv/                 Core 启动入口
cmd/telesrv-admin/           Admin backend 与嵌入式 Web UI
cmd/telesrv-admin/web/       React/Vite 管理后台源码与 dist
deploy/docker-compose.yml    开发/单机 PostgreSQL 与 Redis
deploy/migrations/           PostgreSQL migrations，当前到 0096
data/langpack/               随源码提供的语言包 seed
internal/admin*/             管理服务与 API
internal/app/                领域服务
internal/mtprotoedge/        MTProto transport、auth key 与 session
internal/rpc/                TL router 和兼容 handlers
internal/store/              PostgreSQL、Redis 与 memory stores
internal/sfu/                内嵌群通话 SFU
internal/turnsrv/            内嵌 TURN/STUN
docs/                        配置、安装、升级、发布、接管与 API 文档
```

## 快速开始

### A. 生产安装（推荐）

Linux amd64 生产环境使用 [`v1.0.2` Release](https://github.com/dayou0168/tz-server/releases/tag/v1.0.2) 的已编译主包、官方 seed 和 `SHA256SUMS.txt`。完整流程包含下载校验、`scp`、`install.sh --seed-archive`、systemd、Nginx、HTTPS、Admin、账号创建和验收，见[中文完整安装教程](docs/installation.zh-CN.md)。

### B. 源码构建/开发运行

[`go.mod`](go.mod) 声明最低 Go `1.25.0`。Docker Engine/Desktop + Compose v2 只启动 PostgreSQL 和 Redis；当前 `v1.0.2` 未发布 gramsrv Docker image。

Windows PowerShell：

```powershell
git clone https://github.com/dayou0168/tz-server.git
Set-Location tz-server
git checkout v1.0.2
docker compose -f deploy/docker-compose.yml up -d
Copy-Item .env.example .env
go build -o bin/gramsrv.exe ./cmd/telesrv
.\bin\gramsrv.exe
```

Linux/macOS：

```bash
git clone https://github.com/dayou0168/tz-server.git
cd tz-server
git checkout v1.0.2
docker compose -f deploy/docker-compose.yml up -d
cp .env.example .env
go build -o bin/gramsrv ./cmd/telesrv
./bin/gramsrv
```

源码方式从仓库根目录运行时，RSA 默认生成到 `data/server_rsa.pem`；生产 Release 则固定为 `/var/lib/gramsrv/server_rsa.pem`。Core 会先执行 migrations、导入语言包和可选 Reaction/贴纸 seed、启动后台 worker，最后监听 `0.0.0.0:2398`。`.env.example` 只适合开发。

Admin 是独立进程，需单独构建和启动；它与 Core 从同一 `.env`、`TELESRV_CONFIG` 或进程环境读取配置：

```bash
go build -o bin/gramsrv-admin ./cmd/telesrv-admin
./bin/gramsrv-admin
```

只有修改 Admin Web 源码时，才需要 Node.js 22.12.0+ 并在 Go 构建前运行 `npm --prefix cmd/telesrv-admin/web ci` 和 `npm --prefix cmd/telesrv-admin/web run build`。只构建 Go 服务端不需要 OpenSSL；生产安装脚本生成运行 secrets 时需要 OpenSSL。配套 Telegram Desktop 客户端是另一个仓库/流程，见 [`dayou0168/tz-desktop`](https://github.com/dayou0168/tz-desktop)。

Admin 至少需要以下配置，Core 与 Admin 必须共享同一 API token：

```env
TELESRV_REGISTRATION_MODE=precreated_only
TELESRV_ADMIN_API_ADDR=127.0.0.1:2399
TELESRV_ADMIN_API_TOKEN=<独立随机值>
TELESRV_ADMIN_UI_ADDR=127.0.0.1:2600
TELESRV_ADMIN_UI_PASSWORD=<独立强密码>
TELESRV_ADMIN_SESSION_KEY=<至少32字节随机值>
```

Windows/macOS 源码方式仅用于开发和验证；生产仍使用 Linux Release、systemd、Nginx 和 HTTPS。

### C. Docker 仅提供依赖

`deploy/docker-compose.yml` 是旧的本地开发依赖，只启动 `postgres` 和 `redis`。生产全容器方案位于 `deploy/compose/`，从 `ghcr.io/dayou0168/tz-server` 拉取同一镜像运行 Core/Admin，并由同一个 Compose 管理 PostgreSQL 17 和 Redis 7。

## 运维文档

- [全新 Linux 安装](docs/installation.zh-CN.md)：PostgreSQL、Redis、Core、Admin、Nginx、systemd、HTTPS、seed、migration 和健康检查。
- [1.0.1 升级到 1.0.2 与回滚](docs/upgrade-rollback.zh-CN.md)：备份、原子切换、验证和数据库 down 风险。
- [GitHub Actions 与 Release 资产](docs/release.zh-CN.md)：当前发布状态、SHA256 验证和源码构建。
- [管理后台操作说明](docs/admin-guide.zh-CN.md)：账号、密码、记录、删除、物理清除和 XLSX。
- [接管手册](docs/TAKEOVER.md)：新电脑和新服务器的最短接管路径。
- [当前项目状态](docs/PROJECT_STATE.md)：GitHub `main`、Release、测试服务器和未验证范围。
- [Admin API v1](docs/tz-admin-api-v1.md)：冻结的写操作契约。
- [完整配置参数](docs/configuration.zh-CN.md)：所有环境变量及默认值。
- [生产全容器部署](deploy/compose/README.zh-CN.md)：宝塔 Docker、完整 Compose、旧 RSA 密钥、备份与升级。
- [宝塔单文件 Compose 安装](deploy/compose/BAOTA_INSTALL.zh-CN.md)：上传旧私钥后，直接粘贴 YAML 安装。

## 安全底线

- 不提交 `.env`、数据库 dump、`server_rsa.pem`、Admin token、session key、TURN secret 或完整邀请 hash。
- 不把 `2399`、`2401`、`2600`、`5432`、`6399` 直接暴露到公网。
- 管理删除先 preview，再 execute；物理清除不可逆，执行前必须完成数据库备份。
- 生产保持 `TELESRV_REGISTRATION_MODE=precreated_only`，不要启用开放注册。
- 发布资产只信任 GitHub Release 页面中的 `SHA256SUMS.txt`，不要从聊天记录复制未知哈希。

## License

上游 `gramsrv` 代码使用 [Apache License 2.0](LICENSE)。私有 TZ 分发、品牌和配套客户端的授权边界以各自仓库与发布说明为准。
