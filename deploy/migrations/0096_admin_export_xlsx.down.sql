DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM admin_exports WHERE format = 'xlsx') THEN
        RAISE EXCEPTION 'cannot downgrade migration 0096 while XLSX exports exist';
    END IF;
END $$;

DROP INDEX IF EXISTS admin_exports_worker_idx;

CREATE INDEX admin_exports_worker_idx
    ON admin_exports (status, lease_expires_at, created_at, export_id)
    WHERE conversation_type = 'private_owner'
      AND status IN ('queued', 'running');

ALTER TABLE admin_exports
    DROP CONSTRAINT admin_exports_format_check;

ALTER TABLE admin_exports
    ADD CONSTRAINT admin_exports_format_check CHECK (format = 'csv');
