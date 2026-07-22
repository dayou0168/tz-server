# OTP Webhook v1

本文件描述 `TELESRV_PHONE_CODE_DELIVERY_PROVIDER=webhook` 或 `TELESRV_EMAIL_CODE_DELIVERY_PROVIDER=webhook` 使用的固定协议。Webhook URL 必须是无 userinfo 的绝对 `http`/`https` URL；生产应使用 HTTPS。

## Request

服务端向 `TELESRV_OTP_WEBHOOK_URL` 发送 `POST` JSON：

```json
{
  "version": "1",
  "delivery_id": "otp_<unique-id>",
  "purpose": "login_sms",
  "channel": "sms",
  "recipient": "<recipient>",
  "code": "<one-time-code>",
  "expires_at": "<RFC3339 UTC timestamp>",
  "expires_in": 300,
  "locale": "zh-CN"
}
```

字段约束：

- `purpose`：`login_email`、`login_sms`、`login_email_setup`、`login_email_change` 或 `change_phone`。
- `channel`：`email` 或 `sms`。
- `delivery_id`：同一次投递的幂等键，也会写入 `Idempotency-Key` header。
- `locale` 可省略；`expires_in` 至少为 1 秒。

Headers：

```text
Content-Type: application/json
Accept: application/json
Idempotency-Key: <delivery_id>
X-Telesrv-Timestamp: <unix-seconds>
X-Telesrv-Signature: sha256=<hex-hmac>
```

只有设置 `TELESRV_OTP_WEBHOOK_SECRET` 时才发送签名。签名内容为：

```text
HMAC-SHA256(secret, X-Telesrv-Timestamp + "." + raw_request_body)
```

Provider 应校验时间戳、签名并按 `delivery_id` 幂等处理。服务端不跟随 HTTP redirect，避免 OTP 被转发到未知目标。

## Response

成功接收：

```json
{
  "accepted": true,
  "message_id": "<provider-message-id>"
}
```

也可以返回 `204 No Content` 表示成功。其他 2xx 响应必须带布尔值 `accepted`；缺失或 JSON 不可读会被视为“投递结果未知”。

明确拒绝：

```json
{
  "accepted": false,
  "error_code": "RATE_LIMITED",
  "retryable": true
}
```

非 2xx 会被视为拒绝；`429` 和 `5xx` 自动视为可重试。响应正文上限为 64 KiB。

## Failure semantics

- 连接失败、超时、成功响应不可读或缺少 `accepted`：结果未知，验证码保持可用，因为 provider 可能已接收。
- 明确 `accepted=false` 或非 2xx：投递被拒绝，调用方可以使对应验证码失效。
- Webhook 请求含 OTP 明文，接收方日志不得记录完整请求体；secret、code 和 recipient 都按敏感数据管理。

相关配置见[中文配置参数手册](configuration.zh-CN.md)和[英文配置参数手册](configuration.en.md)。
