-- App-Version je Gerät und vom Server angestoßenes Update.
-- Ein Update ist offen, solange update_version_code höher ist als app_version_code.
ALTER TABLE scanner_devices
    ADD COLUMN app_version TEXT,
    ADD COLUMN app_version_code INTEGER CHECK (app_version_code > 0),
    ADD COLUMN update_version_code INTEGER CHECK (update_version_code > 0),
    ADD COLUMN update_requested_at TIMESTAMPTZ;
