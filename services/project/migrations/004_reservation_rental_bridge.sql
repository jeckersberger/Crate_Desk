ALTER TABLE reservations ADD COLUMN rental_requirement_id UUID;
ALTER TABLE reservations ADD COLUMN rental_revision BIGINT NOT NULL DEFAULT 0;
ALTER TABLE reservations ADD COLUMN allocation_id UUID;
CREATE UNIQUE INDEX reservations_rental_requirement ON reservations(tenant_id,rental_requirement_id) WHERE rental_requirement_id IS NOT NULL;

-- No project FK: preparation commits independently while the project row is locked.
-- Retain the original local payload for explicit legacy reconciliation history.
CREATE TABLE reservation_rental_operations (
 tenant_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 request_hash TEXT NOT NULL,
 command JSONB NOT NULL,
 original_reservation JSONB NOT NULL,
 result JSONB,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,operation_id)
);
