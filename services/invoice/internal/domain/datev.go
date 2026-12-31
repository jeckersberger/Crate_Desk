package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Kontenrahmen für den DATEV-Export.
const (
	ChartSKR03 = "skr03"
	ChartSKR04 = "skr04"
)

// Grenzen der Sachkontenlänge laut DATEV-Format.
const (
	MinAccountLength = 4
	MaxAccountLength = 8
)

// CollectiveCustomer steht für alle Rechnungen ohne Kundenbezug (Sammelkonto).
var CollectiveCustomer = uuid.Nil

// ErrDebtorAccountsExhausted meldet, dass kein Debitorenkonto mehr frei ist.
var ErrDebtorAccountsExhausted = errors.New("no debtor account left")

// DatevSettings sind die Angaben der Steuerberatung für den Buchungsstapel.
type DatevSettings struct {
	TenantID             uuid.UUID  `json:"-"`
	Configured           bool       `json:"configured"`
	ConsultantNumber     int64      `json:"consultant_number"`
	ClientNumber         int64      `json:"client_number"`
	FiscalYearStartMonth int        `json:"fiscal_year_start_month"`
	AccountLength        int        `json:"account_length"`
	ChartOfAccounts      string     `json:"chart_of_accounts"`
	CollectiveAccount    int64      `json:"collective_account"`
	NextAccount          int64      `json:"next_account"`
	UpdatedAt            *time.Time `json:"updated_at,omitempty"`
}

// DatevAccount ordnet einem Kunden sein Debitorenkonto zu.
type DatevAccount struct {
	CustomerID    uuid.UUID
	AccountNumber int64
}

// DatevDebtor ist ein Kunde mit seinem Debitorenkonto; nil heißt noch keines.
type DatevDebtor struct {
	CustomerID    uuid.UUID `json:"customer_id"`
	CustomerName  string    `json:"customer_name"`
	AccountNumber *int64    `json:"account_number"`
}

// DatevRepository speichert DATEV-Angaben und Debitorenkonten.
type DatevRepository interface {
	GetSettings(ctx context.Context, tenantID uuid.UUID) (*DatevSettings, error)
	// GetSettingsForUpdate sperrt die Nummernvergabe der Firma bis zum Transaktionsende.
	GetSettingsForUpdate(ctx context.Context, tenantID uuid.UUID) (*DatevSettings, error)
	SaveSettings(ctx context.Context, settings *DatevSettings) error
	ListAccounts(ctx context.Context, tenantID uuid.UUID) ([]*DatevAccount, error)
	SaveAccount(ctx context.Context, tenantID uuid.UUID, account DatevAccount) error
	// RescaleAccounts passt alle Konten einer geänderten Kontenlänge an.
	RescaleAccounts(ctx context.Context, tenantID uuid.UUID, fromLength, toLength int) error
	ListDebtors(ctx context.Context, tenantID uuid.UUID) ([]*DatevDebtor, error)
}

func pow10(exponent int) int64 {
	result := int64(1)
	for ; exponent > 0; exponent-- {
		result *= 10
	}
	return result
}

// DebtorRange liefert den Debitorenbereich. Personenkonten sind eine Stelle
// länger als Sachkonten; bei vier Stellen sind es 10000 bis 69999.
func DebtorRange(accountLength int) (first, last int64) {
	unit := pow10(accountLength)
	return unit, 7*unit - 1
}

// RescaleAccount verlängert ein Konto um Nullen oder kürzt es darum, so wie
// DATEV die Kontenlänge ändert. ok ist false, wenn dabei Stellen verloren gingen.
func RescaleAccount(account int64, fromLength, toLength int) (scaled int64, ok bool) {
	if toLength >= fromLength {
		return account * pow10(toLength-fromLength), true
	}
	divisor := pow10(fromLength - toLength)
	return account / divisor, account%divisor == 0
}

// NextDebtorAccount sucht ab der nächsten Nummer das erste freie Konto.
func NextDebtorAccount(settings *DatevSettings, used map[int64]bool) (int64, error) {
	first, last := DebtorRange(settings.AccountLength)
	for number := max(settings.NextAccount, first); number <= last; number++ {
		if !used[number] {
			return number, nil
		}
	}
	return 0, ErrDebtorAccountsExhausted
}
