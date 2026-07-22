# 从 1.0.1 升级到 1.0.2 与回滚

本流程假设使用 `/opt/gramsrv/releases/<release-id>` 加 `/opt/gramsrv/current` 符号链接，并由 systemd 运行 Core 与 Admin。先阅读 [PROJECT_STATE.md](PROJECT_STATE.md)，确认发布工程已经给出真实 tag、资产名和 SHA256。

## 1. 风险摘要

- 1.0.2 最新 schema 为 `0096`，新 Core 首次启动会自动迁移。
- `0096` 允许 XLSX 导出并调整 worker 索引；它的 down migration 在数据库存在 XLSX 导出记录时会拒绝执行。
- 常规回滚应只回切二进制和 `current` 链接，保留 schema 96；不要默认执行数据库 down。
- Core 与 Admin 必须一起切换，避免旧 Admin 与新 API/导出格式混用。
- Reaction/贴纸 seed、RSA key、媒体 blob 和生产环境文件不属于版本目录，升级不得覆盖。

## 2. 升级前记录

```bash
date -u
readlink -f /opt/gramsrv/current
systemctl is-active gramsrv gramsrv-admin nginx
systemctl is-enabled gramsrv gramsrv-admin
ss -lntup | grep -E ':(2398|2399|2401|2600|12399|12400)\b'
journalctl -u gramsrv -n 100 --no-pager
```

记录当前二进制 SHA256、当前 Git commit/版本标签、schema 版本和防火墙边界。不要把环境文件内容输出到共享日志。

## 3. 备份

创建单次升级目录：

```bash
BACKUP=/var/backups/gramsrv/1.0.1-to-1.0.2-$(date -u +%Y%m%dT%H%M%SZ)
sudo install -d -m 0700 "$BACKUP"
sudo readlink -f /opt/gramsrv/current | sudo tee "$BACKUP/previous-release.txt" >/dev/null
sudo cp -a /etc/gramsrv "$BACKUP/etc-gramsrv"
sudo cp -a /var/lib/gramsrv/server_rsa.pem "$BACKUP/server_rsa.pem"
```

使用部署中的真实 DSN 或数据库容器执行 PostgreSQL 备份，不要猜密码：

```bash
sudo sh -c "docker exec <postgres-container> pg_dump -U <db-user> -d <db-name> -Fc > '$BACKUP/postgres.dump'"
sudo docker exec <redis-container> redis-cli BGSAVE
sudo sh -c "docker inspect <redis-container> --format '{{range .Mounts}}{{println .Source .Destination}}{{end}}' > '$BACKUP/redis-mounts.txt'"
```

另外备份 `/var/lib/gramsrv/blobs` 和真实 sticker seed。大目录可使用快照或 `rsync -a`; 备份完成后检查文件大小并生成私有 SHA256 清单。

## 4. 校验并预置 1.0.2

```bash
RELEASE_BASE=https://github.com/dayou0168/tz-server/releases/download/v1.0.2
curl -fLO "$RELEASE_BASE/tz-server-1.0.2-linux-amd64.tar.gz"
curl -fLO "$RELEASE_BASE/gramsrv-official-seed-1.0.2.tar.gz"
curl -fLO "$RELEASE_BASE/SHA256SUMS.txt"
sha256sum -c SHA256SUMS.txt
mkdir tz-server-1.0.2-unpack
tar -xzf tz-server-1.0.2-linux-amd64.tar.gz -C tz-server-1.0.2-unpack
test -x tz-server-1.0.2-unpack/tz-server-1.0.2-linux-amd64/bin/telesrv
test -x tz-server-1.0.2-unpack/tz-server-1.0.2-linux-amd64/bin/telesrv-admin
```

先审查新版本文档和配置差异。不得用包内 `.env` 覆盖 `/etc/gramsrv/gramsrv.env`，也不得覆盖 `/var/lib/gramsrv/server_rsa.pem`。

## 5. 原子切换

在短维护窗口内从解包目录执行发布包自带的升级脚本；它先备份现有 env 和 PostgreSQL，再安装新目录并原子切换 `current`，失败时恢复旧指针：

```bash
sudo tz-server-1.0.2-unpack/tz-server-1.0.2-linux-amd64/deploy/scripts/upgrade.sh \
  --seed-archive "$PWD/gramsrv-official-seed-1.0.2.tar.gz"
```

seed 是 1.0.2 的正式 Release 资产；升级机只需上传上述已校验文件，不需要 Telegram session 或重新抓取素材。升级后从日志和协议接口确认 `74/9/907/1814`。

`mv -Tf` 使 `current` 链接切换保持原子性。Core 先启动并完成 migration，Admin 后启动。

## 6. 升级验收

```bash
readlink -f /opt/gramsrv/current
systemctl is-active gramsrv gramsrv-admin nginx
journalctl -u gramsrv -u gramsrv-admin -n 200 --no-pager
curl --fail --silent http://127.0.0.1:2399/healthz
curl --fail --silent http://127.0.0.1:2401/healthz
curl --fail --silent https://chat.example.com/healthz
```

日志必须确认 `schema_version=96`、`schema_dirty=false`。随后做真实验收：

1. 两个隔离账号完成登录、实时消息和离线恢复。
2. 验证 Reaction/贴纸，且 seed 目录和 DB 计数符合真实输入。
3. Admin 登录、内部账号创建、密码重置和旧密码失效。
4. 私聊、账号维度私聊、群/频道 XLSX 导出可下载并能被表格软件打开。
5. Admin 记录展示发送方昵称与 `username`。
6. username/邀请富预览正常，头像隐私和无效头像返回符合预期。
7. 外部端口扫描确认数据库和内部 HTTP 端口未暴露。

群语音媒体 E2E 未经双账号真实媒体测试前仍保持未验证。

## 7. 二进制回滚

若 migration 已成功但应用验收失败，优先恢复旧 `current` 目标，不执行 down：

```bash
PREVIOUS=$(sudo cat "$BACKUP/previous-release.txt")
sudo systemctl stop gramsrv-admin gramsrv
sudo ln -sfn "$PREVIOUS" /opt/gramsrv/current.new
sudo mv -Tf /opt/gramsrv/current.new /opt/gramsrv/current
sudo systemctl start gramsrv
sudo systemctl start gramsrv-admin
```

再次检查服务、日志、schema、端口和真实登录。保留失败版本目录、journal 和数据库备份，供定位使用。

## 8. 数据库 down 风险

不要把 `deploy/migrations/0096_admin_export_xlsx.down.sql` 当成普通回滚命令：

- 只要 `admin_exports` 中存在任意 `format='xlsx'` 记录，down 会抛出异常并停止。
- 删除导出记录可能破坏审计链和排障证据。
- migration runner 在 Core 启动时执行 up，不会替你安全规划 down。
- 只有确认旧二进制无法在 schema 96 上运行、已有完整可恢复备份、审计负责人批准，并完成 XLSX 记录处置后，才考虑受控 down。

若必须恢复数据库，优先在隔离实例验证 `postgres.dump` 可还原，再安排停机恢复；不要在生产库上边试边改。

## 9. 完成条件

- `current` 指向已确认的 1.0.2 目录。
- Core、Admin、Nginx 和依赖均健康。
- schema 为 `96` 且非 dirty。
- 真实聊天、Admin、XLSX 和公开链接验收通过。
- 备份可定位、权限正确，临时文件已清理。
- [PROJECT_STATE.md](PROJECT_STATE.md) 已由发布/部署负责人回填最终 tag、commit、资产 SHA256 和部署事实。
