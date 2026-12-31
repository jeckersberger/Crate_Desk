-- Prepared for the web shop: nothing is public unless it is switched on.
ALTER TABLE equipment
    ADD COLUMN shop_visible BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN shop_description TEXT NOT NULL DEFAULT '';

-- Accessories belong to one item and are offered whenever it is assigned to a
-- project. Bundles are different: named lists of equipment types for quotes.
-- The service keeps the links free of cycles.
CREATE TABLE equipment_accessories (
    tenant_id UUID NOT NULL,
    equipment_id UUID NOT NULL,
    accessory_id UUID NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity BETWEEN 1 AND 1000),
    required BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, equipment_id, accessory_id),
    FOREIGN KEY (tenant_id, equipment_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, accessory_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE,
    CHECK (equipment_id <> accessory_id)
);
CREATE INDEX equipment_accessories_used_by ON equipment_accessories(tenant_id, accessory_id);
