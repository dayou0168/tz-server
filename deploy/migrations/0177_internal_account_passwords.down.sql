ALTER TABLE users DROP CONSTRAINT IF EXISTS users_login_password_state_check;
ALTER TABLE users
    DROP COLUMN IF EXISTS login_password_version,
    DROP COLUMN IF EXISTS login_password_changed_at,
    DROP COLUMN IF EXISTS login_password_hash;
