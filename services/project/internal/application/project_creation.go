package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

// creationBudget bounds one transfer. What is left over is continued by
// repeating the request with the same operation or quote ID.
const creationBudget = 100 * time.Second

// MaterialSource reads the rental demand of an existing project.
type MaterialSource interface {
	ListRequirements(context.Context, string, *uuid.UUID, *uuid.UUID) ([]rental.Requirement, error)
	ListProject(context.Context, string, uuid.UUID) ([]rental.Allocation, error)
}

type StockForecaster interface {
	Forecast(ctx context.Context, auth string, equipment uuid.UUID, start, end time.Time, quantity int) (*domain.StockForecast, error)
	// Allocate proposes free items for articles; from and until are days or times.
	Allocate(ctx context.Context, auth, from, until string, lines []domain.ArticleLine) ([]domain.ArticleAnswer, error)
}

// ProjectCreationService creates projects including their reservations and
// packlists. Material is only ever booked through the regular reservation and
// packing commands, so capacity checks and the audit trail stay the same.
type ProjectCreationService struct {
	projects     domain.ProjectRepository
	origins      domain.ProjectCreationRepository
	reservations *ReservationService
	packlists    *PacklistService
	material     MaterialSource
	stock        StockForecaster
	logger       zerolog.Logger
}

func NewProjectCreationService(projects domain.ProjectRepository, origins domain.ProjectCreationRepository, reservations *ReservationService,
	packlists *PacklistService, material MaterialSource, stock StockForecaster, logger zerolog.Logger) *ProjectCreationService {
	return &ProjectCreationService{projects: projects, origins: origins, reservations: reservations, packlists: packlists,
		material: material, stock: stock, logger: logger.With().Str("service", "project_creation").Logger()}
}

// Caller identifies who creates the project and forwards the authorization.
type Caller struct {
	Tenant, User uuid.UUID
	Auth         string
}

// CreationResponse is returned for the first and every repeated request.
type CreationResponse struct {
	Project *domain.Project `json:"project"`
	Created bool            `json:"created"`
	*domain.CreationResult
}

