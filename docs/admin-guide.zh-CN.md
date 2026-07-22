# TZ 管理后台操作说明

管理后台由两个进程配合：Core 暴露 loopback Admin 写 API，`gramsrv-admin` 提供 Web UI/BFF 和只读查询。API 冻结契约见 [tz-admin-api-v1.md](tz-admin-api-v1.md)。

首次部署、Admin UI 的监听/HTTPS 边界和 systemd 操作见[完整安装教程](installation.zh-CN.md)；版本切换见[升级与回滚](upgrade-rollback.zh-CN.md)。生产 Release 已包含 `telesrv-admin` 二进制和嵌入式 Web 资源，不需要在服务器上另行执行 npm 构建。

## 1. 上线前检查

- `TELESRV_REGISTRATION_MODE=precreated_only`，自由注册关闭。
- Core 设置 `TELESRV_ADMIN_API_ADDR=127.0.0.1:2399` 和强随机 `TELESRV_ADMIN_API_TOKEN`。
- Admin 与 Core 读取完全相同的 API token。
- Admin 另设 `TELESRV_ADMIN_UI_PASSWORD` 或 `TELESRV_ADMIN_UI_TOKEN`，并设置至少 32 字节的 `TELESRV_ADMIN_SESSION_KEY`。
- Admin UI 只监听 `127.0.0.1:2600`，通过 HTTPS、VPN或来源限制访问。
- PostgreSQL 已迁移到 schema 96，Core 和 Admin 版本一致。

Admin API token、UI 密码和 session key 不是同一个 secret，不能相互复用，也不能放进浏览器书签、工单正文或 Git。

## 2. 登录与会话

打开运维提供的 Admin HTTPS 地址，使用 UI 密码或 UI token 登录。登录后浏览器持有受 `TELESRV_ADMIN_SESSION_KEY` 保护的 session cookie；修改 session key 会使现有会话全部失效。

操作完成后主动退出。若怀疑会话泄露，轮换 UI 凭据和 session key；若怀疑写 API token 泄露，还要同步更新 Core 与 Admin 并重启两者。

## 3. 创建内部账号

1. 进入“账号”并选择创建账号。
2. 填写手机号、名字、可选 `username`、初始密码和可审计原因。
3. 先预览，核对目标账号、注册策略和影响范围。
4. 确认后执行，记录返回的 command id，不记录明文密码。
5. 用隔离客户端验证新账号可登录，并确认未知手机号不能进入自由注册流程。

对应 API：

- `POST /v1/accounts/create/preview`
- `POST /v1/accounts/create/execute`
- `GET /v1/registration-policy`

创建和执行使用同一业务参数及 confirmation token；预览响应不会回显密码。

## 4. 重置密码

1. 打开账号详情，选择重置密码。
2. 输入新密码和操作原因，先 preview 再 execute。
3. 保存 command id 和执行结果，但不要保存明文密码。
4. 验证旧密码失效、新密码可登录。

对应 API：

- `POST /v1/accounts/password/reset/preview`
- `POST /v1/accounts/password/reset/execute`

同一个已完成 command id 重放应返回幂等结果。遇到 confirmation stale 时重新预览，不要复用旧 token。

## 5. 查看私聊与群/频道记录

Admin 页面支持：

- 按账号查看私聊会话和消息；
- 查看群/频道消息及详情；
- 查看保留的软删除记录；
- 展示发送方昵称和 `username`，同名时以用户 ID 与 username 联合辨识；
- 使用游标/筛选条件分页，避免一次读取无限历史。

账号维度私聊 API：

- `GET /v1/private/conversations`
- `GET /v1/private/messages`

管理记录属于敏感数据。只在授权范围内查询，不把消息正文、用户手机号、完整邀请 hash 或导出文件上传到公开工单。

## 6. XLSX 导出

1. 在私聊或群/频道记录页选择导出。
2. 格式选择 XLSX，确认会话类型和筛选范围。
3. 提交导出后等待状态变为 `completed`。
4. 下载 `.xlsx`，确认文件可打开、表头可读、发送方昵称和 username 正确。
5. 将导出文件按敏感数据管理，使用完后按保留策略删除。

对应 API：

- `POST /v1/exports`
- `GET /v1/exports/{export_id}`
- `GET /v1/exports/{export_id}/download`

schema 96 同时支持 CSV 和 XLSX，但 1.0.2 的管理界面以 XLSX 为主要可读格式。不要把文件扩展名当作唯一校验，应同时检查 MIME 和工作簿结构。

## 7. 软删除与物理清除

### 软删除

软删除适用于常规治理：

- 私聊消息批量删除：`/v1/private/messages/delete/*`
- 私聊历史删除：`/v1/private/history/delete/*`
- 群/频道消息批量删除：`/v1/channels/messages/delete/*`
- 群/频道历史删除：`/v1/channels/history/delete/*`

先 preview 核对 matched/affected，再 execute。软删除记录仍可能在 Admin 审计视图中可见。

### 物理清除

物理清除不可逆，只用于已批准的数据销毁：

- 私聊历史：`/v1/private/history/purge/*`
- 群/频道历史：`/v1/channels/history/purge/*`

执行前必须：

1. 完成 PostgreSQL 备份并验证可恢复性。
2. 核对 owner、peer 或 channel ID，不凭昵称猜测。
3. 输入 API 要求的精确确认短语。
4. preview 并由第二人复核影响数量。
5. execute 后保存 command id、操作者、原因和时间。

物理清除不能通过重试猜测状态；网络中断时先查询命令结果或按相同 command id 做幂等重放。

## 8. 常见故障

| 现象 | 检查 |
|---|---|
| Admin 启动时报缺少凭据 | 确认 UI password/token、API token、session key 均已设置 |
| 页面能打开但写操作失败 | Core/Admin 的 API token 或 Admin API 地址不一致 |
| XLSX 一直 queued/running | 检查 Core worker、schema 96、数据库连接和 lease 状态 |
| 导出只有 ID 没有易读发送方 | 确认 Core/Admin 都是 1.0.2，未混用旧二进制 |
| 预览后执行返回 stale | 目标事实已变化，重新 preview |
| 头像返回 404 | 可能是无效头像或隐私裁剪，先按公开链接规则核对，不直接绕过隐私读取 |

## 9. API 调用底线

直接调用 Admin API 时使用 `Authorization: Bearer <token>`，但不要把真实 token 写进 shell history。建议从权限为 0600 的临时环境文件或受控 secret store 注入，执行后清理临时文件。完整字段、错误码和确认语义以 [Admin API v1](tz-admin-api-v1.md) 为准。
