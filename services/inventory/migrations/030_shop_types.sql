-- Im Webshop steht je Gerätetyp ein Artikel statt jedes Stück einzeln. Der Schalter am Typ gilt für alle Geräte des Typs.
ALTER TABLE equipment_types
    ADD COLUMN shop_visible BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN shop_description TEXT NOT NULL DEFAULT '';

-- Vorhandene Schalter der Geräte: Der Typ wird nur freigegeben, wenn alle seine nutzbaren Geräte freigegeben waren.
-- So wird nichts öffentlich, was jemand bewusst zurückgehalten hat. Der Text kommt mit, wenn er eindeutig ist.
UPDATE equipment_types t SET
    shop_visible = d.all_visible,
    shop_description = CASE WHEN d.texts = 1 THEN d.text ELSE '' END
FROM (
    SELECT tenant_id, equipment_type_id, bool_and(shop_visible) AS all_visible,
        COUNT(DISTINCT NULLIF(btrim(shop_description), '')) AS texts, MAX(NULLIF(btrim(shop_description), '')) AS text
    FROM equipment
    WHERE equipment_type_id IS NOT NULL AND COALESCE(is_active, FALSE) AND status <> 'retired' AND condition <> 'decommissioned'
    GROUP BY tenant_id, equipment_type_id
) d
WHERE d.tenant_id = t.tenant_id AND d.equipment_type_id = t.id AND (d.all_visible OR d.texts = 1);
