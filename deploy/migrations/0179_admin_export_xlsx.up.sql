ALTER TABLE admin_exports
    DROP CONSTRAINT IF EXISTS admin_exports_format_check;

ALTER TABLE admin_exports
    ADD CONSTRAINT admin_exports_format_check CHECK (format IN ('csv', 'xlsx'));

DROP INDEX IF EXISTS admin_exports_worker_idx;

CREATE INDEX IF NOT EXISTS admin_exports_worker_idx
    ON admin_exports (status, lease_expires_at, created_at, export_id)
    WHERE (conversation_type = 'private_owner' OR format = 'xlsx')
      AND status IN ('queued', 'running');
