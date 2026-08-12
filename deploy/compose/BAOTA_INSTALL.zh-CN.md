# 宝塔 Compose 一键安装

这是一份单容器模板。PostgreSQL、Redis、TZ Core、Admin 和官方 seed 都已经封装在同一个镜像中，不需要 `.env`，也不需要单独安装数据库。

## 1. 上传旧私钥

在宝塔文件管理器中创建 `/www/docker/tz-server`，把旧服务器的 `server_rsa.pem` 上传到：

```text
/www/docker/tz-server/server_rsa.pem
```

同时把 Firebase 服务账号私钥保存为：

```text
/www/docker/tz-server/firebase-service-account.json
```

两个文件都设置为所有者 `root`、权限 `600`。Firebase 私钥只通过只读挂载进入容器，不要粘贴到 Compose 的环境变量，也不要提交到 GitHub。

权限设置为 `600`。这是现有客户端继续连接所必需的私钥，不能换成新生成的密钥。

## 2. 粘贴模板

打开“宝塔面板 → Docker → Compose → 添加 Compose”，项目名称填写 `tz-server`，粘贴 [`baota-compose.yml`](baota-compose.yml) 的全部内容。

只需要修改管理后台密码：

```yaml
ADMIN_PASSWORD: "设置一个管理后台强密码"
```

通信域名 `tztg.tianze8.cc`、公开链接域名 `tg.tianze8.cc` 和公网 IP `107.148.229.136` 已经写好。点击创建后，镜像会自动初始化数据库、Redis 和运行密钥。

客户端只使用预创建账号和密码登录，不使用短信或固定验证码。安装完成后，在管理后台创建客户端账号并设置初始登录密码。

## 3. 宝塔反向代理

为公开链接域名 `tg.tianze8.cc` 创建 HTTPS 网站，反向代理到：

```text
http://127.0.0.1:2401
```

`tztg.tianze8.cc` 只用于客户端连接 `2398/TCP`，不要把公开分享页配置到该域名。公开页面上的按钮使用 `tz://` 唤起 TZ 客户端。

管理后台建议使用另一个受保护的域名，反向代理到 `http://127.0.0.1:2600`。

## 4. 防火墙

放行：

```text
80/TCP
443/TCP
2398/TCP
12399/UDP
12400/UDP
12500-12999/UDP
```

PostgreSQL、Redis、Admin API 和内部 Web 端口只监听 `127.0.0.1`，不要向公网开放。

## 5. 数据

所有数据库、附件、缓存、直播数据和自动生成的内部密钥都保存在 `tz_server_data` 数据卷中。更新或重建容器不会清空数据。

不要执行 `docker compose down -v`，否则会删除数据卷。
