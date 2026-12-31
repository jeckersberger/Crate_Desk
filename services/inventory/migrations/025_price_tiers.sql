-- Beliebig viele Staffeln je Preisregel und allgemeine Mietfaktoren je Firma.
-- Nur Ergänzungen: Die bisherigen Spalten bleiben mit ihren Werten stehen, gerechnet
-- wird künftig nur noch mit den neuen. Prozente und Faktoren sind Basispunkte.
ALTER TABLE price_rules
    ADD COLUMN IF NOT EXISTS tiers JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(tiers) = 'array'),
    ADD COLUMN IF NOT EXISTS quantity_tiers JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(quantity_tiers) = 'array'),
    ADD COLUMN IF NOT EXISTS season_adjust_bp INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS use_company_factors BOOLEAN NOT NULL DEFAULT FALSE;

-- Die alte Berechnung prüfte zuerst Staffel 3. Begann sie nicht nach Staffel 2, kam
-- Staffel 2 ab dort nie zum Zug; dann wird nur übernommen, was wirklich galt.
UPDATE price_rules r SET tiers = converted.tiers
FROM (
    SELECT id, jsonb_agg(jsonb_build_object('from_days', from_days, 'kind', 'day_price', 'value', price) ORDER BY from_days) AS tiers
    FROM (
        SELECT id, GREATEST(tier2_from_days, 1) AS from_days, GREATEST(tier2_price_day, 0) AS price
        FROM price_rules
        WHERE tier2_from_days IS NOT NULL AND tier2_price_day IS NOT NULL
          AND (tier3_from_days IS NULL OR tier3_price_day IS NULL OR GREATEST(tier3_from_days, 1) > GREATEST(tier2_from_days, 1))
        UNION ALL
        SELECT id, GREATEST(tier3_from_days, 1), GREATEST(tier3_price_day, 0)
        FROM price_rules
        WHERE tier3_from_days IS NOT NULL AND tier3_price_day IS NOT NULL
    ) old_tiers
    GROUP BY id
) converted
WHERE converted.id = r.id;

UPDATE price_rules
SET quantity_tiers = jsonb_build_array(jsonb_build_object('from_quantity', GREATEST(qty_discount_threshold, 1), 'discount_bp', LEAST(qty_discount_pct, 100) * 100))
WHERE qty_discount_threshold IS NOT NULL AND qty_discount_pct > 0;

UPDATE price_rules
SET season_adjust_bp = LEAST(season_surcharge_pct, 1000) * 100
WHERE season_surcharge_pct > 0 AND season_start IS NOT NULL AND season_end IS NOT NULL;

CREATE TABLE IF NOT EXISTS price_settings (
    tenant_id UUID PRIMARY KEY,
    duration_factors JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(duration_factors) = 'array'),
    updated_by UUID,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
