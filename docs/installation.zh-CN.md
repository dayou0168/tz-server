# TZ/gramsrv 1.0.2 全新 Linux 安装

本文用于一台全新 Linux 服务器。示例采用 systemd、Nginx，以及 Docker Compose 中的 PostgreSQL 17 和 Redis 7。域名、用户、目录和 secret 都是占位符，执行前必须替换。

## 1. 前置要求

- x86_64 Linux，具备 systemd；Ubuntu 24.04 或 Debian 12 一类的当前发行版均可。
- root 或 sudo 权限、可解析的域名、开放的 `80/443/TCP` 与 `2398/TCP`。
- Docker Engine + Compose v2、Nginx、Certbot、Git、curl、OpenSSL、tar、`sha256sum`、ffmpeg。
- 从源码构建时额外需要 Go `1.25`，以及 Node.js `^20.19.0` 或 `>=22.12.0`。
- 使用群通话时开放 `12399/UDP`、`12400/UDP` 和 `12500-12999/UDP`；不使用时可关闭对应功能和端口。

生产目录建议：

```text
/opt/gramsrv/releases/<release-id>/   不可变版本目录
/opt/gramsrv/current                  指向当前版本的符号链接
/var/lib/gramsrv/                     RSA、blob、seed 与运行数据
/etc/gramsrv/gramsrv.env              生产环境变量，权限 0600
/var/backups/gramsrv/                 数据库和部署备份
```

## 2. 创建服务账号与目录

```bash
sudo useradd --system --home /var/lib/gramsrv --shell /usr/sbin/nologin gramsrv
sudo install -d -o gramsrv -g gramsrv /var/lib/gramsrv/{blobs,sticker-seed}
sudo install -d -o root -g root /opt/gramsrv/releases /var/backups/gramsrv
sudo install -d -o root -g gramsrv -m 0750 /etc/gramsrv
```

不要重新生成或覆盖旧服务器的 `server_rsa.pem`。迁移服务器时必须把它作为受保护数据一同转移，否则已匹配该公钥的客户端无法继续握手。

## 3. 安装 PostgreSQL 与 Redis

仓库的 [`deploy/docker-compose.yml`](../deploy/docker-compose.yml) 面向本地开发，默认把数据库端口映射到宿主机所有接口。生产建议在服务器上创建只绑定 loopback 的 override：

```yaml
# /opt/gramsrv/deps.compose.yml
services:
  postgres:
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_DB: gramsrv
      POSTGRES_USER: gramsrv
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      TZ: UTC
    ports:
      - "127.0.0.1:5432:5432"
    volumes:
      - gramsrv-pgdata:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U gramsrv -d gramsrv"]
      interval: 5s
      timeout: 3s
      retries: 20
  redis:
    image: redis:7-alpine
    restart: unless-stopped
    command: ["redis-server", "--appendonly", "yes"]
    ports:
      - "127.0.0.1:6399:6379"
    volumes:
      - gramsrv-redisdata:/data
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 20
volumes:
  gramsrv-pgdata:
  gramsrv-redisdata:
```

把数据库密码放进 root-only 环境文件，不要写进仓库：

```bash
sudo install -m 0600 /dev/null /etc/gramsrv/deps.env
sudoedit /etc/gramsrv/deps.env
sudo docker compose --env-file /etc/gramsrv/deps.env -f /opt/gramsrv/deps.compose.yml up -d
sudo docker compose --env-file /etc/gramsrv/deps.env -f /opt/gramsrv/deps.compose.yml ps
```

## 4. 获取并校验 1.0.2

优先使用 GitHub Release 中经过发布工程验证的 Linux 资产、官方 seed 和统一校验文件。当前发布事实见 [release.zh-CN.md](release.zh-CN.md)：

```bash
RELEASE_BASE=https://github.com/dayou0168/tz-server/releases/download/v1.0.2
curl -fLO "$RELEASE_BASE/tz-server-1.0.2-linux-amd64.tar.gz"
curl -fLO "$RELEASE_BASE/gramsrv-official-seed-1.0.2.tar.gz"
curl -fLO "$RELEASE_BASE/SHA256SUMS.txt"
sha256sum -c SHA256SUMS.txt
scp tz-server-1.0.2-linux-amd64.tar.gz \
  gramsrv-official-seed-1.0.2.tar.gz SHA256SUMS.txt root@<server>:/root/tz-server-1.0.2/
```

