-- Sprache neuer Belege für diesen Kunden, etwa "en"; leer bedeutet Deutsch.
ALTER TABLE customers ADD COLUMN IF NOT EXISTS document_language VARCHAR(10) NOT NULL DEFAULT '';
