# TZ/gramsrv 服务端接管手册

目标：新电脑或新服务器只依赖 GitHub 仓库文档，就能判断当前事实、恢复开发环境、部署 1.0.2，并且不接触未授权凭据。

## 1. 阅读顺序

1. [PROJECT_STATE.md](PROJECT_STATE.md)：当前 GitHub `main`、测试服务器和待回填事实。
2. [README.zh-CN.md](../README.zh-CN.md)：组件、功能、端口、结构和快速开始。
3. [CHANGELOG.md](../CHANGELOG.md)：1.0.2 范围与 migration 风险。
4. [installation.zh-CN.md](installation.zh-CN.md)：新服务器安装。
5. [upgrade-rollback.zh-CN.md](upgrade-rollback.zh-CN.md)：1.0.1 升级和回滚。
6. [admin-guide.zh-CN.md](admin-guide.zh-CN.md)与 [tz-admin-api-v1.md](tz-admin-api-v1.md)：管理操作和冻结 API。
7. [configuration.zh-CN.md](configuration.zh-CN.md)：完整环境变量。
8. [release.zh-CN.md](release.zh-CN.md)：Release 资产和 SHA256。

## 2. 新电脑接管

```bash
gh auth status
git clone https://github.com/dayou0168/tz-server.git
cd tz-server
git remote -v
git fetch origin main --prune
git branch --show-current
git rev-parse HEAD
git status --short --branch
git log -5 --oneline --decorate
```

核对 `origin`、默认分支和 [PROJECT_STATE.md](PROJECT_STATE.md) 中的远端事实。若 GitHub `main` 已推进，以实时远端为准并更新项目状态，不要继续使用旧 commit 作为“当前”。

本地开发：

```bash
docker compose -f deploy/docker-compose.yml up -d
cp .env.example .env
go test ./...
go build -o bin/gramsrv ./cmd/telesrv
```

`.env.example` 仅是开发模板。不要从旧电脑复制未知 `.env`；生产凭据应从组织认可的 secret 交接渠道重新下发。

## 3. 新服务器接管

先做只读检查：

```bash
hostnamectl
timedatectl
systemctl status gramsrv gramsrv-admin nginx --no-pager
systemctl cat gramsrv gramsrv-admin
readlink -f /opt/gramsrv/current
ss -lntup
journalctl -u gramsrv -u gramsrv-admin -n 200 --no-pager
```

不要在首次登录时重装、清库、重建 RSA key 或执行 migration down。先确认：

- 当前版本目录和二进制 SHA256；
- schema version/dirty 状态；
- PostgreSQL/Redis 的真实运行方式和数据卷；
- `/etc/gramsrv/gramsrv.env` 的存在、owner 和 `0600` 权限，只记录变量名，不输出值；
- `/var/lib/gramsrv/server_rsa.pem`、blob 和 seed 的备份状态；
- Nginx、证书、防火墙和云安全组；
- 最近一次可恢复备份及恢复演练记录。

确认后按[全新安装](installation.zh-CN.md)补齐缺失组件，或按[升级与回滚](upgrade-rollback.zh-CN.md)执行版本切换。

## 4. GitHub 与发布接管

```bash
gh repo view dayou0168/tz-server --json defaultBranchRef,isPrivate,url
gh workflow list -R dayou0168/tz-server --all
gh release list -R dayou0168/tz-server --limit 20
```

1.0.2 候选已包含 `release-linux-amd64.yml`；Release 发布前仍为空。先核对运行 commit、tag、三个固定资产和 `SHA256SUMS.txt`，再更新 [release.zh-CN.md](release.zh-CN.md) 与 [PROJECT_STATE.md](PROJECT_STATE.md)。

发布和部署是两个状态：GitHub Release 已存在，不代表测试服务器或生产已经切换；服务器已部署候选包，也不代表 GitHub 已正式发布。

## 5. 最短验收清单

- Git：远端、`main`、commit、工作树状态明确。
- 依赖：PostgreSQL、Redis 健康，端口未公网暴露。
- Core：2398 监听，日志无 migration dirty、panic 或持续 internal error。
- Admin：登录、内部账号创建、密码重置、记录查看、XLSX、软删除 preview 可用。
- 消息：两账号实时收发、离线恢复、Reaction/贴纸符合真实 seed。
- 公开链接：username/邀请富预览、头像隐私和 HTTPS 正常。
- 通话：TURN/SFU 监听不等于媒体 E2E；双账号群语音媒体未验证前必须明确保留该状态。
- 回滚：旧 release 目录、数据库备份和 `current` 回切步骤可用。

## 6. 敏感信息边界

GitHub 文档和接管报告不得包含：

- SSH/数据库/Admin/SMTP/AI provider 凭据；
- `.env` 全文、私钥、cookie、token、session key、TURN secret；
- 测试账号密码、手机号、消息正文；
- 完整邀请 hash 或可直接加入的私密链接；
- 未经授权的公网服务器 IP。

允许记录变量名、端口、域名、commit、schema、服务状态和经过确认的 Release SHA256。需要传递 secret 时使用组织认可的 secret manager 或一次性安全渠道，不使用 Git、Issue、PR 或聊天正文。

## 7. 接管完成报告

最终报告保持简洁且可验证：

```text
GitHub main: <commit>
Release: <tag/未发布>
部署版本: <version+commit/未部署>
schema: <version, dirty>
服务: <core/admin/deps/nginx>
公网边界: <仅列端口，不列未授权 IP>
验收: <登录/消息/Admin/XLSX/公开链接>
未验证: <例如群语音媒体 E2E>
回滚: <备份与旧版本是否可用>
```

不要用“应该”“大概”补齐缺失字段；没有证据的项写“待验证”。
