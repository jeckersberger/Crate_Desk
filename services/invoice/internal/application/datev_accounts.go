package application

import (
	"context"
	"errors"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const datevSettingsMissing = "Für DATEV fehlen noch Berater- und Mandantennummer. Bitte zuerst die DATEV-Einstellungen ausfüllen."

// UpdateDatevSettingsRequest enthält die Angaben der Steuerberatung. Ohne
// next_account bleibt die laufende Nummer unverändert.
type UpdateDatevSettingsRequest struct {
	ConsultantNumber     int64  `json:"consultant_number"`
	ClientNumber         int64  `json:"client_number"`
	FiscalYearStartMonth int    `json:"fiscal_year_start_month"`
	AccountLength        int    `json:"account_length"`
	ChartOfAccounts      string `json:"chart_of_accounts"`
	CollectiveAccount    int64  `json:"collective_account"`
	NextAccount          *int64 `json:"next_account"`
}

// GetSettings liefert die DATEV-Angaben; ohne gespeicherte Angaben die Vorgaben
// mit configured=false.
func (s *DatevService) GetSettings(ctx context.Context, tenantID uuid.UUID) (*domain.DatevSettings, error) {
	settings, err := s.store.Repos().Datev.GetSettings(ctx, tenantID)
	if isNotFound(err) {
		first, _ := domain.DebtorRange(domain.MinAccountLength)
		return &domain.DatevSettings{TenantID: tenantID, FiscalYearStartMonth: 1, AccountLength: domain.MinAccountLength,
			ChartOfAccounts: domain.ChartSKR03, CollectiveAccount: first, NextAccount: first + 1}, nil
	}
	return settings, err
}

// UpdateSettings prüft und speichert die DATEV-Angaben. Ändert sich die
// Kontenlänge, werden vorhandene Debitorenkonten wie in DATEV um Nullen angepasst.
func (s *DatevService) UpdateSettings(ctx context.Context, tenantID uuid.UUID, req UpdateDatevSettingsRequest) (*domain.DatevSettings, error) {
	if err := validateDatevSettings(req); err != nil {
		return nil, err
	}
	var saved *domain.DatevSettings
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		current, err := repos.Datev.GetSettingsForUpdate(ctx, tenantID)
		if err != nil && !isNotFound(err) {
			return err
		}
		first, _ := domain.DebtorRange(req.AccountLength)
		saved = &domain.DatevSettings{TenantID: tenantID, Configured: true, ConsultantNumber: req.ConsultantNumber, ClientNumber: req.ClientNumber,
			FiscalYearStartMonth: req.FiscalYearStartMonth, AccountLength: req.AccountLength, ChartOfAccounts: req.ChartOfAccounts,
			CollectiveAccount: req.CollectiveAccount, NextAccount: first + 1}
		if current != nil {
			if saved.NextAccount, err = rescaleAccounts(ctx, repos, current, req.AccountLength); err != nil {
				return err
			}
		}
		pick(&saved.NextAccount, req.NextAccount)
		if err := repos.Datev.SaveSettings(ctx, saved); err != nil {
			return err
		}
		return assignAccount(ctx, repos, saved, domain.CollectiveCustomer, req.CollectiveAccount)
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func validateDatevSettings(req UpdateDatevSettingsRequest) error {
	switch {
	case req.ConsultantNumber < 1001 || req.ConsultantNumber > 9_999_999:
		return badRequest("Die Beraternummer muss zwischen 1001 und 9999999 liegen.")
	case req.ClientNumber < 1 || req.ClientNumber > 99_999:
		return badRequest("Die Mandantennummer muss zwischen 1 und 99999 liegen.")
	case req.FiscalYearStartMonth < 1 || req.FiscalYearStartMonth > 12:
		return badRequest("Der erste Monat des Wirtschaftsjahres muss zwischen 1 und 12 liegen.")
	case req.AccountLength < domain.MinAccountLength || req.AccountLength > domain.MaxAccountLength:
		return badRequest("Die Sachkontenlänge muss zwischen %d und %d Stellen liegen.", domain.MinAccountLength, domain.MaxAccountLength)
	case req.ChartOfAccounts != domain.ChartSKR03 && req.ChartOfAccounts != domain.ChartSKR04:
		return badRequest("Der Kontenrahmen muss SKR03 oder SKR04 sein.")
	}
	if err := validateDebtorAccount("Das Sammelkonto", req.CollectiveAccount, req.AccountLength); err != nil {
		return err
	}
	if req.NextAccount != nil {
		return validateDebtorAccount("Die nächste Debitorennummer", *req.NextAccount, req.AccountLength)
	}
	return nil
}

func validateDebtorAccount(label string, account int64, accountLength int) error {
	first, last := domain.DebtorRange(accountLength)
	if account < first || account > last {
		return badRequest("%s muss bei %d-stelligen Sachkonten zwischen %d und %d liegen.", label, accountLength, first, last)
	}
	return nil
}

// rescaleAccounts passt vorhandene Konten der neuen Länge an und liefert die
// ebenso angepasste nächste Nummer.
func rescaleAccounts(ctx context.Context, repos domain.Repositories, current *domain.DatevSettings, length int) (int64, error) {
	if current.AccountLength == length {
		return current.NextAccount, nil
	}
	accounts, err := repos.Datev.ListAccounts(ctx, current.TenantID)
	if err != nil {
		return 0, err
	}
	for _, account := range accounts {
		if _, ok := domain.RescaleAccount(account.AccountNumber, current.AccountLength, length); !ok {
			return 0, conflict("Die Kontenlänge lässt sich nicht verkürzen: Das Debitorenkonto %d würde Stellen verlieren.", account.AccountNumber)
		}
	}
	if err := repos.Datev.RescaleAccounts(ctx, current.TenantID, current.AccountLength, length); err != nil {
		return 0, err
	}
	next, exact := domain.RescaleAccount(current.NextAccount, current.AccountLength, length)
	if !exact {
		next++
	}
	return next, nil
}

// ListDebtors liefert alle Kunden mit Rechnungen und ihre Debitorennummern.
func (s *DatevService) ListDebtors(ctx context.Context, tenantID uuid.UUID) ([]*domain.DatevDebtor, error) {
	return s.store.Repos().Datev.ListDebtors(ctx, tenantID)
}

// UpdateDebtor übernimmt eine Debitorennummer, etwa die der Steuerberatung.
func (s *DatevService) UpdateDebtor(ctx context.Context, tenantID, customerID uuid.UUID, account int64) (*domain.DatevDebtor, error) {
	var changed *domain.DatevDebtor
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		settings, err := lockDatevSettings(ctx, repos, tenantID)
		if err != nil {
			return err
		}
		if err := validateDebtorAccount("Die Debitorennummer", account, settings.AccountLength); err != nil {
			return err
		}
		debtors, err := repos.Datev.ListDebtors(ctx, tenantID)
		if err != nil {
			return err
		}
		for _, debtor := range debtors {
			if debtor.CustomerID == customerID {
				changed = debtor
			}
		}
		if changed == nil {
			return apperrors.Wrap(apperrors.ErrNotFound, "Für diesen Kunden gibt es noch keine Rechnung.")
		}
		changed.AccountNumber = &account
		return assignAccount(ctx, repos, settings, customerID, account)
	})
	if err != nil {
		return nil, err
	}
	return changed, nil
}

