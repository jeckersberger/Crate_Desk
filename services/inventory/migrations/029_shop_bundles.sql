-- Sets can be offered in the web shop like single items (027).
ALTER TABLE equipment_bundles
    ADD COLUMN shop_visible BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN shop_description TEXT NOT NULL DEFAULT '';
CREATE INDEX equipment_shop_visible ON equipment(tenant_id) WHERE shop_visible;
