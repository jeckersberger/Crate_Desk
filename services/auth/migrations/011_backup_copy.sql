-- Zweiter Speicherort für Sicherungen. Er gilt für die ganze Installation, daher genau
-- eine Zeile. Kennwörter liegen nur verschlüsselt in secret.
CREATE TABLE IF NOT EXISTS backup_copy (
    id BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    kind TEXT NOT NULL CHECK (kind IN ('folder', 'webdav')),
    url TEXT NOT NULL DEFAULT '',
    username TEXT NOT NULL DEFAULT '',
    fingerprint TEXT NOT NULL DEFAULT '',
    keep_days INTEGER NOT NULL CHECK (keep_days >= 0),
    secret BYTEA NOT NULL,
    last_success_at TIMESTAMPTZ,
    last_file TEXT NOT NULL DEFAULT '',
    last_failure_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
