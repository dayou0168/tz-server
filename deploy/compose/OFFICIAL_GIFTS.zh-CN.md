# 宝塔容器：安装官方礼物资源库

管理后台的“官方资源库”依赖 Telegram 官方礼物快照。快照保存在
`tz_server_data` 数据卷的 `/var/lib/tz-server/official-gifts`，更新镜像或重建容器不会丢失。

以下命令只需要执行一次。手机号必须是可以登录 Telegram 官方服务的账号，使用国际格式，
例如 `+8613800000000`。命令中的登录验证码、两步验证密码和会话文件都不会写入 GitHub。

## 1. 请求登录验证码

```bash
sudo docker exec \
  -e SESSION=/var/lib/tz-server/official-gifts.session \
  -e PHONE='+8613800000000' \
  tz-server /opt/gramsrv/bin/giftfetch -send-code
```

记录输出的 `CODE_HASH`。验证码通常发送到 Telegram App 内，而不是短信。

## 2. 登录并生成快照

把手机号、验证码和 `CODE_HASH` 替换为真实值。如果账号没有开启两步验证，删除 `PASSWORD` 那一行。

```bash
sudo docker exec \
  -e SESSION=/var/lib/tz-server/official-gifts.session \
  -e PHONE='+8613800000000' \
  -e CODE='收到的验证码' \
  -e CODE_HASH='上一步输出的值' \
  -e PASSWORD='Telegram两步验证密码' \
  tz-server /opt/gramsrv/bin/giftfetch \
  -out /var/lib/tz-server/official-gifts
```

抓取内容包含礼物动画和完整的 NFT 模型、图案、背景属性池，耗时和占用空间取决于官方目录大小。
看到 `[complete]` 后再执行下一步。

## 3. 验证并重启

```bash
sudo docker exec tz-server test -s /var/lib/tz-server/official-gifts/manifest.json
sudo docker restart tz-server
```

重启后重新打开管理后台“添加礼物 → 官方资源库”，即可选择并导入礼物。

会话只用于以后刷新官方快照。若不准备刷新，可以删除会话，但不要删除快照目录：

```bash
sudo docker exec tz-server rm -f /var/lib/tz-server/official-gifts.session
```
