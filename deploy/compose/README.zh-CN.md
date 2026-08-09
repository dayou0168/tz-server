# TZ gramsrv 生产全容器部署（宝塔 Docker）

本目录提供 TZ gramsrv 的生产 Compose 方案。`gramsrv`、`gramsrv-admin`、PostgreSQL 17 和 Redis 7 均由同一个 Compose 项目管理；Nginx、域名和证书继续由宝塔宿主机管理。

## 1. 边界与网络模型

- 仅支持 Linux x86_64 生产宿主机，不支持 Docker Desktop。
- Core/Admin 使用 `network_mode: host`。这是为了让 MTProto、SFU 和 TURN 避免 Docker NAT，尤其避免 500 个 TURN relay UDP 端口的映射和公网 candidate 偏差。
- PostgreSQL 和 Redis 仍是隔离容器，只绑定宿主机 `127.0.0.1`，默认分别使用 `15432` 和 `16379`。
- 宝塔 Nginx代理 `127.0.0.1:2401`（公开链接）和 `127.0.0.1:2600`（Admin UI）。MTProto `2398/TCP` 不经过 HTTP 代理。
- RSA 私钥只读挂载到容器，不进入镜像、Compose 文件或 Git。

## 2. 重装前保留旧密钥

必须从旧服务器安全保存：

```text
server_rsa.pem
server_rsa.pub（可选，可由私钥重新导出）
```

只有旧公钥而没有配对私钥时，无法保持现有客户端兼容。不要把 `server_rsa.pem` 上传到 GitHub、聊天或公开网盘。

当前 TZ 客户端期望的 RSA fingerprint 是：

```text
-7301018008593768652
0x9aad92cdbb09df34
```

## 3. 宝塔宿主机准备

建议使用 Ubuntu 24.04 LTS，在宝塔中只安装 Docker/Compose 和 Nginx。不要再安装一套宿主机 PostgreSQL 或 Redis，也不要同时运行两套 Nginx。

需要的软件：

```bash
sudo apt-get update
sudo apt-get install -y git openssl ca-certificates curl tar
docker compose version
```

建议把项目放在宝塔 Docker 目录：

```bash
sudo install -d -m 0750 /www/docker
cd /www/docker
sudo git clone https://github.com/dayou0168/tz-server.git
cd tz-server
sudo git checkout <经过确认的 tag 或 commit>
```

不要直接部署浮动的 `main`。生产记录必须包含源码 tag/commit、GHCR 镜像 tag 和 digest。

## 4. 准备密钥、seed 和运行凭据

先把旧私钥上传到仅 root 可读的位置，例如：

```text
/root/keys/server_rsa.pem
```

运行准备脚本。`--public-host` 是公开链接/Passkey 域名；MTProto 客户端仍连接 `tztg.tianze8.cc:2398`。如果两者共用域名，可以直接填写 `tztg.tianze8.cc`。

```bash
cd /www/docker/tz-server
sudo deploy/compose/scripts/prepare-host.sh \
  --advertise-ip 107.148.229.136 \
  --public-host tztg.tianze8.cc \
  --rsa-key /root/keys/server_rsa.pem
```

脚本会：

- 验证 RSA 私钥；遇到不同的现有密钥时拒绝覆盖。
- 校验仓库锁定的官方 seed 后解包。
- 创建 UID/GID `10001` 可写的状态目录。
- 生成权限为 `0600` 的 `deploy/compose/.env` 和互相独立的随机凭据。

如果 seed archive 不在仓库默认位置，可显式传入：

```bash
--seed-archive /root/tz-install/gramsrv-official-seed-1.0.2.tar.gz
```

检查配置，但不要公开输出其中的 secret：

```bash
sudoedit deploy/compose/.env
sudo chmod 0600 deploy/compose/.env
```

生产必须把 `TZ_PHONE_CODE_DELIVERY_PROVIDER=development` 替换为已经配置完成的真实 OTP provider；保留 development 只适合隔离验收。

## 5. 拉取镜像并启动

镜像由 GitHub Actions 构建并发布到 `ghcr.io/dayou0168/tz-server`，生产服务器不编译源码。先检查 `.env` 中的镜像引用；正式环境应使用已经验收的版本或 `sha-*` tag，不要长期依赖 `latest`：

