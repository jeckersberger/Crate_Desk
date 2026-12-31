package domain

import (
	"context"

	"github.com/google/uuid"
)

type AuditLogRepository interface {
	// Append links the entry to the chain of its tenant. An entry that already exists is kept unchanged.
	Append(ctx context.Context, entry *AuditLog) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*AuditLog, error)
	List(ctx context.Context, tenantID uuid.UUID, filter AuditLogFilter) ([]*AuditLog, int64, error)
	// Each visits the matching entries in chain order; chainOnly leaves out rows without a verifiable checksum.
	Each(ctx context.Context, tenantID uuid.UUID, filter AuditLogFilter, chainOnly bool, visit func(*AuditLog) error) error
}

type AuditPolicyRepository interface {
	Create(ctx context.Context, policy *AuditPolicy) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*AuditPolicy, error)
	List(ctx context.Context, tenantID uuid.UUID, filter AuditPolicyFilter) ([]*AuditPolicy, int64, error)
	Update(ctx context.Context, policy *AuditPolicy) error
}
