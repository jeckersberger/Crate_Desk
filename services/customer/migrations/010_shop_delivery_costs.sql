-- Lieferkosten im Webshop: auf Anfrage, pauschal, nach Postleitzahl oder nach Entfernung.
ALTER TABLE shop_settings ADD COLUMN delivery_pricing JSONB NOT NULL DEFAULT '{"mode": "request"}';
-- Netto. Leer: Der Preis stand bei der Bestellung nicht fest oder der Kunde holt ab.
ALTER TABLE shop_orders ADD COLUMN delivery_net BIGINT CHECK (delivery_net >= 0);
ALTER TABLE shop_orders ADD COLUMN delivery_km INTEGER CHECK (delivery_km >= 0);
