package application

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
)

const automationTokenExpiry = 5 * time.Minute

var automationRoles = []string{"admin", "manager", "user", "viewer"}

// AutomationService hilft dem Benachrichtigungsdienst bei Hinweisen, die kein
// angemeldeter Benutzer auslöst.
type AutomationService struct {
	repo domain.AutomationRepository
	auth *AuthService
}

func NewAutomationService(repo domain.AutomationRepository, auth *AuthService) *AutomationService {
	return &AutomationService{repo: repo, auth: auth}
}

func (s *AutomationService) Recipients(ctx context.Context, tenantID uuid.UUID, roles []string) ([]uuid.UUID, error) {
	if tenantID == uuid.Nil || len(roles) == 0 || slices.ContainsFunc(roles, func(role string) bool { return !slices.Contains(automationRoles, role) }) {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Firma oder Rolle ist ungültig.")
	}
	return s.repo.Recipients(ctx, tenantID, roles)
}

// ReadTokens stellt je aktiver Firma einen Zugang aus, der nur lesen darf (Rolle
// „viewer“), nach wenigen Minuten abläuft und zu keinem Benutzer gehört.
func (s *AutomationService) ReadTokens(ctx context.Context) ([]domain.TenantToken, error) {
	tenants, err := s.repo.ActiveTenants(ctx)
	if err != nil {
		return nil, err
	}
	tokens := make([]domain.TenantToken, 0, len(tenants))
	for _, tenant := range tenants {
		user := &domain.User{ID: uuid.NewSHA1(tenant, []byte("automation")), TenantID: tenant, Role: "viewer"}
		signed, _, err := s.auth.signAccessToken(user, "automation", automationTokenExpiry)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, domain.TenantToken{TenantID: tenant, AccessToken: signed})
	}
	return tokens, nil
}
