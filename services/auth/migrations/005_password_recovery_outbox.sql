-- Recovery credentials are encrypted outside PostgreSQL before insertion.
-- Existing recovery tokens remain hashed; no migration exposes their values.
CREATE UNIQUE INDEX IF NOT EXISTS idx_password_reset_hash_unique
    ON password_reset_tokens(token_hash);
CREATE INDEX IF NOT EXISTS idx_password_reset_user_created
    ON password_reset_tokens(tenant_id, user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS password_recovery_jobs (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_id UUID NOT NULL UNIQUE REFERENCES password_reset_tokens(id) ON DELETE CASCADE,
    ciphertext BYTEA NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    attempts INTEGER NOT NULL DEFAULT 0,
    lease_id UUID,
    lease_until TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','delivered','expired','cancelled')),
    last_code TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_password_recovery_due
    ON password_recovery_jobs(next_attempt_at) WHERE status = 'pending';
