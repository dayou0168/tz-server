CREATE TABLE IF NOT EXISTS admin_exports (
    export_id text PRIMARY KEY,
    idempotency_key text NOT NULL UNIQUE,
    actor text NOT NULL,
    reason text NOT NULL,
    conversation_type varchar(16) NOT NULL,
    owner_user_id bigint NOT NULL DEFAULT 0,
    peer_user_id bigint NOT NULL DEFAULT 0,
    channel_id bigint NOT NULL DEFAULT 0,
    from_at timestamptz,
    to_at timestamptz,
    format varchar(8) NOT NULL DEFAULT 'csv',
    request_hash bytea NOT NULL,
    status varchar(16) NOT NULL,
    row_count integer NOT NULL DEFAULT 0,
    content bytea NOT NULL DEFAULT '\x',
    error_code text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    expires_at timestamptz NOT NULL,
    CONSTRAINT admin_exports_type_check CHECK (conversation_type IN ('private', 'channel')),
    CONSTRAINT admin_exports_format_check CHECK (format = 'csv'),
    CONSTRAINT admin_exports_status_check CHECK (status IN ('queued', 'running', 'completed', 'failed', 'expired')),
    CONSTRAINT admin_exports_target_check CHECK (
        (conversation_type = 'private' AND owner_user_id > 0 AND peer_user_id > 0 AND channel_id = 0)
        OR (conversation_type = 'channel' AND owner_user_id = 0 AND peer_user_id = 0 AND channel_id > 0)
    )
);

CREATE INDEX IF NOT EXISTS admin_exports_expiry_idx ON admin_exports (expires_at);

CREATE TABLE IF NOT EXISTS admin_export_audit_logs (
    export_id text PRIMARY KEY REFERENCES admin_exports(export_id) ON DELETE RESTRICT,
    actor text NOT NULL,
    reason text NOT NULL,
    conversation_type varchar(16) NOT NULL,
    owner_user_id bigint NOT NULL DEFAULT 0,
    peer_user_id bigint NOT NULL DEFAULT 0,
    channel_id bigint NOT NULL DEFAULT 0,
    from_at timestamptz,
    to_at timestamptz,
    format varchar(8) NOT NULL,
    row_count integer NOT NULL,
    status varchar(16) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS admin_blob_purge_queue (
    id bigserial PRIMARY KEY,
    backend text NOT NULL,
    object_key text NOT NULL,
    status varchar(16) NOT NULL DEFAULT 'pending',
    attempts integer NOT NULL DEFAULT 0,
    last_error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    CONSTRAINT admin_blob_purge_queue_object_unique UNIQUE (backend, object_key),
    CONSTRAINT admin_blob_purge_queue_status_check CHECK (status IN ('pending', 'completed'))
);

CREATE INDEX IF NOT EXISTS admin_blob_purge_queue_pending_idx ON admin_blob_purge_queue (id) WHERE status='pending';
