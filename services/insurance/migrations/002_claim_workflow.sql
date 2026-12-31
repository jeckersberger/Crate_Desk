-- Beträge in Cent: INTEGER läuft bei rund 21 Mio. Euro über.
ALTER TABLE insurance_policies
    ALTER COLUMN coverage_amount TYPE BIGINT,
    ALTER COLUMN deductible TYPE BIGINT,
    ALTER COLUMN premium TYPE BIGINT;

ALTER TABLE insured_equipment
    ALTER COLUMN insured_value TYPE BIGINT,
    ADD COLUMN tenant_id UUID,
    ADD COLUMN equipment_name VARCHAR(255);

UPDATE insured_equipment e
SET tenant_id = p.tenant_id
FROM insurance_policies p
WHERE p.id = e.policy_id;

ALTER TABLE insured_equipment ALTER COLUMN tenant_id SET NOT NULL;

ALTER TABLE insurance_claims
    ALTER COLUMN damage_amount TYPE BIGINT,
    ALTER COLUMN claim_amount TYPE BIGINT,
    ALTER COLUMN status SET DEFAULT 'reported',
    ADD COLUMN project_id UUID,
    ADD COLUMN equipment_name VARCHAR(255),
    ADD COLUMN project_name VARCHAR(255),
    ADD COLUMN damage_type VARCHAR(50) NOT NULL DEFAULT 'other',
    ADD COLUMN approved_amount BIGINT,
    ADD COLUMN paid_amount BIGINT,
    ADD COLUMN insurer_notes TEXT,
    ADD COLUMN rejection_reason TEXT,
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- Nullwerte aus Altbeständen, die der Dienst nicht lesen könnte.
UPDATE insurance_policies SET coverage_type = 'all_risk' WHERE coverage_type IS NULL;
UPDATE insurance_policies SET coverage_amount = COALESCE(coverage_amount, 0),
    deductible = COALESCE(deductible, 0), premium = COALESCE(premium, 0), is_active = COALESCE(is_active, TRUE)
WHERE coverage_amount IS NULL OR deductible IS NULL OR premium IS NULL OR is_active IS NULL;
UPDATE insured_equipment SET insured_value = 0 WHERE insured_value IS NULL;
UPDATE insurance_claims SET damage_amount = COALESCE(damage_amount, 0), claim_amount = COALESCE(claim_amount, 0)
WHERE damage_amount IS NULL OR claim_amount IS NULL;

CREATE TABLE insurance_claim_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    claim_id UUID NOT NULL REFERENCES insurance_claims(id) ON DELETE CASCADE,
    tenant_id UUID NOT NULL,
    from_status VARCHAR(50),
    to_status VARCHAR(50) NOT NULL,
    amount BIGINT,
    notes TEXT,
    changed_by UUID,
    changed_by_email VARCHAR(255),
    changed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Der frühere Verlauf ist unbekannt; nur der vorhandene Stand wird als solcher vermerkt.
-- 'submitted' war der alte Startstatus und entspricht 'reported'. Andere fremde Werte
-- konnten bisher ungeprüft gespeichert werden; sie beginnen neu und bleiben im Vermerk lesbar.
INSERT INTO insurance_claim_events (claim_id, tenant_id, to_status, notes)
SELECT id, tenant_id,
    CASE WHEN known THEN status ELSE 'reported' END,
    CASE WHEN known OR status IS NULL OR status = 'submitted'
        THEN 'Bestehender Status bei Einführung des Verlaufs übernommen'
        ELSE 'Unbekannter früherer Status "' || status || '" auf Gemeldet zurückgesetzt' END
FROM (
    SELECT id, tenant_id, status, COALESCE(status IN (
        'reported', 'assessed', 'documented', 'repair_approved',
        'claim_submitted', 'claim_approved', 'closed'), FALSE) AS known
    FROM insurance_claims
) existing;

UPDATE insurance_claims c SET status = e.to_status
FROM insurance_claim_events e
WHERE e.claim_id = c.id AND c.status IS DISTINCT FROM e.to_status;

ALTER TABLE insurance_claims
    ALTER COLUMN status SET NOT NULL,
    ADD CONSTRAINT insurance_claims_status_check CHECK (status IN (
        'reported', 'assessed', 'documented', 'repair_approved',
        'claim_submitted', 'claim_approved', 'closed', 'rejected'));

CREATE INDEX idx_insurance_claim_events_claim ON insurance_claim_events(tenant_id, claim_id, changed_at);
CREATE INDEX idx_insured_equipment_tenant ON insured_equipment(tenant_id, policy_id, equipment_id);
CREATE INDEX idx_insurance_policies_end_date ON insurance_policies(tenant_id, end_date);