func lockDatevSettings(ctx context.Context, repos domain.Repositories, tenantID uuid.UUID) (*domain.DatevSettings, error) {
	settings, err := repos.Datev.GetSettingsForUpdate(ctx, tenantID)
	if isNotFound(err) {
		return nil, badRequest(datevSettingsMissing)
	}
	return settings, err
}

// assignAccount speichert ein von Hand gewähltes Konto. Doppelte Nummern nennt
// die Meldung beim Namen; die Datenbankregel bleibt die letzte Sicherung.
func assignAccount(ctx context.Context, repos domain.Repositories, settings *domain.DatevSettings, customerID uuid.UUID, number int64) error {
	accounts, err := repos.Datev.ListAccounts(ctx, settings.TenantID)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		if account.AccountNumber != number || account.CustomerID == customerID {
			continue
		}
		if account.CustomerID == domain.CollectiveCustomer {
			return conflict("Das Konto %d ist bereits das Sammelkonto.", number)
		}
		return conflict("Das Konto %d gehört bereits zu %s.", number, debtorName(ctx, repos, settings.TenantID, account.CustomerID))
	}
	return repos.Datev.SaveAccount(ctx, settings.TenantID, domain.DatevAccount{CustomerID: customerID, AccountNumber: number})
}

func debtorName(ctx context.Context, repos domain.Repositories, tenantID, customerID uuid.UUID) string {
	if debtors, err := repos.Datev.ListDebtors(ctx, tenantID); err == nil {
		for _, debtor := range debtors {
			if debtor.CustomerID == customerID && debtor.CustomerName != "" {
				return "„" + debtor.CustomerName + "“"
			}
		}
	}
	return "einem anderen Kunden"
}

func customerKey(inv *domain.Invoice) uuid.UUID {
	if inv.CustomerID == nil {
		return domain.CollectiveCustomer
	}
	return *inv.CustomerID
}

// debtorAccounts liefert die Einstellungen und das Konto jedes Kunden. Fehlende
// Nummern werden unter Sperre vergeben, sodass gleichzeitige Exporte einem
// Kunden dieselbe und zwei Kunden nie die gleiche Nummer geben.
func (s *DatevService) debtorAccounts(ctx context.Context, tenantID uuid.UUID, invoices []*domain.Invoice) (settings *domain.DatevSettings, accounts map[uuid.UUID]int64, err error) {
	err = s.store.InTx(ctx, func(repos domain.Repositories) error {
		if settings, err = lockDatevSettings(ctx, repos, tenantID); err != nil {
			return err
		}
		existing, err := repos.Datev.ListAccounts(ctx, tenantID)
		if err != nil {
			return err
		}
		accounts = make(map[uuid.UUID]int64, len(existing))
		used := make(map[int64]bool, len(existing))
		for _, account := range existing {
			accounts[account.CustomerID], used[account.AccountNumber] = account.AccountNumber, true
		}
		assigned := false
		for _, inv := range invoices {
			customer := customerKey(inv)
			if _, known := accounts[customer]; known {
				continue
			}
			number, err := domain.NextDebtorAccount(settings, used)
			if errors.Is(err, domain.ErrDebtorAccountsExhausted) {
				return conflict("Es ist keine Debitorennummer mehr frei. Bitte in den DATEV-Einstellungen eine kleinere nächste Nummer eintragen.")
			}
			if err := repos.Datev.SaveAccount(ctx, tenantID, domain.DatevAccount{CustomerID: customer, AccountNumber: number}); err != nil {
				return err
			}
			accounts[customer], used[number], settings.NextAccount, assigned = number, true, number+1, true
		}
		if !assigned {
			return nil
		}
		return repos.Datev.SaveSettings(ctx, settings)
	})
	return settings, accounts, err
}
