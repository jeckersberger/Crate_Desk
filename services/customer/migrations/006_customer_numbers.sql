-- Kunden ohne eigene Nummer erhalten beim Anlegen die nächste freie: K-1001, K-1002, …
CREATE TABLE customer_number_counters (
    tenant_id UUID PRIMARY KEY,
    last_number INTEGER NOT NULL DEFAULT 1000
);

-- Bestehende Kunden ohne Nummer werden in der Reihenfolge ihrer Anlage nummeriert.
-- Der Zähler beginnt über allen Nummern dieser Form, die es schon gibt.
INSERT INTO customer_number_counters (tenant_id, last_number)
SELECT tenant_id, GREATEST(1000, COALESCE(MAX(substring(upper(customer_number) FROM '^K-([0-9]{1,8})$')::INTEGER), 0))
FROM customers GROUP BY tenant_id;

WITH numbered AS (
    SELECT c.id, k.last_number + ROW_NUMBER() OVER (PARTITION BY c.tenant_id ORDER BY c.created_at, c.id) AS number
    FROM customers c JOIN customer_number_counters k ON k.tenant_id = c.tenant_id
    WHERE btrim(COALESCE(c.customer_number, '')) = ''
)
UPDATE customers c SET customer_number = 'K-' || n.number FROM numbered n WHERE n.id = c.id;

UPDATE customers SET company_name = 'Anonymisierter Kunde ' || customer_number
WHERE anonymized_at IS NOT NULL AND company_name = 'Anonymisierter Kunde';

UPDATE customer_number_counters k SET last_number = GREATEST(k.last_number, COALESCE((
    SELECT MAX(substring(upper(customer_number) FROM '^K-([0-9]{1,8})$')::INTEGER) FROM customers c WHERE c.tenant_id = k.tenant_id), 0));
