ALTER TABLE users
    ADD COLUMN IF NOT EXISTS passkey_enabled BOOLEAN NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS webauthn_credentials (
    credential_id BYTEA PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_encrypted BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS webauthn_credentials_user_idx ON webauthn_credentials (user_id);

CREATE TABLE IF NOT EXISTS webauthn_ceremonies (
    session_token_hash CHAR(64) NOT NULL REFERENCES auth_sessions(token_hash) ON DELETE CASCADE,
    ceremony_type TEXT NOT NULL CHECK (ceremony_type IN ('registration', 'login')),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    session_data JSONB NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (session_token_hash, ceremony_type)
);

CREATE INDEX IF NOT EXISTS webauthn_ceremonies_expiry_idx ON webauthn_ceremonies (expires_at);
