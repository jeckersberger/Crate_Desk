package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

type EquipmentRepo struct {
	pool *pgxpool.Pool
}

func NewEquipmentRepo(pool *pgxpool.Pool) *EquipmentRepo {
	return &EquipmentRepo{pool: pool}
}

func (r *EquipmentRepo) Add(ctx context.Context, eq *domain.InsuredEquipment) error {
	return database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		// The row lock orders simultaneous assignments. A unique index is not possible
		// because older data may already contain duplicates.
		var policyID uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM insurance_policies WHERE id = $1 AND tenant_id = $2 FOR UPDATE`,
			eq.PolicyID, eq.TenantID).Scan(&policyID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrPolicyNotFound
		}
		if err != nil {
			return fmt.Errorf("equipment_repo: lock policy: %w", err)
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO insured_equipment (id, policy_id, tenant_id, equipment_id, equipment_name, insured_value)
			SELECT $1, $2, $3, $4, $5, $6
			WHERE NOT EXISTS (
				SELECT 1 FROM insured_equipment WHERE policy_id = $2 AND tenant_id = $3 AND equipment_id = $4
			)
			RETURNING added_at`,
			eq.ID, eq.PolicyID, eq.TenantID, eq.EquipmentID, nilIfEmpty(eq.EquipmentName), eq.InsuredValue,
		).Scan(&eq.AddedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrEquipmentInsured
		}
		if err != nil {
			return fmt.Errorf("equipment_repo: add: %w", err)
		}
		return nil
	})
}

func (r *EquipmentRepo) ListByPolicy(ctx context.Context, policyID uuid.UUID, tenantID uuid.UUID, filter domain.EquipmentFilter) ([]*domain.InsuredEquipment, int64, error) {
	var total int64
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM insured_equipment WHERE policy_id = $1 AND tenant_id = $2`, policyID, tenantID).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: list count: %w", err)
	}

	limit, offset := pageRange(filter.Page, filter.PerPage)
	rows, err := r.pool.Query(ctx, `
		SELECT id, policy_id, tenant_id, equipment_id, COALESCE(equipment_name, ''), insured_value, added_at
		FROM insured_equipment WHERE policy_id = $1 AND tenant_id = $2
		ORDER BY added_at DESC, id LIMIT $3 OFFSET $4`, policyID, tenantID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: list query: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*domain.InsuredEquipment, error) {
		eq := &domain.InsuredEquipment{}
		return eq, row.Scan(&eq.ID, &eq.PolicyID, &eq.TenantID, &eq.EquipmentID, &eq.EquipmentName, &eq.InsuredValue, &eq.AddedAt)
	})
	if err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: list rows: %w", err)
	}
	return items, total, nil
}

func (r *EquipmentRepo) Remove(ctx context.Context, id uuid.UUID, policyID uuid.UUID, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM insured_equipment WHERE id = $1 AND policy_id = $2 AND tenant_id = $3`, id, policyID, tenantID)
	if err != nil {
		return fmt.Errorf("equipment_repo: remove: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrInsuredNotFound
	}
	return nil
}
