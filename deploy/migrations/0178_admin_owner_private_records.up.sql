ALTER TABLE admin_exports
    DROP CONSTRAINT IF EXISTS admin_exports_target_check;

ALTER TABLE admin_exports
    ADD CONSTRAINT admin_exports_target_check CHECK (
        (conversation_type = 'private' AND owner_user_id > 0 AND peer_user_id > 0 AND channel_id = 0)
        OR (conversation_type = 'private_owner' AND owner_user_id > 0 AND peer_user_id = 0 AND channel_id = 0)
        OR (conversation_type = 'channel' AND owner_user_id = 0 AND peer_user_id = 0 AND channel_id > 0)
    );

ALTER TABLE admin_exports
    DROP CONSTRAINT IF EXISTS admin_exports_type_check;

ALTER TABLE admin_exports
    ADD CONSTRAINT admin_exports_type_check CHECK (
        conversation_type IN ('private', 'private_owner', 'channel')
    );

ALTER TABLE admin_exports
    ADD COLUMN IF NOT EXISTS snapshot_message_id bigint NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS started_at timestamptz,
    ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS lease_expires_at timestamptz;

CREATE INDEX IF NOT EXISTS admin_exports_worker_idx
    ON admin_exports (status, lease_expires_at, created_at, export_id)
    WHERE conversation_type = 'private_owner'
      AND status IN ('queued', 'running');

CREATE TABLE IF NOT EXISTS admin_export_chunks (
    export_id text NOT NULL REFERENCES admin_exports(export_id) ON DELETE CASCADE,
    chunk_no integer NOT NULL,
    content bytea NOT NULL,
    row_count integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (export_id, chunk_no),
    CONSTRAINT admin_export_chunks_number_check CHECK (chunk_no >= 0),
    CONSTRAINT admin_export_chunks_rows_check CHECK (row_count >= 0)
);

-- Admin record queries intentionally include retained soft-deleted rows.  The
-- existing client read-model indexes are partial on NOT deleted and therefore
-- cannot serve this account-owner view.
CREATE INDEX IF NOT EXISTS message_boxes_admin_owner_private_seek_idx
    ON message_boxes (owner_user_id, peer_id, message_date DESC, box_id DESC)
    WHERE peer_type = 'user';
