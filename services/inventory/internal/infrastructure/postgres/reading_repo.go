package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const readingColumns = `id,equipment_id,kind,value::float8,moment,project_id,note,recorded_by,recorded_at`

func scanReading(row pgx.CollectableRow) (v domain.Reading, err error) {
	err = row.Scan(&v.ID, &v.EquipmentID, &v.Kind, &v.Value, &v.Moment, &v.ProjectID, &v.Note, &v.RecordedBy, &v.RecordedAt)
	return
}

const readingKinds = `COALESCE(own.reading_kinds,inherited.reading_kinds,'{}')`

// Readings returns the valid readings of a device, newest first.
func (r *RentalRepo) Readings(ctx context.Context, tenant, equipment uuid.UUID) (*domain.EquipmentReadings, error) {
	result := domain.EquipmentReadings{}
	var total int
	err := r.pool.QueryRow(ctx, `SELECT `+readingKinds+`,e.quantity_total FROM equipment e`+ownOrTypeCategory+`WHERE e.tenant_id=$1 AND e.id=$2`, tenant, equipment).Scan(&result.Kinds, &total)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if total != 1 {
		result.Kinds = []string{}
	}
	rows, err := r.pool.Query(ctx, `SELECT `+readingColumns+` FROM equipment_readings WHERE tenant_id=$1 AND equipment_id=$2 AND superseded_at IS NULL ORDER BY recorded_at DESC,id LIMIT 200`, tenant, equipment)
	if err != nil {
		return nil, err
	}
	result.Readings, err = pgx.CollectRows(rows, scanReading)
	return &result, err
}

// ProjectReadings lists the single devices of a project that ask for readings.
func (r *RentalRepo) ProjectReadings(ctx context.Context, tenant, project uuid.UUID) ([]domain.ReadingDevice, error) {
	rows, err := r.pool.Query(ctx, `SELECT e.id,e.name,`+readingKinds+`,BOOL_OR(a.checked_out>0),BOOL_AND(a.checked_out>0 AND a.checked_out=a.returned+a.returned_damaged)
		FROM rental_allocations a JOIN equipment e ON e.tenant_id=a.tenant_id AND e.id=a.equipment_id`+ownOrTypeCategory+`
		WHERE a.tenant_id=$1 AND a.project_id=$2 AND a.status<>'released' AND e.quantity_total=1 AND e.kind='device' AND `+readingKinds+`<>'{}'
		GROUP BY e.id,e.name,own.reading_kinds,inherited.reading_kinds ORDER BY e.name,e.id`, tenant, project)
	if err != nil {
		return nil, err
	}
	devices, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ReadingDevice, error) {
		d := domain.ReadingDevice{Last: map[string]float64{}, Readings: []domain.Reading{}}
		err := row.Scan(&d.EquipmentID, &d.Name, &d.Kinds, &d.CheckedOut, &d.Returned)
		return d, err
	})
	if err != nil || len(devices) == 0 {
		return devices, err
	}
	index, ids := map[uuid.UUID]*domain.ReadingDevice{}, []uuid.UUID{}
	for i := range devices {
		index[devices[i].EquipmentID] = &devices[i]
		ids = append(ids, devices[i].EquipmentID)
	}
	rows, err = r.pool.Query(ctx, `SELECT `+readingColumns+` FROM equipment_readings WHERE tenant_id=$1 AND project_id=$2 AND equipment_id=ANY($3) AND superseded_at IS NULL ORDER BY recorded_at,id`, tenant, project, ids)
	if err != nil {
		return nil, err
	}
	readings, err := pgx.CollectRows(rows, scanReading)
	if err != nil {
		return nil, err
	}
	for _, v := range readings {
		index[v.EquipmentID].Readings = append(index[v.EquipmentID].Readings, v)
	}
	rows, err = r.pool.Query(ctx, `SELECT DISTINCT ON (equipment_id,kind) equipment_id,kind,value::float8 FROM equipment_readings WHERE tenant_id=$1 AND equipment_id=ANY($3) AND project_id IS DISTINCT FROM $2 AND superseded_at IS NULL ORDER BY equipment_id,kind,recorded_at DESC,id`, tenant, project, ids)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var kind string
	var value float64
	_, err = pgx.ForEachRow(rows, []any{&id, &kind, &value}, func() error { index[id].Last[kind] = value; return nil })
	return devices, err
}

