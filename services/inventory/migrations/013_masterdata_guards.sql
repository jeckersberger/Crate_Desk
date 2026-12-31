-- The original single-column foreign keys do not enforce tenant ownership.
-- Guard new references without rewriting historical rows or changing SET NULL deletes.
CREATE FUNCTION guard_inventory_category_ref() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id THEN
            RAISE EXCEPTION 'tenant_id cannot change' USING ERRCODE = '23514';
        END IF;
        IF NEW.category_id IS NOT DISTINCT FROM OLD.category_id THEN
            RETURN NEW;
        END IF;
    END IF;
    IF NEW.category_id IS NOT NULL THEN
        PERFORM 1 FROM categories WHERE id = NEW.category_id AND tenant_id = NEW.tenant_id FOR KEY SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'category belongs to another tenant or does not exist' USING ERRCODE = '23503';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_equipment_category_tenant BEFORE INSERT OR UPDATE OF category_id, tenant_id ON equipment
    FOR EACH ROW EXECUTE FUNCTION guard_inventory_category_ref();
CREATE TRIGGER trg_equipment_type_category_tenant BEFORE INSERT OR UPDATE OF category_id, tenant_id ON equipment_types
    FOR EACH ROW EXECUTE FUNCTION guard_inventory_category_ref();

CREATE FUNCTION guard_inventory_equipment_type_ref() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id THEN
            RAISE EXCEPTION 'tenant_id cannot change' USING ERRCODE = '23514';
        END IF;
        IF NEW.equipment_type_id IS NOT DISTINCT FROM OLD.equipment_type_id THEN
            RETURN NEW;
        END IF;
    END IF;
    IF NEW.equipment_type_id IS NOT NULL THEN
        PERFORM 1 FROM equipment_types WHERE id = NEW.equipment_type_id AND tenant_id = NEW.tenant_id FOR KEY SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'equipment type belongs to another tenant or does not exist' USING ERRCODE = '23503';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_equipment_type_tenant BEFORE INSERT OR UPDATE OF equipment_type_id, tenant_id ON equipment
    FOR EACH ROW EXECUTE FUNCTION guard_inventory_equipment_type_ref();

CREATE FUNCTION guard_inventory_parent_category_ref() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.tenant_id IS DISTINCT FROM OLD.tenant_id THEN
            RAISE EXCEPTION 'tenant_id cannot change' USING ERRCODE = '23514';
        END IF;
        IF NEW.parent_id IS NOT DISTINCT FROM OLD.parent_id THEN
            RETURN NEW;
        END IF;
    END IF;
    IF NEW.parent_id IS NOT NULL THEN
        PERFORM 1 FROM categories WHERE id = NEW.parent_id AND tenant_id = NEW.tenant_id FOR KEY SHARE;
        IF NOT FOUND THEN
            RAISE EXCEPTION 'parent category belongs to another tenant or does not exist' USING ERRCODE = '23503';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_category_parent_tenant BEFORE INSERT OR UPDATE OF parent_id, tenant_id ON categories
    FOR EACH ROW EXECUTE FUNCTION guard_inventory_parent_category_ref();

-- Optimistic timestamp comparisons need a new value even for rapid updates.
CREATE FUNCTION advance_masterdata_updated_at() RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at := GREATEST(NEW.updated_at, OLD.updated_at + INTERVAL '1 microsecond');
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER zz_equipment_updated_at_monotonic BEFORE UPDATE ON equipment
    FOR EACH ROW EXECUTE FUNCTION advance_masterdata_updated_at();
CREATE TRIGGER zz_equipment_type_updated_at_monotonic BEFORE UPDATE ON equipment_types
    FOR EACH ROW EXECUTE FUNCTION advance_masterdata_updated_at();

CREATE TABLE equipment_type_history (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    equipment_type_id UUID NOT NULL REFERENCES equipment_types(id) ON DELETE CASCADE,
    action VARCHAR(50) NOT NULL,
    user_id UUID NOT NULL,
    details JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX equipment_type_history_lookup ON equipment_type_history(tenant_id, equipment_type_id, created_at DESC);
CREATE INDEX equipment_tenant_type_lookup ON equipment(tenant_id, equipment_type_id);
