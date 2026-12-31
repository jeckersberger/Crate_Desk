package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

// SequenceRepo implements domain.NumberSequenceRepository using PostgreSQL.
type SequenceRepo struct{ db database.DBTX }

// NextNumber erhöht den Nummernkreis. In einer Transaktion bleibt die Zeile
// gesperrt; ein Abbruch gibt die Nummer wieder frei.
func (r *SequenceRepo) NextNumber(ctx context.Context, tenantID uuid.UUID, prefix string, year int) (int64, error) {
	var number int64
	err := r.db.QueryRow(ctx, `INSERT INTO number_sequences (tenant_id, prefix, year, last_number) VALUES ($1,$2,$3,1)
		ON CONFLICT (tenant_id, prefix, year) DO UPDATE SET last_number = number_sequences.last_number + 1, updated_at = NOW()
		RETURNING last_number`, tenantID, prefix, year).Scan(&number)
	if err != nil {
		return 0, fmt.Errorf("sequence_repo: next_number: %w", err)
	}
	return number, nil
}