// AddReading stores a reading. A second value for the same moment of a project
// replaces the first one, which stays in the table.
func (r *RentalRepo) AddReading(ctx context.Context, tenant, actor, equipment uuid.UUID, in domain.ReadingRequest) (*domain.Reading, error) {
	if !in.Valid() {
		return nil, badCommand("Der Zählerstand ist ungültig. Bitte die Angaben prüfen.")
	}
	in.Note = strings.TrimSpace(in.Note)
	var result domain.Reading
	err := database.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var kinds []string
		var total int
		err := tx.QueryRow(ctx, `SELECT quantity_total FROM equipment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, equipment).Scan(&total)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		if err != nil {
			return err
		}
		stored, err := tx.Query(ctx, `SELECT `+readingColumns+` FROM equipment_readings WHERE tenant_id=$1 AND id=$2`, tenant, in.ID)
		if err != nil {
			return err
		}
		if known, err := pgx.CollectRows(stored, scanReading); err != nil {
			return err
		} else if len(known) == 1 {
			if result = known[0]; result.EquipmentID != equipment || result.Kind != in.Kind || result.Value != in.Value || result.Moment != in.Moment {
				return conflict("Dieser Vorgang wurde bereits mit anderen Angaben verarbeitet. Bitte neu laden.")
			}
			return nil
		}
		if err = tx.QueryRow(ctx, `SELECT `+readingKinds+` FROM equipment e`+ownOrTypeCategory+`WHERE e.tenant_id=$1 AND e.id=$2`, tenant, equipment).Scan(&kinds); err != nil {
			return err
		}
		if total != 1 {
			return conflict("Zählerstände gibt es nur für einzeln geführte Geräte mit der Menge 1.")
		}
		if !slices.Contains(kinds, in.Kind) {
			return conflict("Für die Kategorie dieses Geräts wird dieser Zählerstand nicht erfasst.")
		}
		if in.ProjectID != nil {
			var assigned bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM rental_allocations WHERE tenant_id=$1 AND project_id=$2 AND equipment_id=$3 AND status<>'released')`, tenant, *in.ProjectID, equipment).Scan(&assigned); err != nil {
				return err
			}
			if !assigned {
				return conflict("Das Gerät ist diesem Projekt nicht zugewiesen.")
			}
			if _, err = tx.Exec(ctx, `UPDATE equipment_readings SET superseded_at=NOW() WHERE tenant_id=$1 AND project_id=$2 AND equipment_id=$3 AND moment=$4 AND kind=$5 AND superseded_at IS NULL`, tenant, *in.ProjectID, equipment, in.Moment, in.Kind); err != nil {
				return err
			}
		}
		if in.Kind != domain.ReadingFuel && !in.Lower {
			if err = checkReadingOrder(ctx, tx, tenant, equipment, in); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `INSERT INTO equipment_readings(id,tenant_id,equipment_id,kind,value,moment,project_id,note,recorded_by) VALUES($1,$2,$3,$4,round($5::numeric,1),$6,$7,$8,$9) RETURNING `+readingColumns,
			in.ID, tenant, equipment, in.Kind, in.Value, in.Moment, in.ProjectID, in.Note, actor)
		if err != nil {
			return err
		}
		result, err = pgx.CollectExactlyOneRow(rows, scanReading)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// checkReadingOrder compares with the last reading before and, for a late entry
// of the issue, with the return of the same project.
func checkReadingOrder(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID, in domain.ReadingRequest) error {
	var returned *float64
	if in.Moment == domain.ReadingAtCheckout {
		if err := tx.QueryRow(ctx, `SELECT MIN(value)::float8 FROM equipment_readings WHERE tenant_id=$1 AND equipment_id=$2 AND kind=$3 AND project_id=$4 AND moment='checkin' AND superseded_at IS NULL`, tenant, equipment, in.Kind, *in.ProjectID).Scan(&returned); err != nil {
			return err
		}
	}
	if returned != nil {
		if in.Value > *returned {
			return conflict(fmt.Sprintf("Der Stand bei der Ausgabe liegt über dem Stand bei der Rückgabe (%s). Bitte prüfen.", germanNumber(*returned)))
		}
		return nil
	}
	var last float64
	err := tx.QueryRow(ctx, `SELECT value::float8 FROM equipment_readings WHERE tenant_id=$1 AND equipment_id=$2 AND kind=$3 AND superseded_at IS NULL ORDER BY recorded_at DESC,id LIMIT 1`, tenant, equipment, in.Kind).Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if in.Value < last {
		return conflict(fmt.Sprintf("Der letzte Stand war höher (%s). Bitte prüfen oder bestätigen, dass der Zähler getauscht oder korrigiert wurde.", germanNumber(last)))
	}
	return nil
}

func germanNumber(value float64) string {
	return strings.Replace(strconv.FormatFloat(value, 'f', -1, 64), ".", ",", 1)
}
