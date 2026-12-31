package application

import (
	"cmp"
	"context"
	stderrors "errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

const (
	maxImportRows = 25
	// importBudget bleibt unter der Antwortzeit des Dienstes; der Rest folgt im nächsten Aufruf.
	importBudget = 8 * time.Second

	ImportReady     = "ready"
	ImportSaved     = "saved"
	ImportDuplicate = "duplicate"
	ImportRejected  = "rejected"
	ImportOpen      = "open"
)

// ECheckImportRow ist eine Prüfung aus der Datei eines Prüfgeräts.
type ECheckImportRow struct {
	CreateECheckRequest
	// CheckTime ordnet mehrere Prüfungen desselben Tages, zum Beispiel „14:30“.
	CheckTime string `json:"check_time,omitempty"`
}

// ECheckImportRequest übernimmt Prüfungen; DryRun prüft sie nur.
type ECheckImportRequest struct {
	DryRun bool              `json:"dry_run"`
	Rows   []ECheckImportRow `json:"rows"`
}

// ECheckImportResult nennt je Zeile, was daraus wurde oder würde.
type ECheckImportResult struct {
	Status  string `json:"status"`
	Result  string `json:"result,omitempty"`
	Message string `json:"message,omitempty" translate:"true"`
	// SameDay: Für Gerät und Tag gibt es schon ein anderes Protokoll.
	SameDay bool `json:"same_day,omitempty"`
	// Later: Das Gerät wurde danach schon wieder geprüft; die Zeile ändert keine Sperre.
	Later      bool `json:"later,omitempty"`
	HoldActive bool `json:"hold_active,omitempty"`
}

// importID ist für dieselbe Prüfung immer gleich, damit eine Datei beliebig oft
// eingelesen werden kann.
func (row ECheckImportRow) importID(record *domain.ECheckRecord) uuid.UUID {
	parts := []string{record.TenantID.String(), record.EquipmentID.String(), record.CheckDate, strings.TrimSpace(row.CheckTime), record.Result, record.PerformedBy}
	for _, value := range []*float64{record.ProtectionConductorResistance, record.InsulationResistance, record.LeakageCurrent} {
		parts = append(parts, domain.MeasurementText(value))
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("echeck-import|"+strings.Join(parts, "|")))
}

// Import nimmt die neueste Prüfung eines Geräts zuerst, damit ältere keine
// Sperre auslösen. Eine ungültige Zeile hält die anderen nicht auf.
func (s *ECheckService) Import(ctx context.Context, actor Actor, req ECheckImportRequest) ([]ECheckImportResult, error) {
	if len(req.Rows) == 0 || len(req.Rows) > maxImportRows {
		return nil, domain.ErrImportSize
	}
	order := make([]int, len(req.Rows))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		x, y := req.Rows[a], req.Rows[b]
		return cmp.Or(cmp.Compare(y.CheckDate, x.CheckDate), cmp.Compare(x.CheckTime, y.CheckTime))
	})
	results := make([]ECheckImportResult, len(req.Rows))
	for i := range results {
		results[i].Status = ImportOpen
	}
	started, done := time.Now(), 0
	for _, i := range order {
		if time.Since(started) > importBudget {
			break
		}
		result, err := s.importRow(ctx, actor, req.Rows[i], req.DryRun)
		if err != nil {
			if done == 0 {
				return nil, err
			}
			break
		}
		results[i] = result
		done++
	}
	return results, nil
}

func (s *ECheckService) importRow(ctx context.Context, actor Actor, row ECheckImportRow, dryRun bool) (ECheckImportResult, error) {
	record := row.record(actor)
	if err := record.Validate(s.calendar.Now()); err != nil {
		return rejected(err)
	}
	if err := record.ApplyImported(row.Result); err != nil {
		return rejected(err)
	}
	record.ID = row.importID(record)
	result := ECheckImportResult{Status: ImportReady, Result: record.Result}
	known, err := s.repo.ListByEquipment(ctx, record.EquipmentID, record.TenantID)
	if err != nil {
		return result, err
	}
	for _, other := range known {
		if other.ID == record.ID {
			result.Status, result.HoldActive = ImportDuplicate, other.HoldActive
			return result, nil
		}
		result.SameDay = result.SameDay || other.CheckDate == record.CheckDate
		result.Later = result.Later || other.Result != domain.ResultPending && other.CheckDate > record.CheckDate
	}
	if dryRun {
		return result, nil
	}
	request := row.CreateECheckRequest
	request.ID = &record.ID
	saved, err := s.store(ctx, actor, request, record)
	if err != nil {
		return rejected(err)
	}
	result.Status, result.HoldActive = ImportSaved, saved.HoldActive
	return result, nil
}

// rejected trennt Mängel der Zeile von Störungen, die alle Zeilen treffen.
func rejected(err error) (ECheckImportResult, error) {
	var expected *apperrors.AppError
	if !stderrors.As(err, &expected) || expected.HTTPStatus >= 500 || expected.HTTPStatus == http.StatusUnauthorized || expected.HTTPStatus == http.StatusForbidden {
		return ECheckImportResult{}, err
	}
	return ECheckImportResult{Status: ImportRejected, Message: expected.Message}, nil
}
