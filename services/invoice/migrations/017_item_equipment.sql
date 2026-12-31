-- Gerät, zu dem eine Position gehört: Grundlage der Auswertung „Je Gerät“. Die Angabe steht
-- auf keinem Beleg und ist kein Teil des Prüfwerts; ältere Positionen bleiben ohne Gerät.
ALTER TABLE invoice_items ADD COLUMN equipment_id UUID;
ALTER TABLE quote_items ADD COLUMN equipment_id UUID;
