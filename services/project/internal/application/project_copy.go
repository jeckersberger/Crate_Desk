package application

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type CopyProjectRequest struct {
	OperationID uuid.UUID `json:"operation_id"`
	Name        string    `json:"name"`
	// StartDate moves every date of the project by the same number of days. An
	// empty value keeps the dates.
	StartDate       string `json:"start_date"`
	IncludeMaterial bool   `json:"include_material"`
	IncludePacklist bool   `json:"include_packlists"`
}

func (s *ProjectCreationService) Copy(ctx context.Context, caller Caller, source uuid.UUID, req CopyProjectRequest) (*CreationResponse, error) {
	if req.OperationID == uuid.Nil {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "operation_id erforderlich")
	}
	hash, err := requestHash(struct {
		Source  uuid.UUID
		Request CopyProjectRequest
	}{source, req})
	if err != nil {
		return nil, err
	}
	stored, err := s.origins.FindCreation(ctx, caller.Tenant, domain.CreationCopy, req.OperationID)
	if err != nil {
		return nil, err
	}
	if stored == nil {
		original, err := s.projects.GetByID(ctx, source, caller.Tenant)
		if err != nil {
			return nil, err
		}
		project, days, err := copiedProject(original, req)
		if err != nil {
			return nil, err
		}
		creation := &domain.ProjectCreation{TenantID: caller.Tenant, Kind: domain.CreationCopy, SourceID: req.OperationID, RequestHash: hash}
		if req.IncludeMaterial {
			if creation.Plan, err = s.copyPlan(ctx, caller, original, days, req.IncludePacklist); err != nil {
				return nil, err
			}
		}
		created := false
		if stored, created, err = s.origins.CreateProjectOnce(ctx, project, creation); err != nil {
			return nil, err
		}
		if created {
			return s.resume(ctx, caller, stored, true)
		}
	}
	if stored.RequestHash != hash {
		return nil, apperrors.Wrap(apperrors.ErrConflict, "operation_id wurde bereits für eine andere Kopie verwendet")
	}
	return s.resume(ctx, caller, stored, false)
}

// copiedProject takes over the master data. Status, project number and quote
// belong to the original order and are not repeated.
func copiedProject(original *domain.Project, req CopyProjectRequest) (*domain.Project, int, error) {
	copied := *original
	copied.ID = uuid.New()
	copied.Name = strings.TrimSpace(req.Name)
	copied.ProjectNumber = ""
	copied.QuoteID = nil
	copied.Status = domain.ProjectStatusInquiry
	if copied.Name == "" {
		copied.Name = original.Name + " (Kopie)"
	}
	if err := validateProjectFields(&copied); err != nil {
		return nil, 0, err
	}
	start, err := parseProjectDate(req.StartDate, "Das Startdatum")
	if err != nil {
		return nil, 0, err
	}
	days := 0
	if start != nil {
		if original.StartDate == nil {
			return nil, 0, invalidProject("Das Projekt hat kein Startdatum. Bitte zuerst den Zeitraum eintragen oder die Termine beibehalten.")
		}
		days = int(start.Sub(*original.StartDate).Hours() / 24)
	}
	for _, date := range []**time.Time{&copied.StartDate, &copied.EndDate, &copied.SetupDate, &copied.TeardownDate} {
		if *date != nil {
			moved := (*date).AddDate(0, 0, days)
			*date = &moved
		}
	}
	for _, at := range []**time.Time{&copied.StartAt, &copied.EndAt, &copied.SetupAt, &copied.TeardownAt} {
		if *at != nil {
			moved := moveDays(**at, days)
			*at = &moved
		}
	}
	copied.FillOccupancy()
	return &copied, days, nil
}

// moveDays keeps the time of day, also across a clock change.
func moveDays(at time.Time, days int) time.Time {
	return at.In(rental.Berlin).AddDate(0, 0, days).UTC()
}

// copyPlan freezes the demand of the original project, moved by the offset.
func (s *ProjectCreationService) copyPlan(ctx context.Context, caller Caller, original *domain.Project, days int, packlists bool) (domain.CreationPlan, error) {
	plan := domain.CreationPlan{}
	requirements, err := s.material.ListRequirements(ctx, caller.Auth, &original.ID, nil)
	if err != nil {
		return plan, err
	}
	allocations, err := s.material.ListProject(ctx, caller.Auth, original.ID)
	if err != nil {
		return plan, err
	}
	planned := map[uuid.UUID]bool{}
	add := func(id, equipment uuid.UUID, quantity int, start, end time.Time) {
		item := domain.PlannedMaterial{ID: id, EquipmentID: equipment, Quantity: quantity}
		item.SetPeriod(moveDays(start, days), moveDays(end, days))
		plan.Material = append(plan.Material, item)
		planned[id] = true
	}
	for _, r := range requirements {
		if r.Status != rental.RequirementCancelled {
			add(r.ID, r.EquipmentID, r.Quantity, r.StartsAt, r.EndsAt)
		}
	}
	material := map[uuid.UUID]uuid.UUID{}
	for _, a := range allocations {
		if a.RequirementID != nil {
			material[a.ID] = *a.RequirementID
			continue
		}
		if a.Status == "released" || a.Quantity < 1 {
			continue
		}
		start, end, err := manualPeriod(original, a)
		if err != nil {
			return plan, err
		}
		add(a.ID, a.EquipmentID, a.Quantity, start, end)
		material[a.ID] = a.ID
	}
	sort.Slice(plan.Material, func(i, j int) bool { return plan.Material[i].ID.String() < plan.Material[j].ID.String() })
	if !packlists {
		return plan, nil
	}
	lists, err := s.packlists.ListByProject(ctx, caller.Tenant, original.ID)
	if err != nil {
		return plan, err
	}
	for _, list := range lists {
		items, err := s.packlists.PackingItems(ctx, caller.Auth, caller.Tenant, list.ID)
		if err != nil {
			return plan, err
		}
		copied := domain.PlannedPacklist{SourceID: list.ID, Name: list.Name, Materials: []uuid.UUID{}}
		for _, item := range items {
			if item.AllocationID == nil {
				continue
			}
			if id, known := material[*item.AllocationID]; known && planned[id] {
				copied.Materials = append(copied.Materials, id)
			}
		}
		plan.Packlists = append(plan.Packlists, copied)
	}
	return plan, nil
}

// manualPeriod returns the time of a direct assignment. An unplanned issue starts
// at the moment of booking, so only a period inside the project is taken
// literally; otherwise the whole project period applies.
func manualPeriod(p *domain.Project, a rental.Allocation) (time.Time, time.Time, error) {
	start, end := p.Occupancy()
	if a.StartsAt != nil && a.EndsAt != nil && (start == nil || end == nil || !a.StartsAt.Before(*start) && !a.EndsAt.After(*end)) {
		return *a.StartsAt, *a.EndsAt, nil
	}
	if start == nil || end == nil || !end.After(*start) {
		return time.Time{}, time.Time{}, invalidProject("Für das zugewiesene Material fehlt der Projektzeitraum. Bitte zuerst Start- und Enddatum eintragen.")
	}
	return *start, *end, nil
}