`v1.0.2` 已正式发布。下载后必须以同一 Release 的 `SHA256SUMS.txt` 校验，不要用本地或 Actions 候选包替代正式资产；需要自行构建时见本文第 11 节。

将校验后的内容解压到新的不可变目录，确认至少包含 `bin/gramsrv`、`bin/gramsrv-admin`、`data/langpack` 和许可证/文档，再建立符号链接：

```bash
sudo tar -xzf tz-server-1.0.2-linux-amd64.tar.gz -C /opt/gramsrv/releases
sudo test -x /opt/gramsrv/releases/tz-server-1.0.2-linux-amd64/bin/telesrv
sudo ln -sfn /opt/gramsrv/releases/tz-server-1.0.2-linux-amd64 /opt/gramsrv/current.new
sudo mv -Tf /opt/gramsrv/current.new /opt/gramsrv/current
sudo chown -R root:root /opt/gramsrv/releases/tz-server-1.0.2-linux-amd64
```

## 5. 配置 Core 与 Admin

```bash
sudo install -m 0600 -o root -g gramsrv /dev/null /etc/gramsrv/gramsrv.env
sudoedit /etc/gramsrv/gramsrv.env
```

最小生产配置示例：

```env
TELESRV_LISTEN=0.0.0.0:2398
TELESRV_ADVERTISE_IP=<客户端可达地址>
TELESRV_DC=2
TELESRV_RSA_KEY=/var/lib/gramsrv/server_rsa.pem
TELESRV_POSTGRES_DSN=postgres://gramsrv:<数据库密码>@127.0.0.1:5432/gramsrv?sslmode=disable
TELESRV_REDIS_ADDR=127.0.0.1:6399
TELESRV_BLOB_DIR=/var/lib/gramsrv/blobs
TELESRV_LANGPACK_SEED_DIR=/opt/gramsrv/current/data/langpack
TELESRV_STICKER_SEED_DIR=/var/lib/gramsrv/sticker-seed
TELESRV_REGISTRATION_MODE=precreated_only

TELESRV_ADMIN_API_ADDR=127.0.0.1:2399
TELESRV_ADMIN_API_TOKEN=<独立随机值>
TELESRV_ADMIN_UI_ADDR=127.0.0.1:2600
TELESRV_ADMIN_UI_PASSWORD=<独立强密码>
TELESRV_ADMIN_SESSION_KEY=<至少32字节随机值>

TELESRV_PUBLIC_LINK_WEB_ADDR=127.0.0.1:2401
TELESRV_PUBLIC_BASE_URL=https://chat.example.com
TELESRV_PUBLIC_APP_SCHEME=tz
TELESRV_PUBLIC_WEB_BASE_URL=https://web.example.com
TELESRV_PUBLIC_APP_NAME=TZ

TELESRV_TURN_ENABLE=true
TELESRV_TURN_SECRET=<稳定随机值>
TELESRV_TURN_ADVERTISE_IP=<客户端可达地址>
TELESRV_SFU_ENABLE=true
TELESRV_SFU_ADVERTISE_IP=<客户端可达地址>
```

所有参数见[配置参数手册](configuration.zh-CN.md)。Core 与 Admin 必须读取相同的 Admin API token；Admin UI 密码、session key 和 TURN secret 应彼此独立。

## 6. 导入 seed

仓库自带语言包，Core 启动时会从 `TELESRV_LANGPACK_SEED_DIR` 幂等导入。1.0.2 Release 同时提供已锁定的 `gramsrv-official-seed-1.0.2.tar.gz`；新服务器直接使用该资产，不需要 Telegram session，也不需要重新抓取 Reaction/贴纸：

```bash
tar -xzf tz-server-1.0.2-linux-amd64.tar.gz
sudo tz-server-1.0.2-linux-amd64/deploy/scripts/install.sh \
  --server-name chat.example.com \
  --advertise-ip 203.0.113.10 \
  --seed-archive "$PWD/gramsrv-official-seed-1.0.2.tar.gz"
```

