-- Benutzerkonto des Fahrers. Der Dienst schlaegt es beim Speichern der Tour beim
-- Crew-Dienst nach; es entscheidet, wer die eigene Tour bedienen darf.
-- Bestehende Touren bleiben leer, bis sie erneut gespeichert werden.
ALTER TABLE transport_orders ADD COLUMN IF NOT EXISTS driver_user_id UUID;

CREATE INDEX IF NOT EXISTS idx_transport_orders_driver_user
    ON transport_orders(tenant_id, driver_user_id, scheduled_at) WHERE driver_user_id IS NOT NULL;

-- Packlisten-Uebernahme zaehlt die Ladung der anderen Touren desselben Projekts.
CREATE INDEX IF NOT EXISTS idx_transport_orders_project_type
    ON transport_orders(tenant_id, project_id, type) WHERE project_id IS NOT NULL;