func requestHash(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// create stores project and plan once and then works off the stored plan.
func (s *ProjectCreationService) create(ctx context.Context, caller Caller, project *domain.Project, creation *domain.ProjectCreation) (*CreationResponse, error) {
	stored, created, err := s.origins.CreateProjectOnce(ctx, project, creation)
	if err != nil {
		return nil, err
	}
	return s.resume(ctx, caller, stored, created)
}

func (s *ProjectCreationService) resume(ctx context.Context, caller Caller, stored *domain.ProjectCreation, created bool) (*CreationResponse, error) {
	if stored.Result == nil {
		// A closed browser tab must not leave a half-filled project behind.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), creationBudget)
		defer cancel()
		result, err := s.execute(work, caller, stored)
		if err != nil {
			s.logger.Warn().Err(err).Str("project_id", stored.ProjectID.String()).Msg("material transfer interrupted")
			return nil, err
		}
		if stored.Result, err = s.origins.FinishCreation(work, stored, result); err != nil {
			return nil, err
		}
	}
	project, err := s.projects.GetByID(context.WithoutCancel(ctx), stored.ProjectID, caller.Tenant)
	if err != nil {
		return nil, err
	}
	return &CreationResponse{Project: project, Created: created, CreationResult: stored.Result}, nil
}

func (s *ProjectCreationService) execute(ctx context.Context, caller Caller, creation *domain.ProjectCreation) (*domain.CreationResult, error) {
	result := &domain.CreationResult{Reservations: []domain.CreatedReservation{}, Shortages: []domain.MaterialShortage{},
		Packlists: []domain.CreatedPacklist{}, Unmatched: creation.Plan.Unmatched}
	if result.Unmatched == nil {
		result.Unmatched = []domain.UnmatchedDemand{}
	}
	// An interrupted transfer may already have booked a part of the plan, and the
	// user may have continued working with it. Those records are taken as they are.
	existing, err := s.reservations.ListAuthoritative(ctx, caller.Auth, caller.Tenant, &creation.ProjectID, nil)
	if err != nil {
		return nil, err
	}
	reservations := map[uuid.UUID]*domain.Reservation{}
	for _, reservation := range existing {
		reservations[reservation.ID] = reservation
	}
	allocations := map[uuid.UUID]uuid.UUID{}
	for _, item := range creation.Plan.Material {
		reservation, shortage, err := s.reserve(ctx, caller, creation.ProjectID, item, reservations)
		if err != nil {
			return nil, err
		}
		if shortage != nil {
			result.Shortages = append(result.Shortages, *shortage)
			continue
		}
		allocations[item.ID] = *reservation.AllocationID
		result.Reservations = append(result.Reservations, domain.CreatedReservation{ReservationID: reservation.ID,
			EquipmentID: item.EquipmentID, Quantity: item.Quantity, StartDate: item.StartDate, EndDate: item.EndDate, StartsAt: item.StartsAt, EndsAt: item.EndsAt})
	}
	for _, list := range creation.Plan.Packlists {
		created, err := s.copyPacklist(ctx, caller, creation.ProjectID, list, allocations)
		if err != nil {
			return nil, err
		}
		result.Packlists = append(result.Packlists, *created)
	}
	return result, nil
}

func creationOperation(project uuid.UUID, step string, item uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(project, []byte(step+":"+item.String()))
}

// rejected reports a final answer of the stock service. Outages, timeouts and
// missing permissions are not final and abort the transfer.
func rejected(err error) (*apperrors.AppError, bool) {
	var app *apperrors.AppError
	if !stderrors.As(err, &app) {
		return nil, false
	}
	switch app.HTTPStatus {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return app, true
	}
	return nil, false
}

// reserve records the demand first and confirms it afterwards. If confirmation
// fails, the open demand stays visible in the project without holding stock.
func (s *ProjectCreationService) reserve(ctx context.Context, caller Caller, project uuid.UUID, item domain.PlannedMaterial, existing map[uuid.UUID]*domain.Reservation) (*domain.Reservation, *domain.MaterialShortage, error) {
	operation := creationOperation(project, "reserve", item.ID)
	pending := existing[reservationID(caller.Tenant, operation)]
	if pending == nil {
		var err error
		if pending, err = s.reservations.CreateAuthoritative(ctx, caller.Auth, caller.Tenant, CreateReservationRequest{
			OperationID: operation, ProjectID: project, EquipmentID: item.EquipmentID,
			Quantity: item.Quantity, StartDate: item.StartDate, EndDate: item.EndDate, StartsAt: item.StartsAt, EndsAt: item.EndsAt}); err != nil {
			// A parallel request for the same project may be one step ahead.
			current, readErr := s.reservations.GetAuthoritative(ctx, caller.Auth, reservationID(caller.Tenant, operation), caller.Tenant)
			if readErr != nil {
				return s.shortage(ctx, caller, item, nil, err)
			}
			pending = current
		}
	}
	switch {
	case pending.Status == rental.RequirementConfirmed && pending.AllocationID != nil:
		return pending, nil, nil
	case pending.Status == rental.RequirementCancelled:
		return s.shortage(ctx, caller, item, &pending.ID, apperrors.Wrap(apperrors.ErrConflict, "Die Reservierung wurde inzwischen storniert"))
	}
	confirmed, err := s.reservations.UpdateAuthoritative(ctx, caller.Auth, pending.ID, caller.Tenant, UpdateReservationStatusRequest{
		OperationID: creationOperation(project, "confirm", item.ID), Status: rental.RequirementConfirmed}, "status")
	if err != nil {
		return s.shortage(ctx, caller, item, &pending.ID, err)
	}
	if confirmed.AllocationID == nil {
		return nil, nil, reservationUnavailable()
	}
	return confirmed, nil, nil
}

func (s *ProjectCreationService) shortage(ctx context.Context, caller Caller, item domain.PlannedMaterial, reservation *uuid.UUID, cause error) (*domain.Reservation, *domain.MaterialShortage, error) {
	app, final := rejected(cause)
	if !final {
		return nil, nil, cause
	}
	shortage := &domain.MaterialShortage{ReservationID: reservation, EquipmentID: item.EquipmentID, Quantity: item.Quantity,
		StartDate: item.StartDate, EndDate: item.EndDate, StartsAt: item.StartsAt, EndsAt: item.EndsAt, Reason: domain.ShortageRejected, Message: app.Message}
	start, end, err := rental.ParseBounds(periodBounds(item.StartDate, item.EndDate, item.StartsAt, item.EndsAt))
	if err != nil {
		return nil, shortage, nil
	}
	forecast, err := s.stock.Forecast(ctx, caller.Auth, item.EquipmentID, start, end, item.Quantity)
	if err != nil {
		if info, final := rejected(err); final && info.HTTPStatus == http.StatusNotFound {
			shortage.Reason, shortage.Message = domain.ShortageNotFound, "Das Equipment ist nicht mehr im Bestand"
			return nil, shortage, nil
		}
		// The demand itself is recorded. Only the free quantity stays unknown.
		return nil, shortage, nil
	}
	shortage.EquipmentName, shortage.Available = forecast.EquipmentName, &forecast.Available
	if missing := int64(item.Quantity) - forecast.Available; missing > 0 {
		shortage.Reason, shortage.Missing = domain.ShortageNotAvailable, &missing
	}
	return nil, shortage, nil
}

func (s *ProjectCreationService) copyPacklist(ctx context.Context, caller Caller, project uuid.UUID, list domain.PlannedPacklist, allocations map[uuid.UUID]uuid.UUID) (*domain.CreatedPacklist, error) {
	operation := creationOperation(project, "packlist", list.SourceID)
	header, packed, err := s.existingPacklist(ctx, caller, project, packlistID(caller.Tenant, operation))
	if err != nil {
		return nil, err
	}
	if header == nil {
		if header, err = s.packlists.CreatePackingHeader(ctx, caller.Tenant, caller.User, CreatePacklistRequest{
			OperationID: operation, ProjectID: project, Name: list.Name}); err != nil {
			return nil, err
		}
	}
	created := &domain.CreatedPacklist{ID: header.ID, Name: header.Name}
	for _, material := range list.Materials {
		allocation, reserved := allocations[material]
		if !reserved {
			created.Skipped++
			continue
		}
		if !packed[allocation] {
			if _, err := s.packlists.ChangePacking(ctx, caller.Auth, caller.Tenant, header.ID, uuid.Nil, "bind", PackingChange{
				OperationID: creationOperation(project, "pack", material), AllocationID: allocation}); err != nil {
				return nil, err
			}
		}
		created.Items++
	}
	return created, nil
}

// existingPacklist finds a packlist left by an interrupted transfer together
// with the allocations it already contains.
func (s *ProjectCreationService) existingPacklist(ctx context.Context, caller Caller, project, id uuid.UUID) (*domain.Packlist, map[uuid.UUID]bool, error) {
	lists, err := s.packlists.ListByProject(ctx, caller.Tenant, project)
	if err != nil {
		return nil, nil, err
	}
	packed := map[uuid.UUID]bool{}
	for _, list := range lists {
		if list.ID != id {
			continue
		}
		items, err := s.packlists.PackingItems(ctx, caller.Auth, caller.Tenant, id)
		if err != nil {
			return nil, nil, err
		}
		for _, item := range items {
			if item.AllocationID != nil {
				packed[*item.AllocationID] = true
			}
		}
		return list, packed, nil
	}
	return nil, packed, nil
}
