DROP INDEX IF EXISTS message_boxes_admin_owner_private_seek_idx;
DROP TABLE IF EXISTS admin_export_chunks;
DROP INDEX IF EXISTS admin_exports_worker_idx;

ALTER TABLE admin_exports
    DROP COLUMN IF EXISTS lease_expires_at,
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS started_at,
    DROP COLUMN IF EXISTS snapshot_message_id;

DELETE FROM admin_export_audit_logs
WHERE conversation_type = 'private_owner';

DELETE FROM admin_exports
WHERE conversation_type = 'private_owner';

ALTER TABLE admin_exports
    DROP CONSTRAINT admin_exports_target_check;

ALTER TABLE admin_exports
    ADD CONSTRAINT admin_exports_target_check CHECK (
        (conversation_type = 'private' AND owner_user_id > 0 AND peer_user_id > 0 AND channel_id = 0)
        OR (conversation_type = 'channel' AND owner_user_id = 0 AND peer_user_id = 0 AND channel_id > 0)
    );

ALTER TABLE admin_exports
    DROP CONSTRAINT admin_exports_type_check;

ALTER TABLE admin_exports
    ADD CONSTRAINT admin_exports_type_check CHECK (
        conversation_type IN ('private', 'channel')
    );
