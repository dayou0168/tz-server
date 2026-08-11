ALTER TABLE users
    ADD COLUMN IF NOT EXISTS login_password_hash text,
    ADD COLUMN IF NOT EXISTS login_password_changed_at timestamptz,
    ADD COLUMN IF NOT EXISTS login_password_version bigint NOT NULL DEFAULT 0;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'users'::regclass
          AND conname = 'users_login_password_state_check'
    ) THEN
        ALTER TABLE users
            ADD CONSTRAINT users_login_password_state_check CHECK (
                (login_password_hash IS NULL AND login_password_changed_at IS NULL AND login_password_version = 0)
                OR
                (login_password_hash IS NOT NULL AND login_password_hash <> '' AND login_password_changed_at IS NOT NULL AND login_password_version > 0)
            ) NOT VALID;
    END IF;
END
$$;

ALTER TABLE users VALIDATE CONSTRAINT users_login_password_state_check;