安装脚本会校验并解包 seed，保持 `TELESRV_STICKER_SEED_DIR` 指向正式目录。启动后应验收 `reactions=74`、`sets=9`、`documents=907`、`blobs=1814`；不要把生产 token、邀请 hash 或客户端 session 混入 seed 目录。

## 7. systemd

Core 服务：

```ini
# /etc/systemd/system/gramsrv.service
[Unit]
Description=TZ gramsrv core
After=network-online.target docker.service
Wants=network-online.target

[Service]
Type=simple
User=gramsrv
Group=gramsrv
WorkingDirectory=/opt/gramsrv/current
EnvironmentFile=/etc/gramsrv/gramsrv.env
ExecStart=/opt/gramsrv/current/bin/gramsrv
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
```

Admin 服务：

```ini
# /etc/systemd/system/gramsrv-admin.service
[Unit]
Description=TZ gramsrv admin
After=network-online.target gramsrv.service
Wants=network-online.target

[Service]
Type=simple
User=gramsrv
Group=gramsrv
WorkingDirectory=/opt/gramsrv/current
EnvironmentFile=/etc/gramsrv/gramsrv.env
ExecStart=/opt/gramsrv/current/bin/gramsrv-admin
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now gramsrv.service gramsrv-admin.service
sudo systemctl status gramsrv.service gramsrv-admin.service --no-pager
```

Core 启动先执行 migration，再绑定 MTProto 端口。首次启动后检查日志必须出现 `schema_version=96`、`schema_dirty=false`；若 migration 失败，不要反复重启覆盖现场。

## 8. Nginx 与 HTTPS

公开链接和 Admin UI 使用不同域名，Admin 域名还应叠加 VPN、访问源限制或额外身份层：

```nginx
server {
    listen 80;
    server_name chat.example.com;
    location / {
        proxy_pass http://127.0.0.1:2401;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}

server {
    listen 80;
    server_name admin.example.com;
    location / {
        proxy_pass http://127.0.0.1:2600;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

```bash
sudo nginx -t
sudo systemctl reload nginx
sudo certbot --nginx -d chat.example.com -d admin.example.com
sudo certbot renew --dry-run
```

不要把 Admin 写 API `2399` 直接交给 Nginx 或公网；Admin UI 在服务端通过 token 访问它。

## 9. 健康检查

```bash
sudo systemctl is-active gramsrv gramsrv-admin nginx
sudo ss -lntup | grep -E ':(2398|2399|2401|2600|12399|12400)\b'
curl --fail --silent http://127.0.0.1:2399/healthz
curl --fail --silent http://127.0.0.1:2401/healthz
curl --fail --silent --show-error https://chat.example.com/healthz
sudo journalctl -u gramsrv -u gramsrv-admin -n 200 --no-pager
```

验收还应包括：两个隔离账号登录、实时收发与离线恢复、Reaction/贴纸、Admin 登录、账号创建/密码重置、私聊和群聊 XLSX、软删除预览，以及公开 username/邀请预览。群语音媒体 E2E 在确认前保持“未验证”，不能只凭端口监听判定完成。

## 10. 防火墙复核

公开：`80/443/TCP`、`2398/TCP`，以及启用通话时的 UDP 端口。保持 `2399/2401/2600/5432/6399` 非公网。使用云安全组时，同时核对主机防火墙与云侧规则。

## 11. 从源码自行构建

```bash
git clone https://github.com/dayou0168/tz-server.git
cd tz-server
git checkout <已确认的tag或commit>
git status --short

cd cmd/telesrv-admin/web
npm ci
npm test
npm run build
cd ../../..

go test ./...
COMMIT=$(git rev-parse HEAD)
BRANCH=$(git branch --show-current)
BUILD_TIME=$(date -u +%Y-%m-%dT%H:%M:%SZ)
go build -trimpath -ldflags "-X main.gitCommit=$COMMIT -X main.gitBranch=$BRANCH -X main.gitTreeState=clean -X main.buildTime=$BUILD_TIME" -o bin/gramsrv ./cmd/telesrv
go build -trimpath -o bin/gramsrv-admin ./cmd/telesrv-admin
sha256sum bin/gramsrv bin/gramsrv-admin
```

源码自建哈希只证明你的本地二进制，不等同于 GitHub Release 资产哈希。部署后把 commit、构建时间和本地 SHA256 写入私有运维记录，不要编造官方 Release 值。
