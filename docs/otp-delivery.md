# OTP Webhook v1

本文件描述 `TELESRV_PHONE_CODE_DELIVERY_PROVIDER=webhook` 或 `TELESRV_EMAIL_CODE_DELIVERY_PROVIDER=webhook` 使用的固定协议。Webhook URL 必须是无 userinfo 的绝对 `http`/`https` URL；生产应使用 HTTPS。

## Request

服务端向 `TELESRV_OTP_WEBHOOK_URL` 发送 `POST` JSON：
# OTP delivery providers

`telesrv` owns OTP generation, storage, attempt limits, expiry, verification,
and consumption. A delivery provider receives an already-issued code and must
only deliver it. It must not generate a replacement code or decide whether an
authentication attempt succeeds.

## Routing

- `TELESRV_PHONE_CODE_DELIVERY_PROVIDER=development` preserves the local fixed
  code. `webhook` generates random SMS codes for login, registration,
  login-email reset fallback, and phone changes.
- `TELESRV_EMAIL_CODE_DELIVERY_PROVIDER=smtp` preserves direct SMTP delivery.
  `webhook` handles login-email, login-email setup, and login-email change.
- One Webhook endpoint may handle both channels. `channel` and `purpose` in the
  request select the downstream template/provider.

For an existing account, external delivery is additive: `auth.sendCode` and
`auth.resendCode` first commit the same code as a durable incoming message from
777000, then invoke the configured SMS or login-email provider. A provider
cannot replace or invalidate that App-code. A new phone and email setup/change
have no existing login dialog to receive the code, so those flows use only the
configured external provider.

## Webhook v1 request

`telesrv` sends one `POST` request and does not follow redirects:

```http
POST /v1/otp/deliveries HTTP/1.1
Content-Type: application/json
Accept: application/json
Idempotency-Key: otp_0193f0...
X-Telesrv-Timestamp: 1784275200
X-Telesrv-Signature: sha256=...
```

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
  "delivery_id": "otp_0193f0...",
  "purpose": "login_email",
  "channel": "email",
  "recipient": "alice@example.test",
  "code": "482913",
  "expires_at": "2026-07-17T16:05:00Z",
  "expires_in": 299,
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
Current purpose values are `login_email`, `login_sms`,
`login_email_setup`, `login_email_change`, and `change_phone`. Current channel
values are `email` and `sms`.

`delivery_id` is an opaque idempotency key. Replays of the same ID must not
send a second message. A resend that creates a new code has a new delivery ID.

When `TELESRV_OTP_WEBHOOK_SECRET` is non-empty, the signature is lowercase hex
HMAC-SHA256 over:

```text
<X-Telesrv-Timestamp>.<exact raw JSON request body>
```

## Response

An accepted request returns any 2xx response with this JSON shape:

```json
{
  "accepted": true,
  "message_id": "<provider-message-id>"
}
```

也可以返回 `204 No Content` 表示成功。其他 2xx 响应必须带布尔值 `accepted`；缺失或 JSON 不可读会被视为“投递结果未知”。

明确拒绝：
  "message_id": "provider-message-123"
}
```

`204 No Content` is also accepted. Other 2xx responses must explicitly contain
`"accepted": true`; a missing or malformed acknowledgement is treated as an
unknown outcome because the provider may already have sent the code.

An explicit rejection may use either a non-2xx status or `accepted: false`:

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
  "error_code": "RECIPIENT_INVALID",
  "retryable": false
}
```

The response body is capped at 64 KiB. For a flow without a durable 777000
fallback, an explicit rejection invalidates only the code attempt that
triggered that request. A transport error or invalid successful acknowledgement
preserves the code and returns its hash because the provider may already have
sent it. For an existing-account login, any provider failure is reported but
does not fail the RPC or invalidate the code: the durable 777000 copy remains
the authoritative fallback.

Webhook logs contain the opaque delivery ID, purpose, channel, status, and
transport error only. The code and recipient are not logged.

A runnable standard-library receiver is available at
[`cmd/otpwebhook-example`](../cmd/otpwebhook-example/README.md). It includes
signature/timestamp validation, request limits, idempotency, health checking,
and graceful shutdown. Its delivery function is intentionally a no-op adapter
and must be replaced with the user's email/SMS API call.
