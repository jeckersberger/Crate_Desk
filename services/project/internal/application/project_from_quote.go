package application

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

const maxQuotePositions = 500

var quoteQuantity = regexp.MustCompile(`^\d{1,9}(\.\d{1,3})?$`)

type QuotePosition struct {
	Description string `json:"description"`
	// EquipmentID links the position to the stock. Without it the position is
	// kept in the project notes and reported as unmatched.
	EquipmentID *uuid.UUID `json:"equipment_id,omitempty"`
	// Article takes precedence over EquipmentID; its items are chosen here.
	Article *domain.ArticleRef `json:"article,omitempty"`
	// Quantity may have up to three decimals such as 2.5 hours; equipment needs whole pieces.
	Quantity json.Number `json:"quantity"`
	Unit     string      `json:"unit,omitempty"`
}

type ProjectFromQuoteRequest struct {
	QuoteID      uuid.UUID       `json:"quote_id"`
	QuoteNumber  string          `json:"quote_number,omitempty"`
	CustomerID   *uuid.UUID      `json:"customer_id,omitempty"`
	Name         string          `json:"name"`
	StartDate    string          `json:"start_date,omitempty"`
	EndDate      string          `json:"end_date,omitempty"`
	StartAt      string          `json:"start_at,omitempty"`
	EndAt        string          `json:"end_at,omitempty"`
	ContactName  string          `json:"contact_name,omitempty"`
	ContactEmail string          `json:"contact_email,omitempty"`
	ContactPhone string          `json:"contact_phone,omitempty"`
	VenueName    string          `json:"venue_name,omitempty"`
	VenueAddress string          `json:"venue_address,omitempty"`
	Budget       int64           `json:"budget,omitempty"`
	Currency     string          `json:"currency,omitempty"`
	Positions    []QuotePosition `json:"positions"`
}

// CreateFromQuote creates exactly one project per quote. Every further call for
// the quote returns this project, even if the quote was edited in between.
func (s *ProjectCreationService) CreateFromQuote(ctx context.Context, caller Caller, req ProjectFromQuoteRequest) (*CreationResponse, error) {
	if req.QuoteID == uuid.Nil {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "quote_id erforderlich")
	}
	stored, err := s.origins.FindCreation(ctx, caller.Tenant, domain.CreationQuote, req.QuoteID)
	if err != nil {
		return nil, err
	}
	if stored != nil {
		return s.resume(ctx, caller, stored, false)
	}
	if !slices.ContainsFunc(req.Positions, QuotePosition.hasArticle) {
		return s.createFromQuote(ctx, caller, req)
	}
	// Whoever waited here finds what the previous call has reserved.
	var result *CreationResponse
	err = s.origins.WithAllocationLock(ctx, caller.Tenant, func(ctx context.Context) error {
		stored, err := s.origins.FindCreation(ctx, caller.Tenant, domain.CreationQuote, req.QuoteID)
		if err != nil {
			return err
		}
		if stored != nil {
			result, err = s.resume(ctx, caller, stored, false)
		} else {
			result, err = s.createFromQuote(ctx, caller, req)
		}
		return err
	})
	return result, err
}

