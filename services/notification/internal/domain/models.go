package domain

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

type Notification struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"tenant_id"`
	UserID        uuid.UUID  `json:"user_id"`
	Type          string     `json:"type"`
	Title         string     `json:"title" translate:"true"`
	Message       string     `json:"message,omitempty" translate:"true"`
	ReferenceID   *uuid.UUID `json:"reference_id,omitempty"`
	ReferenceType string     `json:"reference_type,omitempty"`
	IsRead        bool       `json:"is_read"`
	ReadAt        *time.Time `json:"read_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

type NotificationPreference struct {
	ID       uuid.UUID `json:"id"`
	TenantID uuid.UUID `json:"tenant_id"`
	UserID   uuid.UUID `json:"user_id"`
	Channel  string    `json:"channel"`
	Type     string    `json:"type"`
	Enabled  bool      `json:"enabled"`
	// RecipientEmail is set for the e-mail channel only.
	RecipientEmail string    `json:"recipient_email,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// CompanyOff: Die Firma hat diese Hinweise für alle abgeschaltet.
	CompanyOff bool `json:"company_off"`
}

// CompanyPreference schaltet eine Art von Hinweisen für die ganze Firma.
type CompanyPreference struct {
	Type    string `json:"type"`
	Enabled bool   `json:"enabled"`
}

// Arten, die andere Dienste senden. Die Art der Benachrichtigung ist zugleich die Einstellung.
const (
	PrefQuoteAnswered   = "quote_answered"
	PrefInvoicesOverdue = "invoices_overdue"
	PrefShopOrder       = "shop_order"
	PrefChecksDue       = "checks_due"
	PrefLowStock        = "low_stock"
	PrefReturnsOverdue  = "returns_overdue"
	PrefCrewAssignment  = "crew_assignment"
	PrefCrewReminder    = "crew_reminder"
	PrefTaskAssigned    = "task_assigned"
	PrefPartnerLoans    = "partner_loans"
	PrefTaskDue         = "task_due"
)

// Arten, die dieser Dienst selbst erzeugt.
const (
	PrefMailPersonal   = "mail_received_personal"
	PrefMailShared     = "mail_received_shared"
	PrefMailSyncFailed = "mail_sync_failed"

	ChannelInApp = "in_app"
	ChannelEmail = "email"
)

// PreferenceOption is a combination the user can switch and its default.
// New mail has no e-mail channel: it could trigger itself endlessly.
type PreferenceOption struct {
	Type, Channel string
	Default       bool
	// Roles bekommen Hinweise, die an alle Zuständigen gehen. Andere Rollen sehen die
	// Art nicht einmal in den Einstellungen. Leer: für jeden, an den sie gerichtet ist.
	Roles []string
	// Company: Die Firma kann die Art für alle abschalten.
	Company bool
}

var (
	finance = []string{"admin", "manager"}
	staff   = []string{"admin", "manager", "user"}
)

func (o PreferenceOption) For(role string) bool {
	return len(o.Roles) == 0 || slices.Contains(o.Roles, role)
}

// OptionFor nennt die Einstellung zu einer Art und einem Kanal.
func OptionFor(prefType, channel string) (PreferenceOption, bool) {
	for _, option := range PreferenceCatalog {
		if option.Type == prefType && option.Channel == channel {
			return option, true
		}
	}
	return PreferenceOption{}, false
}

var PreferenceCatalog = []PreferenceOption{
	{Type: PrefQuoteAnswered, Channel: ChannelInApp, Default: true, Roles: finance, Company: true},
	{Type: PrefShopOrder, Channel: ChannelInApp, Default: true, Roles: finance, Company: true},
	{Type: PrefInvoicesOverdue, Channel: ChannelInApp, Default: true, Roles: finance, Company: true},
	{Type: PrefPartnerLoans, Channel: ChannelInApp, Default: true, Roles: finance, Company: true},
	{Type: PrefReturnsOverdue, Channel: ChannelInApp, Default: true, Roles: staff, Company: true},
	{Type: PrefLowStock, Channel: ChannelInApp, Default: true, Roles: finance, Company: true},
	{Type: PrefChecksDue, Channel: ChannelInApp, Default: true, Roles: staff, Company: true},
	{Type: PrefCrewAssignment, Channel: ChannelInApp, Default: true, Company: true},
	{Type: PrefCrewReminder, Channel: ChannelInApp, Default: true, Company: true},
	{Type: PrefTaskAssigned, Channel: ChannelInApp, Default: true, Company: true},
	{Type: PrefTaskDue, Channel: ChannelInApp, Default: true, Company: true},
	{Type: PrefMailPersonal, Channel: ChannelInApp, Default: true},
	{Type: PrefMailShared, Channel: ChannelInApp},
	{Type: PrefMailSyncFailed, Channel: ChannelInApp, Default: true},
	{Type: PrefMailSyncFailed, Channel: ChannelEmail},
}

type NotificationFilter struct {
	Page    int
	PerPage int
	IsRead  *bool
}

type UnreadCount struct {
	Count int64 `json:"count"`
}
