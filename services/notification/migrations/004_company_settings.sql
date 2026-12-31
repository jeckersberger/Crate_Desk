-- Arten von Hinweisen, die eine Firma für alle Benutzer abschaltet. Ohne Eintrag gilt: an.
CREATE TABLE notification_company_settings (
    tenant_id UUID NOT NULL,
    type VARCHAR(100) NOT NULL,
    enabled BOOLEAN NOT NULL,
    updated_by UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, type)
);
