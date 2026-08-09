# 宝塔面板单文件 Compose 安装

本方案用于宝塔面板的“Docker → Compose → 添加 Compose”，直接粘贴一份 YAML 后安装。它会自动：

- 拉取 TZ Core/Admin 的公开 GHCR 镜像。
- 生成 PostgreSQL、Redis、Admin、TURN 和开发验证码凭据。
- 下载并校验 `v1.0.2` 官方 seed。
- 创建 PostgreSQL、Redis、blob、地图和直播持久卷。
- 使用旧 RSA 私钥，保持现有 Android、iOS 和 Desktop 客户端兼容。

## 1. 唯一必须提前上传的文件

在宝塔文件管理器中创建：

```text
/www/docker/tz-server
```

把旧服务器的私钥上传为：

```text
/www/docker/tz-server/server_rsa.pem
```

设置权限：

```bash
sudo chown root:root /www/docker/tz-server/server_rsa.pem
sudo chmod 0600 /www/docker/tz-server/server_rsa.pem
sudo openssl rsa -in /www/docker/tz-server/server_rsa.pem -check -noout
```

最后一条必须显示 `RSA key ok`。不要上传 `server_rsa.pem` 到 GitHub 或聊天。

## 2. 在宝塔中粘贴 Compose

进入：

```text
宝塔面板 → Docker → Compose → 添加 Compose
```

项目名称填写：

```text
tz-gramsrv
```

复制 [`baota-compose.yml`](baota-compose.yml) 的完整内容，粘贴到 Compose 编辑框，然后点击创建/安装。该文件已经填入：

```text
公网 IP：107.148.229.136
公开域名：tztg.tianze8.cc
MTProto：2398/TCP
```

如果公网 IP 或域名变化，必须先修改 YAML 中所有对应值再安装。

首次安装会下载 PostgreSQL、Redis、Alpine、TZ 镜像和约 25 MB seed，通常需要数分钟。不要在初始化容器未完成时重复删除和创建项目。

## 3. 判断安装成功

宝塔 Compose 项目中应看到：

```text
secrets-init     Exited (0)
seed-init        Exited (0)
postgres         Healthy
redis            Healthy
gramsrv          Healthy
gramsrv-admin    Healthy
```

`secrets-init` 和 `seed-init` 正常完成后退出，不需要保持 Running。

检查 Core 日志必须出现：

```text
rsa_fingerprint=-7301018008593768652
schema_version=96
schema_dirty=false
```

如果 RSA fingerprint 不同，立即停止项目，不要测试客户端。

## 4. 查看自动生成的登录信息

在宝塔中打开 `gramsrv-admin` 容器终端。

查看 Admin UI 密码：

```bash
cat /run/secrets/admin_ui_password
```

查看隔离验收使用的开发验证码：

```bash
cat /run/secrets/dev_auth_code
```

不要把这些值发到聊天或写入公开文档。生产上线前应配置真实 OTP provider，不能长期使用 development 验证码。

## 5. 宝塔 Nginx

公开网站反向代理到：

```text
http://127.0.0.1:2401
```

Admin 使用独立域名反向代理到：

```text
http://127.0.0.1:2600
```

Admin 域名必须增加 IP 白名单、VPN 或额外身份验证。`tztg.tianze8.cc:2398` 是 MTProto TCP，不配置普通 HTTP 反向代理。

## 6. 防火墙

公开：

```text
80/TCP
443/TCP
2398/TCP
12399/UDP
12400/UDP
12500-12999/UDP
```

不要向公网开放：

```text
2399 2400 2401 2600 15432 16379
```

## 7. 数据与更新

不要在宝塔中勾选“删除 Compose 时同时删除数据卷”，也不要执行：

```bash
docker compose down -v
```

更新镜像时，先做数据库和数据卷备份，然后修改 Compose 中两个 `gramsrv` 镜像引用，执行“拉取镜像/重新创建”。RSA 私钥和运行凭据保存在独立 volume 中，普通重建容器不会改变。
