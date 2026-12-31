-- Für die Gliederung des Angebots: Kategorie, Verbrauchsmaterial und Preis je Tag. Der Preis
-- je Tag ist 0, wenn sich der Gesamtpreis nicht aus vollen Tagen zusammensetzt.
ALTER TABLE shop_order_items
    ADD COLUMN category TEXT NOT NULL DEFAULT '',
    ADD COLUMN consumable BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN day_rate_net BIGINT NOT NULL DEFAULT 0;
