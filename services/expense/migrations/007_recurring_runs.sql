-- Wiederkehrende Ausgaben werden jetzt wirklich angelegt. Bisher tat das niemand; überfällige
-- Einträge werden deshalb pausiert, damit nicht auf einen Schlag alte Ausgaben entstehen.
ALTER TABLE recurring_expenses
    ADD COLUMN IF NOT EXISTS vat_rate INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS vendor TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS payment_method VARCHAR(20) NOT NULL DEFAULT 'bank_transfer',
    -- Gewünschter Monatstag: Aus dem 31. wird im Februar der 28. und im März wieder der 31.
    ADD COLUMN IF NOT EXISTS anchor_day SMALLINT NOT NULL DEFAULT 1 CHECK (anchor_day BETWEEN 1 AND 31);

UPDATE recurring_expenses SET is_active = FALSE
WHERE is_active IS NULL OR next_date IS NULL OR next_date < CURRENT_DATE OR amount <= 0 OR btrim(name) = ''
   OR frequency NOT IN ('weekly','monthly','quarterly','half_yearly','yearly');
UPDATE recurring_expenses SET frequency = 'monthly' WHERE frequency NOT IN ('weekly','monthly','quarterly','half_yearly','yearly');
UPDATE recurring_expenses SET next_date = CURRENT_DATE WHERE next_date IS NULL;
UPDATE recurring_expenses SET anchor_day = EXTRACT(DAY FROM next_date);
ALTER TABLE recurring_expenses ALTER COLUMN next_date SET NOT NULL, ALTER COLUMN is_active SET NOT NULL;
CREATE INDEX IF NOT EXISTS idx_recurring_due ON recurring_expenses(next_date) WHERE is_active;

-- Je Termin entsteht höchstens eine Ausgabe, auch nach Neustart oder bei zwei Diensten. Kein
-- Fremdschlüssel: Festgeschriebene Ausgaben dürfen sich beim Löschen der Vorlage nicht ändern.
ALTER TABLE expenses
    ADD COLUMN IF NOT EXISTS recurring_id UUID,
    ADD COLUMN IF NOT EXISTS recurring_date DATE;
CREATE UNIQUE INDEX IF NOT EXISTS expenses_one_per_term ON expenses(recurring_id, recurring_date) WHERE recurring_id IS NOT NULL;
