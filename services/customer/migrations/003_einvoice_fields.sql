-- Angaben für die E-Rechnung. USt-IdNr. (vat_id, seit 002) und Steuernummer standen
-- bisher gemeinsam in tax_id; hier werden sie getrennt.
ALTER TABLE customers ADD COLUMN IF NOT EXISTS tax_number VARCHAR(50);
ALTER TABLE customers ADD COLUMN IF NOT EXISTS leitweg_id VARCHAR(46);
ALTER TABLE customers ADD COLUMN IF NOT EXISTS electronic_address VARCHAR(255);
ALTER TABLE customers ADD COLUMN IF NOT EXISTS electronic_address_scheme VARCHAR(4);

-- Nur eindeutige USt-IdNrn. wandern nach vat_id, alles andere bleibt wörtlich als
-- Steuernummer erhalten. tax_id selbst bleibt unverändert stehen.
WITH split AS (
    SELECT id, tax_id,
           regexp_replace(regexp_replace(upper(tax_id), '[[:space:]./-]', '', 'g'), '^GR', 'EL') AS code
    FROM customers
    WHERE COALESCE(tax_id, '') <> '' AND COALESCE(vat_id, '') = '' AND COALESCE(tax_number, '') = ''
), typed AS (
    SELECT id, tax_id, code, code ~ ('^(' ||
        'ATU[0-9]{8}|BE[01][0-9]{9}|BG[0-9]{9,10}|CHE[0-9]{9}(MWST|TVA|IVA)?|CY[0-9]{8}[A-Z]|CZ[0-9]{8,10}|' ||
        'DE[0-9]{9}|DK[0-9]{8}|EE[0-9]{9}|EL[0-9]{9}|ES[0-9A-Z][0-9]{7}[0-9A-Z]|FI[0-9]{8}|' ||
        'FR[0-9A-Z]{2}[0-9]{9}|GB([0-9]{9}|[0-9]{12}|(GD|HA)[0-9]{3})|HR[0-9]{11}|HU[0-9]{8}|IE[0-9][0-9A-Z+*][0-9]{5}[A-Z]{1,2}|IT[0-9]{11}|' ||
        'LT([0-9]{9}|[0-9]{12})|LU[0-9]{8}|LV[0-9]{11}|MT[0-9]{8}|NL[0-9A-Z+*]{12}|PL[0-9]{10}|' ||
        'PT[0-9]{9}|RO[0-9]{2,10}|SE[0-9]{12}|SI[0-9]{8}|SK[0-9]{10}|XI([0-9]{9}|[0-9]{12}|(GD|HA)[0-9]{3})' || ')$') AS is_vat
    FROM split
)
UPDATE customers c
SET vat_id = CASE WHEN typed.is_vat THEN typed.code END,
    tax_number = CASE WHEN typed.is_vat THEN NULL ELSE typed.tax_id END
FROM typed
WHERE c.id = typed.id;
