# TZ/gramsrv 服务端更新日志

本文件记录 TZ 私有分发的服务端变化。上游通用能力仍以源码和 README 为准。

## 1.0.8 - 2026-08-13

- 管理后台官方礼物资源库新增多选、全选筛选结果和批量导入，实时显示处理进度并保留失败项目供一键重试。
- 礼物目录接口公开当前版本的官方礼物来源 ID，批量导入会自动识别并跳过已经导入的礼物，避免重复创建。
- Release 附带一次性完整官方礼物快照 `official-gifts-1.0.8.tar.gz`，部署后无需再次登录 Telegram 下载礼物资源。
- 发布 `ghcr.io/dayou0168/tz-server:1.0.8` 与 `ghcr.io/dayou0168/tz-server:core-1.0.8`。

## 1.0.7 - 2026-08-12

- 同步 `iamxvbaba/gramsrv` 新增的完整用户屏蔽投影、TDLib 频道创建映射、频道 pts 初始化和网页预览收敛修复，同时保留 TZ 公开链接预览与账号密码等差异化功能。
- 新增 Firebase 移动端同步通知服务端支持；未配置 Firebase 时保持原有无 Google 部署方式。
- 数据库迁移基线升级到 `0180_mobile_push_devices`。
- 修复官方礼物快照在全容器部署中缺失的问题，镜像内提供 `giftfetch`，并将礼物目录和登录会话持久化到数据卷。
- 完整保留 NFT 用户名与收藏号码的协议投影、后台铸造、转移、撤销和删除路径，并加入正式回归测试。
- 将客户端可见的旧 `Telesrv`/`Telegram` 品牌文字统一投影为 `TZ`，提升语言包版本以刷新已安装客户端缓存，同时保留域名和协议标识不被误改。
- 发布 `ghcr.io/dayou0168/tz-server:1.0.7` 与 `ghcr.io/dayou0168/tz-server:core-1.0.7`。

## 1.0.6 - 2026-08-11

- 同步 `iamxvbaba/gramsrv` 最新主线到提交 `647750b5cea30033e872810dfd4d88c24ca8d190`，协议层仍为 Layer 228，并保持 225-228 精确兼容配置。
- 新增并完善私密聊天、媒体搜索、频道统计、Premium/Stars、收藏用户名与号码、验证徽章、系统广播、GIF 目录、对象存储和更新服务。
- 保留 TZ 差异化功能：预创建账号加登录密码、后台创建与重置密码、未登录账号列表、聊天记录管理与 XLSX 导出、固定 DC2、私有 RSA、宝塔全容器部署及 `tg.tianze8.cc` 公开链接。
- 公开 `/.well-known/assetlinks.json`，使 `com.tianze.tz` 能验证 Android App Links。
- 数据库迁移基线升级到 `0179`；兼容 TZ 旧版 `0093-0096` 迁移编号，升级前必须备份数据库和 RSA 密钥。
- 发布 `ghcr.io/dayou0168/tz-server:1.0.6` 与 `ghcr.io/dayou0168/tz-server:core-1.0.6`。

## 1.0.5 - 2026-08-10

- 修复宝塔全容器部署未设置 TZ App Scheme 的问题；公开邀请页现在生成 `tz://` 深度链接，不再生成无人注册的 `telesrv://` 链接。
- 将 MTProto 通信域名与公开链接域名拆分为 `SERVER_NAME` 和 `PUBLIC_HOST`；正式模板分别使用 `tztg.tianze8.cc` 与 `tg.tianze8.cc`。
- 发布 `ghcr.io/dayou0168/tz-server:1.0.5` 和 `ghcr.io/dayou0168/tz-server:core-1.0.5` 版本镜像。

## 1.0.4 - 2026-08-10

- 修复 Admin 账号列表遗漏“已创建但从未登录”账号的问题；此类账号显示为 0 台设备、从未活跃。
- 为 Android 与 iOS 客户端增加登录密码修改协议，校验旧密码后使用 Argon2id 保存新密码；该密码独立于 Telegram 两步验证。
- 补齐语言包复数字符串缺失形式，修复联系人资料页中共享图片、视频、文件、链接、GIF 和共同群组只有图标、没有数量文字的问题。
- 发布宝塔全容器镜像 `ghcr.io/dayou0168/tz-server:1.0.4`，以及精简核心镜像 `ghcr.io/dayou0168/tz-server:core-1.0.4`；正式部署不再依赖 `latest` 或候选分支标签。
- 1.0.4 发布包复用内容未变化且经过原哈希锁校验的 1.0.2 官方媒体 seed，并以 1.0.4 资产文件名发布。

## 1.0.2 - 2026-07-22

tag `v1.0.2` 已从 commit `a4072ec72e467307c0ae6e175df2b7f251fc6096` 发布到 <https://github.com/dayou0168/tz-server/releases/tag/v1.0.2>。正式 Actions run 为 <https://github.com/dayou0168/tz-server/actions/runs/29913581409>；三项资产及最终 SHA256 见 [docs/release.zh-CN.md](docs/release.zh-CN.md)。

### 相对 1.0.1 的新增与修复

- 修复 Redis 密码登录 challenge 的消费顺序，避免失败验证过早使一次性 challenge 失效。
- 新增私聊、账号维度私聊和群/频道记录的 XLSX 导出；工作簿使用可读表头并保留结构化发送方信息。
- Admin 记录页与导出补充发送方昵称和 `username`，减少同名账号误判。
- 新增 TZ 站内邀请链接与 username 的富预览，并在头像返回路径应用隐私规则和受控 404。
- 数据库 schema 增至 `0096`，允许 `admin_exports.format` 使用 `xlsx` 并扩展导出 worker 索引。

### 1.0.2 集成能力

- 内部账号由 Admin 预创建，可设置初始密码并执行密码重置。
- 生产默认 `TELESRV_REGISTRATION_MODE=precreated_only`，客户端自由注册被禁止。
- 支持在线实时 fan-out、durable updates、离线 `updates.getDifference` 恢复。
- 支持 Reaction、贴纸 catalog 和真实 seed 导入；不随仓库伪造或补齐外部素材。
- Admin 支持私聊和群/频道记录查看、批量软删除、历史软删除与不可逆物理清除。
- Core 内嵌 TURN/STUN 与 SFU building blocks；群语音媒体 E2E 尚未作为 1.0.2 发布验收事实确认。

### 数据库

- `0094`：内部账号登录密码状态。
- `0095`：账号维度私聊记录与分块导出。
- `0096`：XLSX 导出格式和 worker 索引。
- `0096 down` 在存在 `format='xlsx'` 的导出记录时会主动报错并拒绝降级。

### 升级提示

- 升级前同时备份 PostgreSQL、Redis 持久卷、媒体/seed 数据、RSA key 和环境文件。
- 新 Core 首次启动会自动执行 migration；日志必须出现 `schema_version=96` 且 `schema_dirty=false`。
- 优先做二进制/符号链接回滚，不要把数据库 down 当作常规回滚步骤。
- 详细流程见 [docs/upgrade-rollback.zh-CN.md](docs/upgrade-rollback.zh-CN.md)。

## 1.0.1 - 2026-07-21 基线

- 建立 TZ/gramsrv 服务端源码快照与匹配客户端发布边界。
- 集成内部账号、实时消息、Admin 记录管理、Reaction/贴纸 seed 和公开链接基础能力。
- 测试服务器最后一次 1.0.1 验收已达到 schema 96；部署事实与源码版本标签必须分开理解，见 [docs/PROJECT_STATE.md](docs/PROJECT_STATE.md)。
