CREATE TABLE IF NOT EXISTS crew_booking_requests (
    id UUID PRIMARY KEY,
    assignment_id UUID NOT NULL REFERENCES crew_assignments(id) ON DELETE CASCADE,
    crew_member_id UUID NOT NULL REFERENCES crew_members(id) ON DELETE CASCADE,
    project_id UUID NOT NULL,
    tenant_id UUID NOT NULL,
    crew_member_name VARCHAR(511) NOT NULL,
    crew_member_email VARCHAR(320) NOT NULL,
    project_name VARCHAR(255) NOT NULL,
    start_date DATE,
    end_date DATE,
    role VARCHAR(100),
    location VARCHAR(500),
    message TEXT,
    token_hash BYTEA NOT NULL UNIQUE,
    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'accepted', 'declined', 'alternative')),
    response_message TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    responded_at TIMESTAMPTZ,
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_crew_booking_requests_tenant
    ON crew_booking_requests(tenant_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_crew_booking_requests_pending_assignment
    ON crew_booking_requests(tenant_id, assignment_id) WHERE status = 'pending';
