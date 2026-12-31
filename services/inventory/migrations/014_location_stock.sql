-- Physical location balances start empty. Legacy equipment.location_id is metadata,
-- never evidence that the entire stock is physically in that location.
CREATE UNIQUE INDEX equipment_tenant_identity ON equipment(tenant_id,id);
CREATE TABLE equipment_location_stock (
    tenant_id UUID NOT NULL,
    equipment_id UUID NOT NULL,
    location_id UUID NOT NULL,
    quantity_available INTEGER NOT NULL DEFAULT 0 CHECK(quantity_available >= 0),
    quantity_blocked INTEGER NOT NULL DEFAULT 0 CHECK(quantity_blocked >= 0),
    PRIMARY KEY(tenant_id,equipment_id,location_id),
    FOREIGN KEY(tenant_id,equipment_id) REFERENCES equipment(tenant_id,id)
);
CREATE INDEX equipment_history_location ON equipment_history(tenant_id,equipment_id,created_at DESC,id DESC)
    WHERE action='stock.move_stock';
