# 从 1.0.1/旧布局升级到 1.0.2 与回滚

当前正式版本是 [`v1.0.2`](https://github.com/dayou0168/tz-server/releases/tag/v1.0.2)。本流程只使用 Release 中的两个独立归档和统一校验文件：

- `tz-server-1.0.2-linux-amd64.tar.gz`：已编译 Linux 服务端主包，不是源码。
- `gramsrv-official-seed-1.0.2.tar.gz`：官方 Reaction + 贴纸素材包，不只是贴纸。
- `SHA256SUMS.txt`：同时校验主包和 seed。

新旧服务器都不需要 Telegram session，也不需要重新抓取 seed。GitHub hosted Actions 配额不影响下载已发布的 Release。媒体消息 blob 与 seed 素材不是同一类数据，升级前必须分别备份。

## 1. 先判断现有布局

```bash
sudo test -L /opt/gramsrv/current && echo managed || echo legacy
sudo readlink -f /opt/gramsrv/current || true
sudo test -f /etc/gramsrv/gramsrv.env && echo config-ok || true
sudo test -f /etc/gramsrv/deps.env && echo deps-config-ok || true
sudo test -f /opt/gramsrv/deps/docker-compose.yml && echo compose-ok || true
```

如果以下条件全部满足，直接走“受管 1.0.1 升级”：

- `/opt/gramsrv/current` 是指向旧版本目录的符号链接。
- `/etc/gramsrv/gramsrv.env` 和 `/etc/gramsrv/deps.env` 存在。
- `/opt/gramsrv/deps/docker-compose.yml` 中有名为 `postgres` 和 `redis` 的服务。
- systemd 服务名为 `gramsrv-deps.service`、`gramsrv.service`、`gramsrv-admin.service`。

`upgrade.sh` 没有旧布局自动迁移参数。它会在上述条件缺失时失败；不要编造 `--legacy`、`--from`、`--install-dir` 等参数。旧布局先按第 7 节归一化，或在新服务器按[全新安装](installation.zh-CN.md)迁移。

## 2. 升级前记录和容量检查

```bash
date -u
sudo readlink -f /opt/gramsrv/current
sudo systemctl is-active gramsrv-deps.service gramsrv.service gramsrv-admin.service nginx.service
sudo systemctl is-enabled gramsrv-deps.service gramsrv.service gramsrv-admin.service
sudo ss -lntup | grep -E ':(2398|2399|2401|2600|5432|6399|12399|12400)\b'
sudo journalctl -u gramsrv.service -n 100 --no-pager
df -h /opt/gramsrv /var/lib/gramsrv
```

记录当前版本、二进制 SHA256、`current` 目标、schema 和端口边界，但不要把 env 内容输出到共享日志。1.0.2 最新 schema 为 `0096`；Core 启动时自动执行 migration。

## 3. 下载、上传并校验

```bash
set -euo pipefail
mkdir -p tz-server-1.0.2-upgrade
cd tz-server-1.0.2-upgrade
gh auth status
gh release download v1.0.2 -R dayou0168/tz-server \
  --pattern 'tz-server-1.0.2-linux-amd64.tar.gz' \
  --pattern 'gramsrv-official-seed-1.0.2.tar.gz' \
  --pattern 'SHA256SUMS.txt'
sha256sum -c SHA256SUMS.txt
```

仓库当前是 private，执行下载的 GitHub 账号必须有读取权限。不要把 PAT 写入命令行或服务器日志；优先在已登录的本机下载后上传。

若在本机下载，再上传服务器：

```bash
ssh root@chat.example.com 'install -d -m 0700 /root/tz-server-1.0.2-upgrade'
scp tz-server-1.0.2-linux-amd64.tar.gz \
  gramsrv-official-seed-1.0.2.tar.gz \
  SHA256SUMS.txt \
  root@chat.example.com:/root/tz-server-1.0.2-upgrade/
```

服务器端必须再次执行 `sha256sum -c SHA256SUMS.txt`。`Source code (zip/tar.gz)` 是 GitHub 自动源码快照，不是升级输入。

## 4. 备份

升级脚本会自动创建 `/opt/gramsrv/backups/<UTC>-before-1.0.2/`，保存：

- 当前 `current` 目标；
- `/etc/gramsrv/gramsrv.env`；
- `/etc/gramsrv/deps.env`；
- PostgreSQL custom-format dump `gramsrv.dump`。

它不会替你备份 RSA、媒体 blob、seed、map tile、Redis volume 或外部存储。先做额外备份：

```bash
set -euo pipefail
BACKUP="/var/backups/gramsrv/1.0.1-to-1.0.2-$(date -u +%Y%m%dT%H%M%SZ)"
sudo install -d -m 0700 "$BACKUP"
sudo cp -a /etc/gramsrv "$BACKUP/etc-gramsrv"
sudo cp -a /var/lib/gramsrv/server_rsa.pem "$BACKUP/server_rsa.pem"
sudo tar -C /var/lib/gramsrv -czf "$BACKUP/seed-and-maptiles.tar.gz" sticker-seed maptiles
```

`/var/lib/gramsrv/blobs` 可能很大，使用磁盘快照、对象存储同步或 `rsync -a` 复制到另一块受控存储。不要把它误当作可由 seed 重建的数据。

要求 Redis 先落盘，再对其 Docker volume 或底层磁盘做快照：

```bash
sudo docker compose \
  --env-file /etc/gramsrv/deps.env \
  -f /opt/gramsrv/deps/docker-compose.yml \
  exec -T redis sh -c 'redis-cli -a "$REDIS_PASSWORD" --no-auth-warning BGSAVE'
```

验证备份文件非空、权限正确，并在隔离位置验证 PostgreSQL dump 可读取。不要在共享日志中打印数据库密码、Admin token、session key 或 TURN secret。

## 5. 受管 1.0.1 原子升级

在服务器解包：

```bash
set -euo pipefail
cd /root/tz-server-1.0.2-upgrade
sha256sum -c SHA256SUMS.txt
rm -rf unpack
mkdir unpack
tar -xzf tz-server-1.0.2-linux-amd64.tar.gz -C unpack
PACKAGE_DIR="$PWD/unpack/tz-server-1.0.2-linux-amd64"
test -x "$PACKAGE_DIR/bin/telesrv"
test -x "$PACKAGE_DIR/bin/telesrv-admin"
test -x "$PACKAGE_DIR/deploy/scripts/upgrade.sh"
```

执行包内升级脚本，并且必须传入已校验 seed：

```bash
sudo "$PACKAGE_DIR/deploy/scripts/upgrade.sh" \
  --seed-archive "$PWD/gramsrv-official-seed-1.0.2.tar.gz"
```

`upgrade.sh` 只支持 `--seed-archive`。它按以下顺序工作：

1. 记录旧 `current` 目标并备份 env。
2. 通过现有 Compose `postgres` 服务执行 `pg_dump -Fc`。
3. 把新包安装到不可变 release 目录。
4. 用 `current.new` + `mv -Tf` 原子切换 `/opt/gramsrv/current`。
5. 更新依赖 Compose 和 systemd unit，校验并安装 seed。
6. restart 依赖、Core、Admin，运行最多 180 秒的健康检查。

若 restart 或健康检查失败，脚本会自动把 `current` 恢复到旧目标并重启 Core/Admin；它不会自动逆转已经执行的数据库 migration。自动备份路径会保留在错误输出中。

## 6. 升级后验收

```bash
sudo readlink -f /opt/gramsrv/current
sudo systemctl is-active gramsrv-deps.service gramsrv.service gramsrv-admin.service nginx.service
sudo /opt/gramsrv/current/deploy/scripts/health-check.sh --wait 180
sudo journalctl -u gramsrv.service -u gramsrv-admin.service -n 250 --no-pager
curl --fail --silent http://127.0.0.1:2399/healthz
curl --fail --silent http://127.0.0.1:2401/healthz
curl --fail --silent --output /dev/null http://127.0.0.1:2600/
sudo ss -lntup | grep -E ':(2398|2399|2401|2600|5432|6399|12399|12400)\b'
```

包内健康脚本必须报告 `version=1.0.2 schema=96|false`。Core 日志中的官方 seed 统计必须为：

```text
reactions=74
sticker_sets=9
documents=907
blobs=1814
```

随后完成真实验收：

1. 两个隔离账号登录、实时消息和离线恢复。
2. Reaction 列表、9 个贴纸集和素材下载正常。
3. Admin 登录、内部账号创建、密码重置和旧密码失效。
4. 私聊、账号维度私聊、群/频道 XLSX 导出可下载并打开。
5. username/邀请富预览正常，头像隐私和无效头像响应符合预期。
6. 外部扫描确认 `2399/2401/2600/5432/6399` 未暴露。

群语音媒体需双账号真实测试，不能仅凭 UDP 端口监听判定通过。

## 7. 旧布局迁移

旧布局常见特征是二进制散放、systemd 直接指向固定文件、env 路径不同，或 PostgreSQL/Redis 不受 `/opt/gramsrv/deps/docker-compose.yml` 管理。先完成第 2 至 4 节的记录和备份。

### 可归一化的本机 Compose 布局

只有在现有依赖确实是本机 Compose，且服务名可稳定映射为 `postgres`/`redis` 时，才归一化后使用 `upgrade.sh`：

1. 把旧 Core/Admin 二进制所在目录整理为只读旧 release，确保存在 `<legacy-release>/bin/telesrv`、`<legacy-release>/bin/telesrv-admin` 以及可用于回切验收的 `<legacy-release>/deploy/scripts/health-check.sh` 和 `common.sh`。如果旧版本没有包式目录和健康脚本，不要伪造，改走并行迁移。
2. 把现有生产配置转换为 `/etc/gramsrv/gramsrv.env` 与 `/etc/gramsrv/deps.env`，保留真实 DSN、Redis 密码、RSA 路径、Admin secret、域名和公网 IP；不能换成示例值。
3. 把能够连接当前数据卷的 Compose 文件放到 `/opt/gramsrv/deps/docker-compose.yml`。禁止因为名称相似就新建空 volume。
4. 将 `/opt/gramsrv/current` 原子指向旧 release，先证明旧服务仍能从该目标运行。

示意命令中的路径必须替换为实际旧 release：

```bash
set -euo pipefail
LEGACY_RELEASE="/opt/gramsrv/releases/legacy-1.0.1"
test -x "$LEGACY_RELEASE/bin/telesrv"
test -x "$LEGACY_RELEASE/bin/telesrv-admin"
test -x "$LEGACY_RELEASE/deploy/scripts/health-check.sh"
test -f "$LEGACY_RELEASE/deploy/scripts/common.sh"
sudo install -d -m 0755 /opt/gramsrv/releases /opt/gramsrv/deps
sudo ln -sfn "$LEGACY_RELEASE" /opt/gramsrv/current.new
sudo mv -Tf /opt/gramsrv/current.new /opt/gramsrv/current
sudo test -f /etc/gramsrv/gramsrv.env
sudo test -f /etc/gramsrv/deps.env
sudo test -f /opt/gramsrv/deps/docker-compose.yml
```

在运行升级前，验证脚本将使用的同一 Compose 文件确实连接旧数据库：

```bash
sudo docker compose \
  --env-file /etc/gramsrv/deps.env \
  -f /opt/gramsrv/deps/docker-compose.yml \
  exec -T postgres sh -c 'pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

确认旧 Core/Admin 仍可运行和登录后，再执行第 5 节的 `upgrade.sh --seed-archive`。

### 外部数据库或无法归一化的布局

当前 `upgrade.sh` 固定通过 Compose 服务 `postgres` 创建 dump，因此不支持外部 PostgreSQL、自定义容器服务名或完全不同的目录布局。不要为了让脚本通过而临时指向空数据库。

这类部署应在新目录或新服务器按[全新安装](installation.zh-CN.md)建立 1.0.2 受管布局，再由 DBA 恢复已验证的 PostgreSQL 备份，迁移原 RSA 私钥、消息媒体 blob、seed 和必要配置；客户端切换前保持旧服务可回切。RSA 私钥必须沿用原文件，不能重新生成。完成后从第 6 节重新做全量验收。

## 8. 回滚

### 只回滚 release 指针

成功升级后若应用验收失败，优先使用包内脚本回到最近备份：

```bash
sudo /opt/gramsrv/current/deploy/scripts/rollback.sh
```

指定某次自动备份：

```bash
sudo /opt/gramsrv/current/deploy/scripts/rollback.sh \
  --backup /opt/gramsrv/backups/20260722T120000Z-before-1.0.2
```

`rollback.sh` 支持的参数只有 `--backup <目录>` 和 `--restore-database`。默认选择 `/opt/gramsrv/backups` 中按名称排序的最新目录。只回指针时保留 schema 96，随后重启 Core/Admin 并运行健康检查。

### 恢复数据库

只有确认旧二进制无法在 schema 96 上工作，并且已在隔离实例验证 dump 可恢复时，才执行：

```bash
sudo /opt/gramsrv/current/deploy/scripts/rollback.sh \
  --backup /opt/gramsrv/backups/20260722T120000Z-before-1.0.2 \
  --restore-database
```

该选项会停止 Core/Admin，并通过 `pg_restore --clean --if-exists` 改写数据库。它不会自动恢复 Redis、RSA、媒体 blob 或 seed。执行前必须确认备份目录、停机窗口和数据丢失边界。

`0096_admin_export_xlsx.down.sql` 在存在 `format='xlsx'` 的导出记录时会拒绝降级；不要把 migration down 当作常规回滚步骤，也不要为了通过 down 而删除审计记录。

## 9. 回滚后检查

```bash
sudo readlink -f /opt/gramsrv/current
sudo systemctl status gramsrv-deps.service gramsrv.service gramsrv-admin.service --no-pager
sudo journalctl -u gramsrv.service -u gramsrv-admin.service -n 200 --no-pager
sudo /opt/gramsrv/current/deploy/scripts/health-check.sh --wait 180
```

重新检查版本、schema、端口、登录、消息、Admin 和媒体；保留失败版本目录、journal、自动备份与额外离机备份，直到问题完成定位。
