package application

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

const routeKeyPurpose = "route-key"

var routeKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._=+/-]{16,1000}$`)

// RouteInput asks for the drive between two addresses.
type RouteInput struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Truck bool   `json:"truck,omitempty"`
}

// RouteKeyInput carries the key of the company's own account.
type RouteKeyInput struct {
	Key string `json:"key"`
}

// RouteSettings never contains the key itself.
type RouteSettings struct {
	Configured bool `json:"configured"`
}

// RouteService plans drives. Without a key nothing leaves the server.
type RouteService struct {
	access  domain.RouteAccessRepository
	planner domain.RoutePlanner
	vault   domain.Vault // nil without encryption key
	logger  zerolog.Logger
}

// NewRouteService constructs a new RouteService.
func NewRouteService(access domain.RouteAccessRepository, planner domain.RoutePlanner, vault domain.Vault, logger zerolog.Logger) *RouteService {
	return &RouteService{access: access, planner: planner, vault: vault, logger: logger.With().Str("service", "route").Logger()}
}

// Settings reports whether route planning can be used.
func (s *RouteService) Settings(ctx context.Context, tenantID uuid.UUID) (*RouteSettings, error) {
	sealed, err := s.access.Get(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("route settings: %w", err)
	}
	return &RouteSettings{Configured: sealed != nil && s.vault != nil}, nil
}

// SaveKey stores a key only after the route service accepted it.
func (s *RouteService) SaveKey(ctx context.Context, tenantID uuid.UUID, in RouteKeyInput) (*RouteSettings, error) {
	key := strings.TrimSpace(in.Key)
	if !routeKeyPattern.MatchString(key) {
		return nil, domain.ErrRouteKeyFormat
	}
	if s.vault == nil {
		return nil, domain.ErrRouteNoStorage
	}
	if err := s.planner.Check(ctx, key); err != nil {
		return nil, err
	}
	sealed, err := s.vault.Seal(tenantID, routeKeyPurpose, []byte(key))
	if err != nil {
		return nil, fmt.Errorf("seal route key: %w", err)
	}
	if err := s.access.Save(ctx, tenantID, sealed); err != nil {
		return nil, fmt.Errorf("save route key: %w", err)
	}
	s.logger.Info().Str("tenant_id", tenantID.String()).Msg("route planning enabled")
	return &RouteSettings{Configured: true}, nil
}

// RemoveKey switches route planning off.
func (s *RouteService) RemoveKey(ctx context.Context, tenantID uuid.UUID) (*RouteSettings, error) {
	if err := s.access.Delete(ctx, tenantID); err != nil {
		return nil, fmt.Errorf("remove route key: %w", err)
	}
	s.logger.Info().Str("tenant_id", tenantID.String()).Msg("route planning disabled")
	return &RouteSettings{}, nil
}

// Plan returns distance and time between two addresses.
func (s *RouteService) Plan(ctx context.Context, tenantID uuid.UUID, in RouteInput) (*domain.Route, error) {
	from, to := oneLine(in.From), oneLine(in.To)
	for _, address := range []string{from, to} {
		if length := utf8.RuneCountInString(address); length < 3 || length > 300 {
			return nil, domain.ErrRouteAddress
		}
	}
	sealed, err := s.access.Get(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("plan route: %w", err)
	}
	if sealed == nil || s.vault == nil {
		return nil, domain.ErrRouteNotConfigured
	}
	key, err := s.vault.Open(tenantID, routeKeyPurpose, sealed)
	if err != nil {
		// The server's encryption key has changed, so the stored key is lost.
		s.logger.Error().Str("tenant_id", tenantID.String()).Msg("route key cannot be decrypted")
		return nil, domain.ErrRouteNotConfigured
	}
	return s.planner.Plan(ctx, string(key), from, to, in.Truck)
}

// oneLine turns a multi-line postal address into a search text.
func oneLine(address string) string {
	var parts []string
	for _, line := range strings.FieldsFunc(address, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			parts = append(parts, strings.TrimSuffix(line, ","))
		}
	}
	return strings.Join(parts, ", ")
}