func (s *ProjectCreationService) createFromQuote(ctx context.Context, caller Caller, req ProjectFromQuoteRequest) (*CreationResponse, error) {
	project, err := newProject(caller.Tenant, CreateProjectRequest{Name: req.Name, CustomerID: req.CustomerID,
		ContactName: req.ContactName, ContactEmail: req.ContactEmail, ContactPhone: req.ContactPhone,
		VenueName: req.VenueName, VenueAddress: req.VenueAddress, StartDate: &req.StartDate, EndDate: &req.EndDate,
		StartAt: &req.StartAt, EndAt: &req.EndAt,
		Budget: req.Budget, Currency: req.Currency, Status: domain.ProjectStatusConfirmed})
	if err != nil {
		return nil, err
	}
	project.QuoteID = &req.QuoteID
	from, until := project.Occupancy()
	var answers map[int]domain.ArticleAnswer
	if slices.ContainsFunc(req.Positions, QuotePosition.hasArticle) {
		if from == nil || until == nil {
			return nil, quotePeriodRequired()
		}
		var period domain.PlannedMaterial
		period.SetPeriod(*from, *until)
		start, end := periodBounds(period.StartDate, period.EndDate, period.StartsAt, period.EndsAt)
		if answers, err = s.allocate(ctx, caller, req, start, end); err != nil {
			return nil, err
		}
	}
	plan, notes, err := quotePlan(req, answers)
	if err != nil {
		return nil, err
	}
	project.Notes = notes
	if len(plan.Material) > 0 && (from == nil || until == nil) {
		return nil, quotePeriodRequired()
	}
	for i := range plan.Material {
		plan.Material[i].SetPeriod(*from, *until)
	}
	hash, err := requestHash(req)
	if err != nil {
		return nil, err
	}
	return s.create(ctx, caller, project, &domain.ProjectCreation{TenantID: caller.Tenant, Kind: domain.CreationQuote,
		SourceID: req.QuoteID, RequestHash: hash, Plan: plan})
}

func quotePeriodRequired() error {
	return invalidProject("Für Positionen mit Equipment sind Start- und Enddatum erforderlich")
}

func quotePlan(req ProjectFromQuoteRequest, answers map[int]domain.ArticleAnswer) (domain.CreationPlan, string, error) {
	plan := domain.CreationPlan{}
	if len(req.Positions) > maxQuotePositions {
		return plan, "", invalidProject(fmt.Sprintf("Höchstens %d Positionen je Angebot möglich", maxQuotePositions))
	}
	var notes strings.Builder
	if req.QuoteNumber != "" {
		notes.WriteString("Aus Angebot " + req.QuoteNumber)
	}
	unmatched := func(description string, quantity json.Number, unit string) {
		if len(plan.Unmatched) == 0 {
			if notes.Len() > 0 {
				notes.WriteString("\n\n")
			}
			notes.WriteString("Positionen aus dem Angebot ohne Equipment-Zuordnung:")
		}
		notes.WriteString(strings.TrimRight(fmt.Sprintf("\n- %s %s", strings.Replace(quantity.String(), ".", ",", 1), unit), " ") + " " + description)
		plan.Unmatched = append(plan.Unmatched, domain.UnmatchedDemand{Description: description, Quantity: quantity, Unit: unit})
	}
	for i, position := range req.Positions {
		if !quoteQuantity.MatchString(position.Quantity.String()) || strings.Trim(position.Quantity.String(), "0.") == "" {
			return plan, "", invalidProject(fmt.Sprintf("Position %d: Die Menge muss größer als 0 sein und darf höchstens drei Nachkommastellen haben", i+1))
		}
		if answer, ok := answers[i]; ok && answer.Found {
			plan.Material = append(plan.Material, articleMaterial(req.QuoteID, i, answer)...)
			for _, missing := range answer.Missing {
				unmatched(missing.Name+" (nicht frei)", json.Number(strconv.Itoa(missing.Quantity)), missing.Unit)
			}
			continue
		}
		if position.Article == nil && position.EquipmentID != nil && *position.EquipmentID != uuid.Nil {
			pieces, err := strconv.Atoi(position.Quantity.String())
			if err != nil {
				return plan, "", invalidProject(fmt.Sprintf("Position %d: Bei Equipment muss die Menge eine ganze Zahl sein", i+1))
			}
			plan.Material = append(plan.Material, domain.PlannedMaterial{ID: uuid.NewSHA1(req.QuoteID, []byte(fmt.Sprint(i))),
				EquipmentID: *position.EquipmentID, Quantity: pieces})
			continue
		}
		description := strings.TrimSpace(position.Description)
		if description == "" {
			return plan, "", invalidProject(fmt.Sprintf("Position %d: Beschreibung oder Equipment erforderlich", i+1))
		}
		unmatched(description, position.Quantity, position.Unit)
	}
	return plan, notes.String(), nil
}
