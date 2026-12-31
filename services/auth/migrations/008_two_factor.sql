-- Anmeldung in zwei Schritten (TOTP). Der Schlüssel liegt nur verschlüsselt in der
-- Datenbank, Wiederherstellungscodes und Zwischenkennungen nur als Prüfsumme.
ALTER TABLE tenants ADD COLUMN IF NOT EXISTS require_two_factor BOOLEAN NOT NULL DEFAULT false;

-- Sitzungen und QR-Codes merken sich, ob der zweite Schritt erfüllt war. Sobald eine
-- Person ihn einschaltet, lässt sich eine Sitzung ohne ihn nicht mehr verlängern.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS second_factor BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE qr_login_tokens ADD COLUMN IF NOT EXISTS second_factor BOOLEAN NOT NULL DEFAULT false;
-- Ein QR-Code gilt nur, solange die Sitzung läuft, die ihn erzeugt hat.
ALTER TABLE qr_login_tokens ADD COLUMN IF NOT EXISTS session_id UUID;

CREATE TABLE IF NOT EXISTS user_two_factor (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    secret BYTEA NOT NULL,
    enabled_at TIMESTAMPTZ,
    last_step BIGINT NOT NULL DEFAULT 0,
    attempts INTEGER NOT NULL DEFAULT 0,
    attempts_since TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_user_two_factor_tenant ON user_two_factor(tenant_id) WHERE enabled_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS two_factor_recovery_codes (
    user_id UUID NOT NULL REFERENCES user_two_factor(user_id) ON DELETE CASCADE,
    code_hash CHAR(64) NOT NULL,
    used_at TIMESTAMPTZ,
    PRIMARY KEY (user_id, code_hash)
);

CREATE TABLE IF NOT EXISTS two_factor_challenges (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash CHAR(64) NOT NULL UNIQUE,
    purpose TEXT NOT NULL CHECK (purpose IN ('verify', 'setup')),
    -- Prüfsumme des Passworteintrags: Ein neues Passwort macht offene Anmeldungen ungültig.
    credential_ref CHAR(64) NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_two_factor_challenges_user ON two_factor_challenges(user_id, created_at DESC);
