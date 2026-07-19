# TZ Admin API v1 frozen contract

Status: frozen for the TZ management UI on 2026-07-19.

This document extends the existing bearer-token Admin API without changing the
semantics of existing routes such as `POST /v1/messages/delete` and
`POST /v1/messages/delete-history`. New UI work must use the explicit preview
and execute routes below.

## Common rules

- Base URL: the private Admin API listener configured by
  `TELESRV_ADMIN_API_ADDR`.
- Authentication: `Authorization: Bearer <admin-api-token>`.
- JSON requests and responses use `application/json; charset=utf-8`.
- `command_id` is a caller-generated UUID or another opaque value of at most
  128 characters. Execute calls are idempotent by `command_id`.
- Reusing a `command_id` with the same canonical request returns the original
  result with `already_executed=true`. Reusing it with a different request
  returns `409 idempotency_conflict`.
- `actor` and `reason` are mandatory for mutations. They are audit metadata;
  message text and export rows are never copied into audit records.
- Preview routes never mutate data and never emit client updates. They return a
  signed, short-lived `confirmation_token` bound to the actor, action, target,
  selection and current database facts. Tokens expire after 10 minutes.
- Execute routes require the exact preview token. A changed target/selection or
  changed relevant database facts returns `409 confirmation_stale`; the caller
  must preview again.
- A successful execute may be retried with the same `command_id` after the
  token has been consumed. A token cannot authorize a different command.
- Timestamps are UTC RFC3339. Numeric Telegram user/channel/message IDs are JSON
  numbers.
- Existing soft-delete semantics are preserved. Physical purge routes are
  separate and never call or masquerade as client soft-delete routes.

### Command response

All preview and execute command routes return:

```json
{
  "command_id": "uuid",
  "action": "messages.private.batch_delete",
  "status": "previewed|completed|failed|in_progress",
  "already_executed": false,
  "dry_run": true,
  "affected": 12,
  "message": "human-readable summary without message text",
  "confirmation_token": "opaque-token-only-on-preview",
  "confirmation_expires_at": "2026-07-19T02:00:00Z",
  "details": {}
}
```

## Pre-created internal accounts and registration gate

### `POST /v1/accounts/create/preview`

### `POST /v1/accounts/create/execute`

Request:

```json
{
  "command_id": "uuid",
  "actor": "admin-account-or-id",
  "reason": "employee onboarding",
  "phone": "8613800000000",
  "first_name": "San",
  "last_name": "Zhang",
  "username": "zhangsan",
  "password": "operator-supplied-secret"
}
```

`phone` is normalized digits without `+`; `first_name` is required;
`last_name` and `username` are optional. `password` is required and must contain
at least 8 Unicode code points. It is never returned, logged, or persisted in
Admin command/audit JSON. The preview reports conflicts but does not reserve
values. Execute atomically creates an ordinary non-bot, non-admin account and
its Argon2id login-password verifier.

Success `details`:

```json
{
  "user_id": 12345,
  "phone": "8613800000000",
  "first_name": "San",
  "last_name": "Zhang",
  "username": "zhangsan",
  "login_allowed": true,
  "registration_mode": "precreated_only"
}
```

### `GET /v1/registration-policy`

Response:

```json
{
  "mode": "precreated_only",
  "free_registration": false,
  "precreated_accounts_can_login": true
}
```

The server starts in `precreated_only` mode for TZ. `auth.signUp` cannot create
an account. The MTProto login contract is:

1. `auth.sendCode(phone_number, ...)` returns a short-lived, single-use
   `phone_code_hash` challenge without generating or delivering a code.
2. `auth.signIn(phone_number, phone_code_hash, phone_code)` carries the account
   password in `phone_code` inside encrypted MTProto.
3. Unknown accounts, accounts without a password, and incorrect passwords all
   fail with `PASSWORD_HASH_INVALID`. `auth.checkPassword` remains the separate
   Telegram SRP/2FA operation.

Fixed development codes and pre-upgrade login-code challenges are not valid
login proofs. Existing accounts migrated with no password cannot start a new
session until an administrator resets their password.

### `POST /v1/accounts/password/reset/preview`

### `POST /v1/accounts/password/reset/execute`

Request:

```json
{
  "command_id": "uuid",
  "actor": "admin-account-or-id",
  "reason": "account recovery",
  "user_id": 12345,
  "password": "operator-supplied-secret",
  "confirmation_token": "required-on-execute"
}
```

The preview token binds the account, a server-keyed password fingerprint, and
the current password version. Execute replaces the Argon2id verifier and
increments that version; the old password immediately stops authorizing new
logins. Retries with the same `command_id` are idempotent. Existing authorized
MTProto sessions are not revoked by this operation; `details.sessions_revoked`
is therefore explicitly `false`.

