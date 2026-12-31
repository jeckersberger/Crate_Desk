-- Zeitpunkt, zu dem die Personendaten eines ausgeschiedenen Benutzers entfernt wurden.
-- Der Eintrag bleibt ohne Namen stehen, weil Belege und Protokolle auf seine Nummer verweisen.
ALTER TABLE users ADD COLUMN anonymized_at TIMESTAMPTZ;
