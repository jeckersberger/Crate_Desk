-- Personalanfragen laufen wie eine Leihe, ihre Positionen haben die Art "staff".
-- crew: wen der Verleiher eingeteilt hat, nur als Kennungen und nur in der eigenen Zeile.
-- Der Partner erfährt davon nichts.
ALTER TABLE federation_loans ADD COLUMN crew JSONB NOT NULL DEFAULT '[]';
