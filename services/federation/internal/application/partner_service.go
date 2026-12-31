package application

import (
	"context"
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
)

// PartnerInput holds the complete editable data of a partner company. Create and
// update use the same fields; an empty status means "active" on create and
// "unchanged" on update.
type PartnerInput struct {
	PartnerName string `json:"partner_name"`
	ContactName string `json:"contact_name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Address     string `json:"address"`
	PartnerURL  string `json:"partner_url"`
	Status      string `json:"status"`
	Notes       string `json:"notes"`
}

// PartnerService implements the use cases for partner companies.
type PartnerService struct {
	partnerRepo domain.FederationPartnerRepository
	logger      zerolog.Logger
}

// NewPartnerService constructs a new PartnerService.
func NewPartnerService(partnerRepo domain.FederationPartnerRepository, logger zerolog.Logger) *PartnerService {
	return &PartnerService{
		partnerRepo: partnerRepo,
		logger:      logger.With().Str("service", "partner").Logger(),
	}
}

// Create stores a new partner company.
func (s *PartnerService) Create(ctx context.Context, tenantID uuid.UUID, input PartnerInput) (*domain.FederationPartner, error) {
	partner := &domain.FederationPartner{ID: uuid.New(), TenantID: tenantID, Status: domain.PartnerStatusActive}
	if err := applyPartnerInput(partner, input); err != nil {
		return nil, err
	}
	if err := s.partnerRepo.Create(ctx, partner); err != nil {
		return nil, s.logged(err, tenantID, "create partner")
	}
	return partner, nil
}

// GetByID retrieves a partner company of the tenant.
func (s *PartnerService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.FederationPartner, error) {
	partner, err := s.partnerRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, s.logged(err, tenantID, "get partner")
	}
	return partner, nil
}

// List returns a filtered, paginated list of partner companies.
func (s *PartnerService) List(ctx context.Context, tenantID uuid.UUID, filter domain.PartnerFilter) ([]*domain.FederationPartner, int64, error) {
	filter.Page, filter.PerPage = pageDefaults(filter.Page, filter.PerPage)
	items, total, err := s.partnerRepo.List(ctx, tenantID, filter)
	if err != nil {
		return nil, 0, s.logged(err, tenantID, "list partners")
	}
	return items, total, nil
}

// Update replaces the editable data of a partner company.
func (s *PartnerService) Update(ctx context.Context, id, tenantID uuid.UUID, input PartnerInput) (*domain.FederationPartner, error) {
	partner, err := s.partnerRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, s.logged(err, tenantID, "get partner")
	}
	if err := applyPartnerInput(partner, input); err != nil {
		return nil, err
	}
	if err := s.partnerRepo.Update(ctx, partner); err != nil {
		return nil, s.logged(err, tenantID, "update partner")
	}
	return partner, nil
}

func (s *PartnerService) logged(err error, tenantID uuid.UUID, action string) error {
	return logUnexpected(s.logger, err, tenantID, action)
}

func applyPartnerInput(partner *domain.FederationPartner, input PartnerInput) error {
	name := strings.TrimSpace(input.PartnerName)
	if name == "" || utf8.RuneCountInString(name) > 255 {
		return domain.ErrMissingPartnerName
	}
	if input.Status != "" {
		if !domain.ValidPartnerStatus(input.Status) {
			return domain.ErrInvalidPartnerStatus
		}
		partner.Status = input.Status
	}
	partner.PartnerName = name
	partner.ContactName = strings.TrimSpace(input.ContactName)
	partner.Email = strings.TrimSpace(input.Email)
	partner.Phone = strings.TrimSpace(input.Phone)
	partner.Address = strings.TrimSpace(input.Address)
	partner.PartnerURL = strings.TrimSpace(input.PartnerURL)
	partner.Notes = strings.TrimSpace(input.Notes)
	if utf8.RuneCountInString(partner.ContactName) > 255 || utf8.RuneCountInString(partner.Phone) > 100 ||
		utf8.RuneCountInString(partner.Address) > 1000 || utf8.RuneCountInString(partner.Notes) > 5000 {
		return domain.ErrFieldTooLong
	}
	if partner.Email != "" {
		parsed, err := mail.ParseAddress(partner.Email)
		if err != nil || parsed.Address != partner.Email || len(partner.Email) > 254 {
			return domain.ErrInvalidPartnerEmail
		}
	}
	if partner.PartnerURL != "" {
		parsed, err := url.Parse(partner.PartnerURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || len(partner.PartnerURL) > 500 {
			return domain.ErrInvalidPartnerURL
		}
	}
	return nil
}
