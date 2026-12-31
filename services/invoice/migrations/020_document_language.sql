-- Sprache von PDF und E-Mail je Beleg. Bestehende Belege bleiben deutsch; bei abgeschlossenen
-- Rechnungen schützt protect_finalized_invoice auch diese Spalte.
ALTER TABLE invoices ADD COLUMN language VARCHAR(10) NOT NULL DEFAULT 'de';
ALTER TABLE quotes ADD COLUMN language VARCHAR(10) NOT NULL DEFAULT 'de';