```env
TZ_IMAGE_REF=ghcr.io/dayou0168/tz-server:<已验收版本或 sha-tag>
```

然后拉取并启动：

```bash
cd /www/docker/tz-server/deploy/compose
sudo docker compose config --quiet
sudo docker compose pull
sudo docker compose up -d
sudo docker compose ps
```

Core 首次启动会自动执行 migration，然后导入语言包和 seed。Admin 会等待 Core 健康后再启动。

宝塔 Docker 面板可以导入：

```text
/www/docker/tz-server/deploy/compose/docker-compose.yml
```

项目工作目录必须保持为 `/www/docker/tz-server/deploy/compose`，否则 `.env` 和 bind mount 无法正确解析。

## 6. 宝塔 Nginx

公开链接网站反向代理到：

```text
http://127.0.0.1:2401
```

Admin 使用独立域名反向代理到：

```text
http://127.0.0.1:2600
```

两个代理都至少传递：

```nginx
proxy_set_header Host $host;
proxy_set_header X-Forwarded-Proto $scheme;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
```

Admin 域名必须叠加访问 IP 白名单、VPN 或额外身份层。不要代理或公开 `2399`。

## 7. 防火墙

公开：

```text
80/TCP
443/TCP
2398/TCP
12399/UDP（启用 SFU 时）
12400/UDP（启用 TURN 时）
12500-12999/UDP（启用 TURN relay 时）
```

保持以下端口非公网：

```text
2399 2400 2401 2600 15432 16379
```

同时检查云安全组、宿主机防火墙和宝塔安全设置。`TZ_ADVERTISE_IP`、DNS A 记录和云服务器公网 IP 必须一致。

## 8. 验收

```bash
cd /www/docker/tz-server
sudo deploy/compose/scripts/health-check.sh
```

成功必须同时满足：

- 四个容器运行。
- `/healthz` 和 Admin UI 可达。
- 数据库 `schema=96|false`。
- Core 日志出现预期 RSA fingerprint。

进一步查看日志：

```bash
cd /www/docker/tz-server/deploy/compose
sudo docker compose logs --tail=200 gramsrv gramsrv-admin
```

随后使用两个隔离账号验收登录、消息、离线恢复、Reaction/贴纸、Admin、语音和公开链接。

## 9. 备份

创建包含 PostgreSQL、Redis、状态目录、运行凭据和 RSA 私钥的灾难恢复包：

```bash
cd /www/docker/tz-server
sudo deploy/compose/scripts/backup.sh /var/backups/gramsrv
```

备份包含私钥和生产 secret，权限为 `0600`，必须立即移动到加密的异机存储。仅保存在同一台服务器不算备份。

宝塔或命令行中都不要执行：

```bash
docker compose down -v
```

`-v` 会删除 PostgreSQL 和 Redis 数据卷。

## 10. 升级和回滚

升级前先运行备份并记录当前源码 commit、镜像引用和 digest：

```bash
cd /www/docker/tz-server
sudo deploy/compose/scripts/backup.sh /var/backups/gramsrv
git status --short
git rev-parse HEAD
cd deploy/compose
sudo docker compose images
```

切换到经过确认的新部署文件后，更新 `.env` 中的 `TZ_IMAGE_REF`，再执行：

```bash
sudo docker compose pull
sudo docker compose up -d
sudo ./scripts/health-check.sh
```

Core 会自动前向 migration。若 schema 已升级，不能只把镜像切回旧版本；必须使用与该版本匹配的数据库备份和明确的回滚步骤。

## 11. 安全底线

- 不提交 `.env`、`secrets/`、`state/` 或 `backups/`。
- 不把 RSA 私钥 `COPY` 进 Dockerfile，也不把它放入镜像层。
- 不以 root 运行 Core/Admin；镜像固定使用 UID/GID `10001`。
- 不公开 PostgreSQL、Redis、Admin API 和 Admin UI 的源端口。
- 不在未备份时删除 volume、重建数据库或更换 RSA 私钥。
- 生产不使用开放注册和固定开发验证码。
