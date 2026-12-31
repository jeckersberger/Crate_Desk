-- Ein vom Administrator vergebenes Startpasswort muss beim ersten Anmelden ersetzt werden.
ALTER TABLE users ADD COLUMN IF NOT EXISTS must_change_password BOOLEAN NOT NULL DEFAULT false;

-- Bekannte Herkunft einer Anmeldung: Suche nach früheren Sitzungen derselben Person.
CREATE INDEX IF NOT EXISTS idx_sessions_user_ip ON sessions (user_id, ip_address);
