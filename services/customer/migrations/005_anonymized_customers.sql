-- Zeitpunkt, zu dem die Personendaten eines Kunden entfernt wurden. Der Datensatz selbst
-- bleibt mit Kunden- und Debitorennummer stehen, weil Rechnungen auf ihn verweisen.
ALTER TABLE customers ADD COLUMN anonymized_at TIMESTAMPTZ;
