package domain

import (
	"context"

	"github.com/google/uuid"
)

type InsurancePolicyRepository interface {
	Create(ctx context.Context, policy *InsurancePolicy) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*InsurancePolicy, error)
	List(ctx context.Context, tenantID uuid.UUID, filter PolicyFilter) ([]*InsurancePolicy, int64, error)
	Update(ctx context.Context, policy *InsurancePolicy) error
	// Summary computes the totals of the tenant. today is YYYY-MM-DD.
	Summary(ctx context.Context, tenantID uuid.UUID, today string) (*Summary, error)
}

type InsuredEquipmentRepository interface {
	Add(ctx context.Context, eq *InsuredEquipment) error
	ListByPolicy(ctx context.Context, policyID uuid.UUID, tenantID uuid.UUID, filter EquipmentFilter) ([]*InsuredEquipment, int64, error)
	Remove(ctx context.Context, id uuid.UUID, policyID uuid.UUID, tenantID uuid.UUID) error
}

type InsuranceClaimRepository interface {
	// Create stores the claim together with its first history entry.
	Create(ctx context.Context, claim *InsuranceClaim, event *ClaimEvent) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*InsuranceClaim, error)
	List(ctx context.Context, tenantID uuid.UUID, filter ClaimFilter) ([]*InsuranceClaim, int64, error)
	// Update stores the editable data; it fails if the status has changed since the claim was read.
	Update(ctx context.Context, claim *InsuranceClaim) error
	// ChangeStatus stores the applied transition and its history entry atomically.
	ChangeStatus(ctx context.Context, claim *InsuranceClaim, event *ClaimEvent) error
	History(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) ([]*ClaimEvent, error)
}

// ReferenceChecker confirms that a device or project of another service belongs
// to the tenant and returns its name. authorization is the caller's bearer header.
type ReferenceChecker interface {
	Equipment(ctx context.Context, authorization string, tenantID, id uuid.UUID) (string, error)
	Project(ctx context.Context, authorization string, tenantID, id uuid.UUID) (string, error)
}
