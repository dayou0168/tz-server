CREATE TABLE mobile_push_devices (
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_type integer NOT NULL,
    token text NOT NULL CHECK (length(token) BETWEEN 1 AND 4096),
    app_sandbox boolean NOT NULL DEFAULT false,
    secret bytea NOT NULL DEFAULT ''::bytea CHECK (octet_length(secret) <= 512),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, token_type, token)
);

CREATE INDEX mobile_push_devices_token_idx ON mobile_push_devices (token_type, token);
