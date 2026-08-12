# TZ/gramsrv 服务端项目状态

最后核验时间：2026-07-22（Asia/Shanghai）

本文件只记录可复核事实。以下发布、部署和哈希均已在 2026-07-22 实际验证。

## 1. GitHub `main`

| 字段 | 已核验事实 |
|---|---|
| 仓库 | `dayou0168/tz-server`，private |
| 默认分支 | `main` |
| 远端 commit | `a4072ec72e467307c0ae6e175df2b7f251fc6096` |
| commit subject | `ci: preserve candidates when artifact quota is full` |
| 最新 migration | `0180_mobile_push_devices` |
| GitHub Actions | `release-linux-amd64.yml` tag run [29913581409](https://github.com/dayou0168/tz-server/actions/runs/29913581409) 成功 |
| GitHub Releases | [`v1.0.2`](https://github.com/dayou0168/tz-server/releases/tag/v1.0.2) 已发布 |

`main` 中相对旧远端 `440fe4d` 的 1.0.2 集成提交为：

```text
9fe7b6e release: prepare tz-server 1.0.2
91dd260 docs: prepare TZ server 1.0.2 takeover guide
498356f release: finalize self-contained 1.0.2 candidate
e3760bf fix(release): keep repeated builds reproducible
92fe4e3 test(release): verify packaged binary versions
b1efc57 ci: support isolated release runner
a4072ec ci: preserve candidates when artifact quota is full
```

## 2. 测试服务器

2026-07-22 已完成 1.0.2 原子升级、真实 E2E 和重启复验：

- 部署目录为 `/opt/gramsrv/releases/1.0.2-a4072ec72e46`，源码 commit 为 `a4072ec72e467307c0ae6e175df2b7f251fc6096`；Core/Admin `--version` 均为 `1.0.2`。
- `gramsrv.service`、`gramsrv-admin.service`、依赖服务和 Nginx 均为 active。
- 数据库状态为 schema `96`、dirty `false`。
- MTProto `2398/TCP` 和现状 Admin UI `2600/TCP` 可达；Admin API `2399`、公开链接后端 `2401`、PostgreSQL `5432` 和 Redis `6399` 保持 loopback。
- Admin 登录、账号/密码 MTProto 登录、私聊/群聊记录、发送方昵称/username、三类 XLSX、媒体占位、软删除/物理清除、公开 username/邀请页面均以隔离数据完成真实 E2E，并已清理夹具。
- 官方 seed 在已部署目录和数据库中精确对应 `74/9/907/1814`；Reaction/贴纸 RPC 与协议文件下载已通过。
- SFU `12399/UDP`、TURN `12400/UDP` 和 relay `12500-12999/UDP` 配置有效；TURN STUN binding 探测通过。群语音媒体 E2E 未实际执行，不宣称通过。
- 回滚备份为 `/opt/gramsrv/backups/tz-1.0.2-a4072ec72e46-predeploy-20260722T101706Z`，含旧二进制、配置、PG dump、哈希和 `rollback.sh`。

## 3. 1.0.2 正式发布

| 字段 | 状态 |
|---|---|
| Release URL | <https://github.com/dayou0168/tz-server/releases/tag/v1.0.2> |
| Release tag | annotated `v1.0.2` |
| Release commit | `a4072ec72e467307c0ae6e175df2b7f251fc6096` |
| Actions run | [29913581409](https://github.com/dayou0168/tz-server/actions/runs/29913581409)，attempt 2 成功 |
| Linux 资产 | `tz-server-1.0.2-linux-amd64.tar.gz`，85,345,933 bytes，SHA256 `7dd575acf51d5ab9f7827113c9a14565d0a58f7803e3ae07e7bbba4632b52a9d` |
| Seed 资产 | `gramsrv-official-seed-1.0.2.tar.gz`，25,472,562 bytes，SHA256 `d26e8cd555619a2f6ef90c660a8d10784bc629115be2c7df029548c56eb68951` |
| 校验资产 | `SHA256SUMS.txt`，202 bytes，SHA256 `7d5107a2ebf27065818188a5ea8e47570da187f77ab37fa3e2ea33afc098e567` |
| 测试服务器部署版本 | `1.0.2` / `a4072ec72e467307c0ae6e175df2b7f251fc6096` |
| 原子切换结果 | 成功，重启复验成功 |
| 1.0.2 回滚点 | `/opt/gramsrv/backups/tz-1.0.2-a4072ec72e46-predeploy-20260722T101706Z` |

三项 Release 资产已从 GitHub 重新下载，在 Linux 上通过校验、解包、ELF `--version` 和 secret scan。

## 4. 已验证范围

- 内部账号创建、密码登录与密码重置。
- `precreated_only` 注册策略，自由注册关闭。
- 实时消息、离线 difference 恢复和多 session 基础。
- Reaction/贴纸服务端能力与真实 seed 导入路径。
- Admin 私聊/群聊记录、批量软删除和物理清除。
- 私聊、账号维度私聊和群/频道 XLSX。
- 发送方昵称与 `username`。
- username/邀请富预览和头像隐私路径。
- Admin 与公开页面浏览器渲染。

## 5. 未验证或需重新验证

- 群语音双账号真实媒体 E2E：未完成；仅有服务端实现、监听和信令证据。
- 新 Release 资产在另一台全新 Linux 主机上的完整从零安装：尚未单独执行；干净 checkout/archive、自包含 workflow/build/install 输入已验证。
- 匹配 Windows 客户端 1.0.2 的最终 Release 与服务端成对发布状态：由客户端/发布模块确认。

## 6. 安全说明

本文件故意不包含服务器 IP、SSH 用户、数据库 DSN、测试账号、密码、token、session key、TURN secret、私钥、消息正文或完整邀请 hash。接管人应从受控 secret 渠道获取权限，并按 [TAKEOVER.md](TAKEOVER.md) 做只读预检。

## 7. 下一位接管者的第一组命令

```bash
git remote -v
git fetch origin main --prune
git log -1 --format='%H %cI %s' origin/main
git status --short --branch
gh workflow list -R dayou0168/tz-server --all
gh release list -R dayou0168/tz-server --limit 20
```

若结果与本文件不同，先更新事实，再继续发布或部署；不要让旧状态覆盖实时 GitHub 结果。
