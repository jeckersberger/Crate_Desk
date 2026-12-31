package application

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/maintenance/internal/domain"
)

// CreateECheckRequest holds the data needed to record an E-Check result.
type CreateECheckRequest struct {
	// ID vergibt der Aufrufer, damit eine Wiederholung denselben Vorgang meint.
	ID *uuid.UUID `json:"id,omitempty"`
	// HoldQuantity ist bei „Nicht bestanden“ die zu sperrende Menge; ohne Angabe alles.
	HoldQuantity  *int      `json:"hold_quantity,omitempty"`
	EquipmentID   uuid.UUID `json:"equipment_id"`
	CheckDate     string    `json:"check_date"`
	NextCheckDate *string   `json:"next_check_date,omitempty"`
	// Result ist das Ergebnis des Prüfers; ohne Angabe gilt die Auswertung.
	Result                        string   `json:"result,omitempty"`
	TestStandard                  string   `json:"test_standard,omitempty"`
	PerformedBy                   string   `json:"performed_by,omitempty"`
	MeasuringDevice               string   `json:"measuring_device,omitempty"`
	VisualInspectionOK            *bool    `json:"visual_inspection_ok,omitempty"`
	FunctionalTestOK              *bool    `json:"functional_test_ok,omitempty"`
	ProtectionConductorResistance *float64 `json:"protection_conductor_resistance,omitempty"`
	InsulationResistance          *float64 `json:"insulation_resistance,omitempty"`
	LeakageCurrent                *float64 `json:"leakage_current,omitempty"`
	ProtectionConductorLimit      *float64 `json:"protection_conductor_limit,omitempty"`
	LimitReason                   string   `json:"limit_reason,omitempty"`
	Notes                         string   `json:"notes,omitempty"`
}

// ECheckService implements the application-level use cases for E-Check records.
type ECheckService struct {
	repo      domain.ECheckRepository
	holds     *HoldService
	inventory domain.Inventory
	calendar  Calendar
	logger    zerolog.Logger
}

// NewECheckService constructs a new ECheckService.
func NewECheckService(repo domain.ECheckRepository, holds *HoldService, inventory domain.Inventory, calendar Calendar, logger zerolog.Logger) *ECheckService {
	return &ECheckService{
		repo:      repo,
		holds:     holds,
		inventory: inventory,
		calendar:  calendar,
		logger:    logger.With().Str("service", "echeck").Logger(),
	}
}

// Create speichert ein Prüfprotokoll. Das Ergebnis des Prüfers darf nie
// milder sein als die Auswertung der Prüfungen und Messwerte. „Nicht bestanden“
// sperrt das Gerät vor dem Speichern, „Bestanden“ hebt die Sperre danach auf.
func (s *ECheckService) Create(ctx context.Context, actor Actor, req CreateECheckRequest) (*domain.ECheckRecord, error) {
	record := req.record(actor)
	if err := record.Validate(s.calendar.Now()); err != nil {
		return nil, err
	}
	if err := record.ApplyResult(req.Result); err != nil {
		return nil, err
	}
	return s.store(ctx, actor, req, record)
}

func (req CreateECheckRequest) record(actor Actor) *domain.ECheckRecord {
	return &domain.ECheckRecord{
		ID:                            requestID(req.ID),
		TenantID:                      actor.TenantID,
		EquipmentID:                   req.EquipmentID,
		CheckDate:                     req.CheckDate,
		NextCheckDate:                 req.NextCheckDate,
		TestStandard:                  req.TestStandard,
		PerformedBy:                   req.PerformedBy,
		MeasuringDevice:               req.MeasuringDevice,
		VisualInspectionOK:            req.VisualInspectionOK,
		FunctionalTestOK:              req.FunctionalTestOK,
		ProtectionConductorResistance: req.ProtectionConductorResistance,
		InsulationResistance:          req.InsulationResistance,
		LeakageCurrent:                req.LeakageCurrent,
		ProtectionConductorLimit:      req.ProtectionConductorLimit,
		LimitReason:                   req.LimitReason,
		Notes:                         req.Notes,
		CreatedBy:                     &actor.UserID,
	}
}

// store sperrt und speichert ein geprüftes Protokoll.
func (s *ECheckService) store(ctx context.Context, actor Actor, req CreateECheckRequest, record *domain.ECheckRecord) (*domain.ECheckRecord, error) {
	if req.ID != nil {
		if saved, err := s.repo.Find(ctx, record.ID, actor.TenantID); err != nil || saved != nil {
			return repeated(saved, record, err)
		}
	}
	equipment, err := s.prepare(ctx, actor, record, req.HoldQuantity)
	if err != nil {
		return nil, err
	}
	// Ab hier kann eine Sperre bestehen; ein Verbindungsabbruch soll das Speichern nicht verhindern.
	ctx = context.WithoutCancel(ctx)
	err = s.repo.Create(ctx, record)
	if stderrors.Is(err, domain.ErrAlreadySaved) {
		saved, findErr := s.repo.Find(ctx, record.ID, actor.TenantID)
		return repeated(saved, record, findErr)
	}
	if err != nil {
		s.logger.Error().Err(err).
			Str("equipment_id", req.EquipmentID.String()).
			Msg("failed to create echeck record")
		return nil, s.holds.saveFailed(fmt.Errorf("create echeck: %w", err), record.Lock())
	}

	s.logger.Info().
		Str("echeck_id", record.ID.String()).
		Str("result", record.Result).
		Msg("echeck record created")
	if req.ID != nil && record.Result != domain.ResultFailed {
		// Ein früherer Versuch mit derselben ID kann als „Nicht bestanden“ gesperrt haben.
		s.holds.releaseSaved(ctx, actor, record.Lock())
	}
	if record.Result == domain.ResultPassed {
		s.releasePassed(ctx, actor, record, equipment)
	}
	return record, nil
}

