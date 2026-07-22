# TZ/gramsrv 1.0.2 安装指南

当前正式版本是 [`v1.0.2`](https://github.com/dayou0168/tz-server/releases/tag/v1.0.2)。生产环境推荐使用已经编译好的 Linux amd64 Release；Windows/macOS 源码运行只用于开发和验证。

Release 页面中的文件含义不同：

| 文件 | 用途 |
|---|---|
| `tz-server-1.0.2-linux-amd64.tar.gz` | 已编译的 Linux amd64 服务端安装包，包含 Core、Admin、安装脚本和部署模板；不是源码 |
| `gramsrv-official-seed-1.0.2.tar.gz` | 官方 Reaction + 贴纸素材包；不只是贴纸 |
| `SHA256SUMS.txt` | 同时校验上述两个独立文件 |
| `Source code (zip)` / `Source code (tar.gz)` | GitHub 自动从 tag 生成的源码快照，不是可直接安装的 Linux 服务端包 |

主包和 seed 必须一起下载，并使用同一 Release 的 `SHA256SUMS.txt` 校验。GitHub hosted Actions 的运行或 artifact 配额不影响已经发布的 Release 资产直接下载。新服务器不需要 Telegram session，也不需要重新抓取 seed。

## A. 推荐生产安装

### 1. 系统、配置与权限

安装脚本面向 Linux、systemd 和 GNU 用户态工具。自动安装依赖只支持 Ubuntu；其他 systemd 发行版需要自行预装依赖，再传入 `--no-install-dependencies`。

| 项目 | 最低建议 | 推荐 |
|---|---:|---:|
| 系统 | Ubuntu 22.04/24.04 amd64，systemd | Ubuntu 24.04 LTS amd64 |
| CPU | 2 vCPU | 4 vCPU 或更多 |
| 内存 | 4 GiB | 8 GiB 或更多 |
| 磁盘 | 40 GiB SSD | 100 GiB+ SSD，并按媒体增长扩容 |

容量是单机起步建议，不是程序硬限制。媒体消息、数据库和日志会持续占用磁盘，生产环境应配置监控和异机备份。

开始前确认：

- 有 `root` 或完整 `sudo` 权限；脚本本身必须以 root 运行。
- 服务域名的 A 记录已经解析到服务器公网 IPv4。
- 云安全组和主机防火墙允许 `80/TCP`、`443/TCP`、`2398/TCP`。
- 若启用安装模板默认开启的通话能力，还需允许 `12399/UDP`、`12400/UDP`、`12500-12999/UDP`。
- `22/TCP` 只对可信运维来源开放。
- `2399`、`2401`、`2600`、`5432`、`6399` 必须保持 loopback 或私网，不直接暴露公网。

`install.sh` 在 Ubuntu 上可自动安装 Docker Engine、Compose v2、Nginx、ffmpeg、OpenSSL、curl 和 CA 证书。它不安装 Certbot；签发 Let's Encrypt 证书前需另行安装 `certbot` 与 Nginx 插件。非 Ubuntu 系统还应自行准备 `tar`、`sha256sum`、`stat`、`sed`、`awk`、`getent`、`systemctl` 和 GNU `mv`。

### 2. 下载并校验三项资产

仓库当前是 private。推荐在有仓库读取权限的本机安装 [GitHub CLI](https://cli.github.com/)、完成 `gh auth login`，再下载后通过 `scp` 上传服务器。不要在服务器 shell history 中写 PAT。

```bash
set -euo pipefail
mkdir -p tz-server-1.0.2-download
cd tz-server-1.0.2-download
gh auth status
gh release download v1.0.2 -R dayou0168/tz-server \
  --pattern 'tz-server-1.0.2-linux-amd64.tar.gz' \
  --pattern 'gramsrv-official-seed-1.0.2.tar.gz' \
  --pattern 'SHA256SUMS.txt'
sha256sum -c SHA256SUMS.txt
```

两行都必须显示 `OK`。不要使用聊天记录、旧版文档或 Actions 候选 artifact 中的哈希替代 Release 校验文件。

> GitHub Release 文件列表还会显示两个 `Source code` 快照；它们不在 `SHA256SUMS.txt` 中，也不参与本安装流程。

### 3. 从本机上传服务器

先在服务器创建临时目录：

```bash
ssh root@chat.example.com 'install -d -m 0700 /root/tz-server-1.0.2'
```

再从本机上传三个文件。`chat.example.com` 必须替换为实际主机名或 SSH 地址：

```bash
scp tz-server-1.0.2-linux-amd64.tar.gz \
  gramsrv-official-seed-1.0.2.tar.gz \
  SHA256SUMS.txt \
  root@chat.example.com:/root/tz-server-1.0.2/
```

若禁止 root SSH，请改用有 sudo 权限的运维账号上传到其 home，再登录服务器用 `sudo install` 移入 root-only 临时目录。Windows PowerShell 自带 OpenSSH 时可使用同一条 `scp` 命令；也可以先用 `Get-FileHash -Algorithm SHA256` 查看单文件哈希，但服务器端仍应执行统一的 `sha256sum -c`。

### 4. 服务器端复核、解包与安装

登录服务器后再次校验并解包：

```bash
set -euo pipefail
cd /root/tz-server-1.0.2
sha256sum -c SHA256SUMS.txt
rm -rf unpack
mkdir unpack
tar -xzf tz-server-1.0.2-linux-amd64.tar.gz -C unpack
PACKAGE_DIR="$PWD/unpack/tz-server-1.0.2-linux-amd64"
test -x "$PACKAGE_DIR/bin/telesrv"
test -x "$PACKAGE_DIR/bin/telesrv-admin"
test -x "$PACKAGE_DIR/deploy/scripts/install.sh"
```

设置实际域名和公网 IPv4。下列 `example.com` 和 `203.0.113.10` 都是文档占位值，不能原样用于生产：

```bash
SERVER_NAME="chat.example.com"
ADVERTISE_IP="203.0.113.10"
getent ahostsv4 "$SERVER_NAME"
ip -4 addr show
```

首次安装必须同时传入 seed：

```bash
sudo "$PACKAGE_DIR/deploy/scripts/install.sh" \
  --server-name "$SERVER_NAME" \
  --advertise-ip "$ADVERTISE_IP" \
  --seed-archive "$PWD/gramsrv-official-seed-1.0.2.tar.gz"
```

脚本真实支持的可选项只有 `--no-start` 和 `--no-install-dependencies`。前者安装但不启动，后者跳过 Ubuntu 自动依赖安装；没有其他静默接受的参数。若 `/opt/gramsrv/current` 已存在，脚本会拒绝覆盖并提示使用 `upgrade.sh`。

安装脚本会：

1. 创建系统账号 `gramsrv` 和持久目录。
2. 使用 OpenSSL 生成 PostgreSQL、Redis、Admin API、Admin UI、session、TURN 和开发验证码所需的随机值。
3. 写入 `/etc/gramsrv/deps.env`（`0600 root:root`）和 `/etc/gramsrv/gramsrv.env`（`0640 root:gramsrv`）。
4. 把版本安装到 `/opt/gramsrv/releases/1.0.2-<commit>`，再原子更新 `/opt/gramsrv/current`。
5. 校验并安装官方 seed 到 `/var/lib/gramsrv/sticker-seed`。
6. 安装三个 systemd unit、loopback PostgreSQL/Redis Compose 和 Nginx HTTP 配置。
7. 启动依赖、Core、Admin 与 Nginx，并运行最多 180 秒的健康检查。

### 5. 配置与秘密边界

不要把 `/etc/gramsrv/*.env` 提交到 Git、发到聊天或粘贴到工单。可以先只查看键名：

```bash
sudo sed -E 's/=.*/=<redacted>/' /etc/gramsrv/gramsrv.env
sudo sed -E 's/=.*/=<redacted>/' /etc/gramsrv/deps.env
```

安装后必须复核或替换以下项目：

| 配置 | 要求 |
|---|---|
| `TELESRV_PUBLIC_BASE_URL`、`TELESRV_PUBLIC_WEB_BASE_URL`、`TELESRV_PASSKEY_RP_ID` | 使用真实 HTTPS 域名；由 `--server-name` 初始生成 |
| `TELESRV_ADVERTISE_IP`、`TELESRV_SFU_ADVERTISE_IP`、`TELESRV_TURN_ADVERTISE_IP` | 使用客户端可达公网 IPv4；由 `--advertise-ip` 初始生成 |
| `TELESRV_ADMIN_UI_PASSWORD` | 安装器生成随机值；通过受控 secret 管理流程领取或轮换，不能与其他 secret 共用 |
| `TELESRV_ADMIN_API_TOKEN` | Core 与 Admin 必须保持相同；不交给浏览器用户 |
| `TELESRV_ADMIN_SESSION_KEY` | 独立稳定随机值；轮换会使现有 Admin 会话失效 |
| `TELESRV_TURN_SECRET` | 独立稳定随机值；多实例或外部 TURN 必须一致 |
| `TELESRV_DEV_AUTH_CODE`、`TELESRV_PHONE_CODE_DELIVERY_PROVIDER` | 安装器会生成开发验证码；正式运营应接入受控 OTP provider，不能长期依赖固定验证码 |
| PostgreSQL/Redis 密码 | 已随机生成并分别写入两个 env；修改时必须同步 DSN、Compose 和服务配置 |

使用 `sudoedit /etc/gramsrv/gramsrv.env` 修改配置。修改后执行：

```bash
sudo systemctl restart gramsrv.service gramsrv-admin.service
sudo /opt/gramsrv/current/deploy/scripts/health-check.sh --wait 180
```

生产 Release 的 RSA 私钥固定为 `/var/lib/gramsrv/server_rsa.pem`。Core 首次启动时若文件不存在，会用 Go 标准库生成 2048-bit RSA 私钥并以 `0600` 持久化；以后不得随意删除或重新生成，否则已按该公钥构建的客户端无法握手。

### 6. Nginx 与 HTTPS

安装脚本只创建 `SERVER_NAME -> 127.0.0.1:2401` 的 HTTP 反向代理，不会自动签发证书，也不会把 Admin UI 暴露到公网。

Ubuntu 安装 Certbot：

```bash
sudo apt-get update
sudo apt-get install -y certbot python3-certbot-nginx
sudo nginx -t
sudo certbot --nginx -d "$SERVER_NAME"
sudo certbot renew --dry-run
```

Admin UI 默认只监听 `127.0.0.1:2600`。推荐通过 VPN 或 SSH 隧道访问：

```bash
ssh -L 2600:127.0.0.1:2600 root@chat.example.com
```

如确需独立 Admin 域名，应另建 Nginx server，并叠加 VPN、来源 IP 限制或额外身份层：

```nginx
server {
    listen 80;
    server_name admin.example.com;

    location / {
        proxy_pass http://127.0.0.1:2600;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

配置完成后执行 `nginx -t`、reload 和 `certbot --nginx -d admin.example.com`。Admin 写 API `127.0.0.1:2399` 不应直接代理到公网。

### 7. systemd、migration 与健康检查

安装脚本已执行 enable/start。日常管理命令：

```bash
sudo systemctl enable gramsrv-deps.service gramsrv.service gramsrv-admin.service nginx.service
sudo systemctl start gramsrv-deps.service gramsrv.service gramsrv-admin.service nginx.service
sudo systemctl restart gramsrv.service gramsrv-admin.service
sudo systemctl status gramsrv-deps.service gramsrv.service gramsrv-admin.service nginx.service --no-pager
sudo journalctl -u gramsrv.service -u gramsrv-admin.service -n 200 --no-pager
```

Core 的真实启动顺序是：读取/生成 RSA，执行 PostgreSQL migrations，连接 PostgreSQL/Redis，导入可选 Reaction/贴纸 seed 与内置外观数据，导入语言包，预热缓存，启动 retention、上传 GC、outbox、定时消息、过期清理、Admin 导出等后台 worker，最后才监听 MTProto `0.0.0.0:2398`。migration 或必要 seed 失败时，Core 不会进入 MTProto 就绪状态。

包内健康脚本会检查三个服务、公开链接后端、两个二进制版本，以及数据库 `schema_migrations=96|false`：

```bash
sudo /opt/gramsrv/current/deploy/scripts/health-check.sh --wait 180
curl --fail --silent http://127.0.0.1:2401/healthz
curl --fail --silent http://127.0.0.1:2399/healthz
curl --fail --silent --output /dev/null http://127.0.0.1:2600/
sudo ss -lntup | grep -E ':(2398|2399|2401|2600|5432|6399|12399|12400)\b'
```

监听边界应为：`2398/TCP` 公网；`2399/2401/2600/5432/6399` 仅 loopback；通话 UDP 端口按功能开放。HTTPS 完成后再检查：

```bash
curl --fail --silent "https://$SERVER_NAME/healthz"
```

### 8. seed 验收与媒体数据边界

首次成功启动的 Core 日志应出现媒体 seed 统计，1.0.2 官方 seed 的准确值是：

```text
reactions=74
sticker_sets=9
documents=907
blobs=1814
```

检查日志：

```bash
sudo journalctl -u gramsrv.service --since today --no-pager | grep -E '媒体种子导入完成|reactions|sticker_sets|documents|blobs'
```

还应由匹配客户端验证 Reaction 列表、9 个贴纸集和实际素材下载。`/var/lib/gramsrv/sticker-seed` 是可重复导入的官方 Reaction/贴纸素材输入；`/var/lib/gramsrv/blobs` 是用户上传和消息产生的媒体 blob。两者不是同一类数据，备份、迁移和清理策略必须分开。

### 9. 创建账号并连接客户端

1. 通过 SSH 隧道或受保护的 Admin HTTPS 地址打开 Admin UI。
2. 使用受控方式取得 `TELESRV_ADMIN_UI_PASSWORD`，登录后按[管理后台操作说明](admin-guide.zh-CN.md)创建内部账号和初始密码。
3. 保持 `TELESRV_REGISTRATION_MODE=precreated_only`，不要为了首次登录开启自由注册。
4. 使用与服务器 endpoint 和 RSA 公钥匹配的 TZ 客户端连接 `服务器公网 IP:2398`。配套客户端源码与流程在 [`dayou0168/tz-desktop`](https://github.com/dayou0168/tz-desktop)；原版 Telegram 客户端不会自动信任自建 DC 和 RSA key。
5. 用两个隔离账号完成登录、实时消息、离线恢复、Reaction、贴纸和媒体下载的最短验收。

只导出公钥时可执行：

```bash
sudo openssl rsa -in /var/lib/gramsrv/server_rsa.pem \
  -RSAPublicKey_out -out /tmp/server_rsa.pub
sudo chmod 0644 /tmp/server_rsa.pub
```

私钥 `/var/lib/gramsrv/server_rsa.pem` 不得离开受控备份范围。

## B. 从源码构建与开发运行

此路径用于开发、验证和自行构建，不是推荐生产部署方式。正式生产目标仍是 Linux Release + systemd + Nginx + HTTPS。

### 1. 真实依赖边界

- [`go.mod`](../go.mod) 声明 `go 1.25.0`，因此最低使用 Go `1.25.0`。
- Docker Engine/Desktop + Compose v2 只用于启动 PostgreSQL 17 和 Redis 7。
- 当前 `v1.0.2` 未发布 gramsrv Docker image；仓库也没有服务端 Dockerfile。
- `docker compose -f deploy/docker-compose.yml up -d` 不会启动 Core 或 Admin，更不能替代生产安装。
- 只构建 Go 服务端不需要 OpenSSL。生产 `install.sh` 需要 OpenSSL 来生成运行 secrets；构建配套 Telegram Desktop 客户端属于另一个仓库和工具链，见 [`dayou0168/tz-desktop`](https://github.com/dayou0168/tz-desktop)。
- Admin Web 的已构建 `cmd/telesrv-admin/web/dist` 已在仓库中；只构建 Admin Go 二进制无需 Node.js。修改 Admin Web 时才需要 Node.js 22.12.0+、`npm ci` 和 `npm run build`。

### 2. Windows PowerShell

```powershell
git clone https://github.com/dayou0168/tz-server.git
Set-Location tz-server
git checkout v1.0.2
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml ps
Copy-Item .env.example .env
go build -o bin/gramsrv.exe ./cmd/telesrv
.\bin\gramsrv.exe
```

### 3. Linux/macOS

```bash
git clone https://github.com/dayou0168/tz-server.git
cd tz-server
git checkout v1.0.2
docker compose -f deploy/docker-compose.yml up -d
docker compose -f deploy/docker-compose.yml ps
cp .env.example .env
go build -o bin/gramsrv ./cmd/telesrv
./bin/gramsrv
```

从仓库根目录运行时，配置加载顺序是进程环境变量优先，其次是 `.env`；也可用 `TELESRV_CONFIG` 指向另一份只含 `TELESRV_*` 键的文件。

源码默认首次启动行为：

- RSA 路径是相对仓库根目录的 `data/server_rsa.pem`，不存在时自动生成；生产包不是这个路径。
- 自动执行 migrations；依赖不可用或 migration 失败时退出。
- 从 `data/langpack` 幂等导入语言包。
- `data/sticker-seed` 存在时导入 Reaction/贴纸素材，不存在时跳过；消息媒体写入 `data/blobs`，两者不是同一目录。
- 启动后台 worker，并在所有必要初始化完成后监听 `0.0.0.0:2398`。

### 4. Admin 单独构建和启动

Core 和 Admin 是两个进程。先在 `.env` 中设置 Admin API/UI 地址、相同的 API token、UI 密码或 token，以及 session key；具体变量见[配置手册](configuration.zh-CN.md)。然后在另一个终端构建并运行：

Windows PowerShell：

```powershell
go build -o bin/gramsrv-admin.exe ./cmd/telesrv-admin
.\bin\gramsrv-admin.exe
```

Linux/macOS：

```bash
go build -o bin/gramsrv-admin ./cmd/telesrv-admin
./bin/gramsrv-admin
```

修改 Admin Web 源码后，先执行：

```bash
npm --prefix cmd/telesrv-admin/web ci
npm --prefix cmd/telesrv-admin/web test
npm --prefix cmd/telesrv-admin/web run build
```

再重新构建 `cmd/telesrv-admin`，否则二进制仍会嵌入旧的 `dist`。

## C. Docker 仅提供依赖

仓库根目录的 [`deploy/docker-compose.yml`](../deploy/docker-compose.yml) 只定义 `postgres` 和 `redis`。当前 `v1.0.2` 未发布 gramsrv Docker image，因此没有真实可用的 `docker pull` 或“一条 Compose 命令启动完整服务端”。

开发结束后可停止依赖：

```bash
docker compose -f deploy/docker-compose.yml down
```

不要在仍需数据时使用 `down -v`，它会删除本地 PostgreSQL/Redis volumes。

## 故障与回滚入口

| 现象 | 处理 |
|---|---|
| `sha256sum` 失败 | 删除失败文件，从同一 `v1.0.2` Release 重新下载三项资产 |
| `install.sh` 报 `current already exists` | 这是已有安装，改用[升级与回滚](upgrade-rollback.zh-CN.md) |
| 自动依赖安装拒绝非 Ubuntu | 自行安装依赖后使用 `--no-install-dependencies` |
| Core 反复启动失败 | `systemctl status` 和 `journalctl` 检查 migration、DSN、Redis、RSA 权限和 seed 校验；不要删除数据库或 RSA 私钥 |
| HTTPS 失败 | 检查 DNS、80/443、安全组、`nginx -t` 和 Certbot 日志 |
| Admin 页面可开但写操作失败 | 检查 Core/Admin 是否共享同一 `TELESRV_ADMIN_API_TOKEN`，并确认 `2399` 仅 loopback |
| 客户端无法握手 | 检查 `2398/TCP`、客户端 endpoint、DC id 与 `/var/lib/gramsrv/server_rsa.pem` 对应的公钥 |

已有安装的升级、原子切换、失败自动回指针和数据库恢复边界，统一见[从 1.0.1/旧布局升级到 1.0.2 与回滚](upgrade-rollback.zh-CN.md)。
