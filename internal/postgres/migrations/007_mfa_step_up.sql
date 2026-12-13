ALTER TABLE auth_sessions
    ADD COLUMN IF NOT EXISTS mfa_verified_at TIMESTAMPTZ;

UPDATE auth_sessions
SET mfa_verified_at = created_at
WHERE mfa_verified = true AND mfa_verified_at IS NULL;