// prepare prüft das Gerät im Inventar und sperrt es bei nicht bestandener Prüfung.
func (s *ECheckService) prepare(ctx context.Context, actor Actor, record *domain.ECheckRecord, wanted *int) (*domain.Equipment, error) {
	remote, cancel := context.WithTimeout(ctx, s.holds.timeout)
	defer cancel()
	equipment, err := s.inventory.Equipment(remote, actor.Authorization, actor.TenantID, record.EquipmentID)
	if err != nil || record.Result != domain.ResultFailed {
		return equipment, err
	}
	// Eine nachgetragene alte Prüfung sperrt nicht, was später bestanden hat.
	later, err := s.later(ctx, record)
	if err != nil || later {
		return equipment, err
	}
	if record.HoldQuantity, err = s.holds.place(remote, actor, record.Lock(), equipment, wanted); err != nil {
		return nil, err
	}
	record.HoldActive = true
	return equipment, nil
}

// later meldet, ob es für das Gerät schon eine vollständige Prüfung mit späterem Datum gibt.
func (s *ECheckService) later(ctx context.Context, record *domain.ECheckRecord) (bool, error) {
	records, err := s.repo.ListByEquipment(ctx, record.EquipmentID, record.TenantID)
	for _, other := range records {
		if other.Result != domain.ResultPending && other.CheckDate > record.CheckDate {
			return true, err
		}
	}
	return false, err
}

// releasePassed hebt E-Check-Sperren auf, die durch die bestandene Prüfung
// entfallen. Bei Mengenartikeln ist offen, welches Stück geprüft wurde; dort
// bleibt die Sperre, bis sie jemand in der Werkstatt ausdrücklich aufhebt.
func (s *ECheckService) releasePassed(ctx context.Context, actor Actor, record *domain.ECheckRecord, equipment *domain.Equipment) {
	if !equipment.IsSingle() {
		return
	}
	locks, err := s.holds.repo.List(ctx, actor.TenantID, &record.EquipmentID)
	if err != nil {
		s.logger.Warn().Err(err).Str("equipment_id", record.EquipmentID.String()).Msg("equipment holds could not be read")
		return
	}
	for _, lock := range locks {
		if lock.Reason == domain.LockFailedECheck && !lock.Needed && lock.Active {
			s.holds.releaseSaved(ctx, actor, lock)
		}
	}
}

func requestID(id *uuid.UUID) uuid.UUID {
	if id == nil || *id == uuid.Nil {
		return uuid.New()
	}
	return *id
}

// repeated beantwortet einen wiederholten Auftrag mit dem gespeicherten Vorgang.
func repeated[T interface {
	comparable
	SameRequest(T) bool
}](saved, wanted T, err error) (T, error) {
	var none T
	if err != nil {
		return none, err
	}
	if saved == none || !saved.SameRequest(wanted) {
		return none, domain.ErrAlreadySaved
	}
	return saved, nil
}

// Limits liefert die im Dienst hinterlegten Richtwerte für die Oberfläche.
func (s *ECheckService) Limits() domain.ECheckLimits { return domain.StandardECheckLimits }

// List returns a paginated list of E-Check records for a tenant.
func (s *ECheckService) List(ctx context.Context, tenantID uuid.UUID, filter domain.ECheckFilter) ([]*domain.ECheckRecord, int64, error) {
	return s.repo.List(ctx, tenantID, filter)
}

// ListOverdue liefert je Gerät die letzte Prüfung, wenn deren Folgetermin überschritten ist.
func (s *ECheckService) ListOverdue(ctx context.Context, tenantID uuid.UUID) ([]*domain.ECheckRecord, error) {
	return s.repo.ListOverdue(ctx, tenantID, s.calendar.Today())
}

// ListByEquipment returns the E-Check history for a specific equipment item.
func (s *ECheckService) ListByEquipment(ctx context.Context, equipmentID uuid.UUID, tenantID uuid.UUID) ([]*domain.ECheckRecord, error) {
	if equipmentID == uuid.Nil {
		return nil, domain.ErrEquipmentRequired
	}
	return s.repo.ListByEquipment(ctx, equipmentID, tenantID)
}
