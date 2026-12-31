-- Angaben, die CrateDesk aus einem Beleg gelesen hat und die noch niemand bestätigt hat.
ALTER TABLE expenses ADD COLUMN IF NOT EXISTS review_fields TEXT[] NOT NULL DEFAULT '{}';
CREATE INDEX IF NOT EXISTS idx_expenses_review ON expenses(tenant_id) WHERE review_fields <> '{}';
