-- Mengen mit bis zu drei Nachkommastellen, etwa 2,5 Stunden. Jede ganze Zahl bleibt
-- wertgleich. Ein Typwechsel löst keine Zeilen-Trigger aus: Abgeschlossene Rechnungen
-- behalten Summen, Prüfwert und gespeichertes XML unverändert.
ALTER TABLE invoice_items ALTER COLUMN quantity TYPE NUMERIC(18,3);
ALTER TABLE quote_items ALTER COLUMN quantity TYPE NUMERIC(18,3);
