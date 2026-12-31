package domain

import (
	"time"

	"github.com/google/uuid"
)

const (
	PartnerStatusActive   = "active"
	PartnerStatusInactive = "inactive"
	PartnerStatusBlocked  = "blocked"
)

// ValidPartnerStatus reports whether s is a status a partner can have.
func ValidPartnerStatus(s string) bool {
	return s == PartnerStatusActive || s == PartnerStatusInactive || s == PartnerStatusBlocked
}

// FederationPartner is a company we rent additional equipment from. It is plain
// contact data: the partner does not need a CrateDesk installation.
type FederationPartner struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	PartnerName string    `json:"partner_name"`
	ContactName string    `json:"contact_name"`
	Email       string    `json:"email"`
	Phone       string    `json:"phone"`
	Address     string    `json:"address"`
	PartnerURL  string    `json:"partner_url"`
	Status      string    `json:"status"`
	Notes       string    `json:"notes"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
