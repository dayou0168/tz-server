# TZ/gramsrv 服务端项目状态

最后核验时间：2026-07-22（Asia/Shanghai）

本文件只记录可复核事实。发布工程和部署工程完成后应更新对应字段，不得预填候选哈希。

## 1. GitHub `main`

| 字段 | 已核验事实 |
|---|---|
| 仓库 | `dayou0168/tz-server`，private |
| 默认分支 | `main` |
| 远端 commit | `440fe4d1562922e7fdcbe34c3eea47a87d106d1f` |
| commit subject | `feat: add privacy-aware TZ link previews` |
| 最新 migration | `0096_admin_export_xlsx` |
| GitHub Actions | 1.0.2 候选包含 `release-linux-amd64.yml`；远端 run 待集成推送后验证 |
| GitHub Releases | 当前为空 |

`main` 中相对 1.0.1 snapshot 的四个直接提交为：

```text
b3bcbca fix redis password login challenge consumption
cd3aaec feat(admin): add readable XLSX chat exports
61ce08f feat(admin): improve chat exports and sender labels
440fe4d feat: add privacy-aware TZ link previews
```

文档模块从上述远端 `main` 创建独立 worktree，只允许修改 `README.md`、`README.zh-CN.md`、`CHANGELOG.md` 和 `docs/**`。

## 2. 测试服务器

最后一次完整部署验收记录来自 2026-07-21：

- 部署标签仍为 `1.0.1-440fe4d`，源码 commit 为 `440fe4d1562922e7fdcbe34c3eea47a87d106d1f`。
- `gramsrv.service`、`gramsrv-admin.service`、依赖服务和 Nginx 均为 active。
- 数据库状态为 schema `96`、dirty `false`。
- MTProto `2398/TCP` 为公开入口；Admin API、公开链接后端、PostgreSQL 和 Redis 未直接公网暴露。
- Admin 登录、预创建账号策略、密码重置、私聊/群聊 XLSX、发送方信息、软删除/物理清除、公开 username/邀请页面已完成真实验收。
- 内嵌 SFU/TURN 已启动并具备防火墙端口，但群语音媒体 E2E 没有完成最终双账号验收。

2026-07-22 的无凭据公网复核：公开站点 `/` 和 `/healthz` 均返回 HTTP 200，TLS 校验成功。该探针不能证明内部服务版本、数据库状态或群语音媒体 E2E。

测试服务器尚未被事实性地声明为“已部署 1.0.2”。发布/部署模块完成原子切换和验收前，必须保留这个区别。

## 3. 1.0.2 发布待回填

| 字段 | 状态 |
|---|---|
| Release URL | <https://github.com/dayou0168/tz-server/releases/tag/v1.0.2> |
| Release tag | `v1.0.2`，尚未创建 |
| Release commit | 待发布工程输出 |
| Actions run | 待发布工程输出 |
| Linux 资产名 | `tz-server-1.0.2-linux-amd64.tar.gz` |
| Seed 资产名 | `gramsrv-official-seed-1.0.2.tar.gz` |
| 校验资产名 | `SHA256SUMS.txt` |
| Release SHA256 | 待发布工程输出，禁止猜测 |
| 测试服务器部署版本 | 待部署工程输出 |
| 部署时间 | 待部署工程输出 |
| 原子切换结果 | 待部署工程输出 |
| 1.0.2 回滚点 | 待部署工程输出 |

发布工程回填时必须同时核对 [release.zh-CN.md](release.zh-CN.md)、[CHANGELOG.md](../CHANGELOG.md) 和中文首页中的版本状态。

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

- 1.0.2 GitHub Actions 构建、Release 资产和正式 SHA256：尚未产生。
- 测试服务器的 1.0.2 版本标签、最终二进制 SHA256和回滚点：等待部署工程。
- 群语音双账号真实媒体 E2E：未完成；仅有服务端实现、监听和信令证据。
- 新 Release 资产在全新 Linux 服务器上的从零安装：资产产生后需要复验。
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