Success `details` contain only `user_id`, `password_changed_at`,
`password_version`, and `sessions_revoked`; no password or verifier is exposed.
Validation errors include `422 password_too_short` and `404 account_not_found`.

## Private-chat soft deletion

### `POST /v1/private/messages/delete/preview`

### `POST /v1/private/messages/delete/execute`

Request:

```json
{
  "command_id": "uuid",
  "actor": "admin-account-or-id",
  "reason": "moderation case",
  "owner_user_id": 1001,
  "peer_user_id": 1002,
  "message_ids": [41, 42],
  "revoke": true,
  "confirmation_token": "required-on-execute"
}
```

`revoke=true` uses the existing private-dialog revoke-for-both update semantics.
`revoke=false` preserves the existing owner-side soft-delete semantics. Preview
returns found/missing IDs, `affected`, both participant IDs and the update scope
without returning message text.

### `POST /v1/private/history/delete/preview`

### `POST /v1/private/history/delete/execute`

Request fields are the same target and command fields, replacing `message_ids`
with optional `max_message_id`, `min_date`, `max_date`, and `revoke`. This is
the existing soft clear-history operation and does not physically remove
retained rows.

## Group/channel soft deletion

### `POST /v1/channels/messages/delete/preview`

### `POST /v1/channels/messages/delete/execute`

Request:

```json
{
  "command_id": "uuid",
  "actor": "admin-account-or-id",
  "reason": "moderation case",
  "channel_id": 2001,
  "message_ids": [11, 12],
  "revoke": true,
  "confirmation_token": "required-on-execute"
}
```

`channel_id` covers basic groups represented by a channel/supergroup in the
current gramsrv data model. Execute uses channel message deletion, channel pts
and channel update fan-out; it must not call the private-dialog delete path.
`revoke=false` is rejected for batch group deletion because there is no single
admin-side local history view to clear.

### `POST /v1/channels/history/delete/preview`

### `POST /v1/channels/history/delete/execute`

Request fields are the same target and command fields, with optional
`max_message_id`, `min_date`, and `max_date`. Execute soft-deletes the selected
group history and emits the appropriate channel deletion update(s). Preview
returns the matched row count and bounded message-ID summary, never bodies.

## Account-owner private record view

### `GET /v1/private/conversations`

Query parameters:

- `owner_user_id` is required and must identify an existing account.
- `from` and `to` are optional inclusive RFC3339 timestamps. `from` must not
  exceed `to`.
- `limit` defaults to 50 and is capped at 200.
- `cursor` is an opaque continuation token returned by the preceding page.

The response contains `owner_user_id`, `snapshot_box_id`, `items`, `has_more`,
and `next_cursor`. Each item contains only:

```json
{
  "peer_user_id": 1002,
  "peer": {
    "id": 1002,
    "username": "peer",
    "first_name": "Peer",
    "last_name": "Account",
    "display_name": "Peer Account"
  },
  "last_message_at": "2026-07-19T01:00:00Z",
  "message_count": 42
}
```

Conversation items are ordered by `last_message_at DESC, peer_user_id DESC`.
The owner's self/saved-message peer is not a counterparty and is excluded.
The list never contains message bodies, captions, media JSON or media-derived
summaries. The first page fixes an owner-side `snapshot_box_id`; subsequent
cursors bind the owner, time range and snapshot so a caller cannot silently
change filters while paging.

### `GET /v1/private/messages`

`owner_user_id` and `peer_user_id` are required. `from`, `to`, and `cursor`
have the same semantics as the conversation endpoint. `limit` defaults to 100
and is capped at 500. Rows are ordered by `sent_at DESC, message_id DESC` and
contain:

```json
{
  "owner_user_id": 1001,
  "peer_user_id": 1002,
  "message_id": 42,
  "sender_user_id": 1001,
  "sent_at": "2026-07-19T01:00:00Z",
  "outgoing": true,
  "deleted": false,
  "content": "authorized retained text or a media placeholder"
}
```

For media rows, `content` is only `[图片]`, `[音频]`, `[视频]`, or a sanitized
original `[文件名]`. Media bytes, media JSON, object paths, signed URLs and
storage credentials are never returned.

## Record export

### `POST /v1/exports`

Header: `Idempotency-Key: <opaque-key>`.

Request:

```json
{
  "actor": "admin-account-or-id",
  "reason": "authorized archive request",
  "conversation_type": "private|private_owner|channel",
  "owner_user_id": 1001,
  "peer_user_id": 1002,
  "channel_id": 2001,
  "from": "2026-07-01T00:00:00Z",
  "to": "2026-07-19T00:00:00Z",
  "format": "csv"
}
```

For `private`, `owner_user_id` and `peer_user_id` are required and
`channel_id` is forbidden. For `channel`, `channel_id` is required and the
private IDs are forbidden. For `private_owner`, `owner_user_id` is required and
both `peer_user_id` and `channel_id` are forbidden. `format` is `csv` in v1.

`private_owner` export is always generated as a background job. Its CSV columns
are `owner_user_id,peer_user_id,conversation_id,sent_at,sender_user_id,message_id,content`
and its stable ordering is `peer_user_id ASC, sent_at ASC, message_id ASC`.
Generation reads PostgreSQL in bounded pages and stores bounded chunks; download
streams those chunks and never loads the complete export into process memory.
The `conversation_id` value is `private:<owner_user_id>:<peer_user_id>`.

Response `202` (or `200` for an idempotent completed retry):

```json
{
  "export_id": "exp_uuid",
  "status": "queued|running|completed|failed|expired",
  "conversation_type": "private",
  "row_count": 0,
  "created_at": "2026-07-19T01:00:00Z",
  "completed_at": null,
  "expires_at": "2026-07-20T01:00:00Z",
  "download_url": null,
  "error_code": null
}
```

### `GET /v1/exports/{export_id}`

Returns the same export status. `download_url` is set only when completed.

### `GET /v1/exports/{export_id}/download`

Returns `text/csv; charset=utf-8` with `Content-Disposition: attachment`.
Media content is represented only as `[图片]`, `[音频]`, `[视频]`, or the
sanitized original `[文件名]`. No media bytes, storage paths, signed object
URLs, credentials, or deleted-message bodies appear outside authorized export
rows. The audit record stores filters and row count, not row content.

## Irreversible physical purge

### `POST /v1/private/history/purge/preview`

### `POST /v1/private/history/purge/execute`

Request:

```json
{
  "command_id": "uuid",
  "actor": "admin-account-or-id",
  "reason": "approved retention deletion ticket",
  "owner_user_id": 1001,
  "peer_user_id": 1002,
  "confirmation_token": "required-on-execute",
  "confirm_text": "PURGE PRIVATE HISTORY"
}
```

### `POST /v1/channels/history/purge/preview`

### `POST /v1/channels/history/purge/execute`

Request:

```json
{
  "command_id": "uuid",
  "actor": "admin-account-or-id",
  "reason": "approved retention deletion ticket",
  "channel_id": 2001,
  "confirmation_token": "required-on-execute",
  "confirm_text": "PURGE CHANNEL HISTORY"
}
```

Preview reports counts for message rows, update/difference rows, dispatch
outbox rows, reactions, replies/forwards, media references and search/read
indexes. Execute requires both the token and exact `confirm_text`, then deletes
all matching retained records and derived indexes in one PostgreSQL transaction.
Shared media blobs are deleted only when their post-transaction reference count
is zero. The purge command/audit record remains, containing IDs, counts,
approver metadata and result only; it contains no message text or media bytes.
Repeating the same execute command is successful and reports the original
counts. A new command against an already empty target succeeds with
`affected=0`.

## Error envelope and stable codes

```json
{
  "error": {
    "code": "confirmation_stale",
    "message": "preview no longer matches current data",
    "retryable": true,
    "details": {}
  }
}
```

| HTTP | code | Meaning |
| --- | --- | --- |
| 400 | `invalid_request` | Invalid JSON, fields, IDs, ranges or forbidden field combination. |
| 400 | `invalid_cursor` | Cursor is malformed or does not match the owner, peer, time range or snapshot. |
| 401 | `unauthorized` | Missing or invalid Admin API bearer token. |
| 404 | `account_not_found` | Account target does not exist. |
| 404 | `conversation_not_found` | Private pair or channel target does not exist. |
| 404 | `message_not_found` | Execute selection contains no resolvable message. |
| 409 | `account_exists` | Phone or username is already assigned. |
| 409 | `idempotency_conflict` | Command/key was reused with a different canonical request. |
| 409 | `command_in_progress` | The same command is currently executing. |
| 409 | `confirmation_stale` | Target facts changed since preview. |
| 409 | `export_not_ready` | Download requested before export completion. |
| 422 | `confirmation_required` | Execute omitted token or high-risk phrase. |
| 422 | `confirmation_invalid` | Token/phrase/action/actor/target does not match. |
| 410 | `confirmation_expired` | Preview token expired. |
| 410 | `export_expired` | Export result has expired. |
| 429 | `rate_limited` | Administrative safety rate limit was exceeded. |
| 500 | `internal_error` | Internal failure; no sensitive details are returned. |

MTProto registration-gate errors remain MTProto RPC errors and do not use this
HTTP envelope: `REGISTRATION_DISABLED` is returned for non-precreated phones;
existing frozen-account and authorization errors retain their current meanings.
