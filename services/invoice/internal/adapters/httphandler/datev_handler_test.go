package httphandler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type memDatev struct{ s *memoryStore }

func (r memDatev) GetSettings(_ context.Context, tenant uuid.UUID) (*domain.DatevSettings, error) {
	settings, ok := r.s.datev[tenant]
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	settings.CollectiveAccount = r.s.accounts[[2]uuid.UUID{tenant, domain.CollectiveCustomer}]
	return &settings, nil
}
func (r memDatev) GetSettingsForUpdate(ctx context.Context, tenant uuid.UUID) (*domain.DatevSettings, error) {
	return r.GetSettings(ctx, tenant)
}
func (r memDatev) SaveSettings(_ context.Context, settings *domain.DatevSettings) error {
	r.s.datev[settings.TenantID] = *settings
	return nil
}
func (r memDatev) ListAccounts(_ context.Context, tenant uuid.UUID) ([]*domain.DatevAccount, error) {
	result := []*domain.DatevAccount{}
	for key, number := range r.s.accounts {
		if key[0] == tenant {
			result = append(result, &domain.DatevAccount{CustomerID: key[1], AccountNumber: number})
		}
	}
	return result, nil
}
func (r memDatev) SaveAccount(_ context.Context, tenant uuid.UUID, account domain.DatevAccount) error {
	r.s.accounts[[2]uuid.UUID{tenant, account.CustomerID}] = account.AccountNumber
	return nil
}
func (r memDatev) RescaleAccounts(_ context.Context, tenant uuid.UUID, from, to int) error {
	for key, number := range r.s.accounts {
		if key[0] == tenant {
			r.s.accounts[key], _ = domain.RescaleAccount(number, from, to)
		}
	}
	return nil
}
func (r memDatev) ListDebtors(_ context.Context, tenant uuid.UUID) ([]*domain.DatevDebtor, error) {
	names := map[uuid.UUID]string{}
	for _, inv := range r.s.invoices {
		if inv.TenantID == tenant && inv.CustomerID != nil {
			names[*inv.CustomerID] = inv.CustomerName
		}
	}
	result := []*domain.DatevDebtor{}
	for id, name := range names {
		debtor := &domain.DatevDebtor{CustomerID: id, CustomerName: name}
		if number, ok := r.s.accounts[[2]uuid.UUID{tenant, id}]; ok {
			debtor.AccountNumber = &number
		}
		result = append(result, debtor)
	}
	return result, nil
}

const datevExportPath = "/api/v1/invoices/datev-export?from=2026-01-01&to=2026-12-31"

func datevSettings() map[string]any {
	return map[string]any{"consultant_number": 29098, "client_number": 55003, "fiscal_year_start_month": 1, "account_length": 4, "chart_of_accounts": "skr03", "collective_account": 10000}
}

// seedDatev legt eine abgeschlossene Rechnung mit Kundenbezug an.
func (h *testHarness) seedDatev() uuid.UUID {
	inv := h.seedInvoice(domain.StatusFinalized)
	h.seedInvoiceItem(inv.ID)
	customer := uuid.New()
	inv.CustomerID, inv.InvoiceDate = &customer, "2026-03-15"
	h.store.invoices[inv.ID] = *inv
	return customer
}

func decodeData[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var body struct{ Data T }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

func TestDatev_MissingSettingsExplained(t *testing.T) {
	h := newTestHarness()
	h.seedDatev()
	w := h.as("GET", datevExportPath, nil)
	testutil.AssertStatus(t, w, 400)
	if !strings.Contains(w.Body.String(), "Berater- und Mandantennummer") || len(h.store.accounts) != 0 {
		t.Fatalf("Meldung oder Zustand falsch: %s", w.Body)
	}
	w = h.as("GET", "/api/v1/invoices/datev/settings", nil)
	testutil.AssertStatus(t, w, 200)
	if settings := decodeData[domain.DatevSettings](t, w); settings.Configured || settings.AccountLength != 4 {
		t.Fatalf("Vorgaben falsch: %+v", settings)
	}
}

func TestDatev_SettingsDebtorsAndExport(t *testing.T) {
	h := newTestHarness()
	customer := h.seedDatev()
	testutil.AssertStatus(t, h.as("PUT", "/api/v1/invoices/datev/settings", datevSettings()), 200)
	debtors := decodeData[[]domain.DatevDebtor](t, h.as("GET", "/api/v1/invoices/datev/debtors", nil))
	if len(debtors) != 1 || debtors[0].AccountNumber != nil {
		t.Fatalf("vor dem Export darf keine Nummer vergeben sein: %+v", debtors)
	}
	path := "/api/v1/invoices/datev/debtors/" + customer.String()
	testutil.AssertStatus(t, h.as("PUT", path, map[string]any{"account_number": 12345}), 200)
	testutil.AssertStatus(t, h.as("PUT", path, map[string]any{"account_number": 10000}), 409)
	testutil.AssertStatus(t, h.as("PUT", path, map[string]any{"account_number": 5}), 400)
	testutil.AssertStatus(t, h.as("PUT", "/api/v1/invoices/datev/debtors/"+uuid.NewString(), map[string]any{"account_number": 12346}), 404)
	testutil.AssertStatus(t, h.as("PUT", "/api/v1/invoices/datev/debtors/x", map[string]any{"account_number": 12346}), 400)

	for _, target := range []string{datevExportPath, "/api/v1/export/datev?from=2026-01-01&to=2026-12-31"} {
		w := h.as("GET", target, nil)
		testutil.AssertStatus(t, w, 200)
		if w.Header().Get("Content-Disposition") != `attachment; filename="EXTF_Buchungsstapel_20260101_20261231.csv"` || w.Header().Get("X-Datev-Review") != "0" {
			t.Fatalf("Kopfdaten falsch: %v", w.Header())
		}
		if !bytes.HasPrefix(w.Body.Bytes(), []byte(`"EXTF";700;21;`)) || !bytes.Contains(w.Body.Bytes(), []byte(`119,00;"S";"";;;"";12345;8400;"";1503;`)) {
			t.Fatalf("Inhalt falsch: %s", w.Body)
		}
	}
}

func TestDatev_ExportCSV_MissingParams(t *testing.T) {
	testutil.AssertStatus(t, newTestHarness().as("GET", "/api/v1/invoices/datev-export", nil), 400)
}

// Der Export vergibt Nummern und enthält alle Umsätze: nur Leitung und Verwaltung.
func TestDatev_Roles(t *testing.T) {
	h := newTestHarness()
	for _, route := range [][2]string{{"GET", datevExportPath}, {"GET", "/api/v1/export/datev"}, {"GET", "/api/v1/invoices/datev/settings"},
		{"PUT", "/api/v1/invoices/datev/settings"}, {"GET", "/api/v1/invoices/datev/debtors"}, {"PUT", "/api/v1/invoices/datev/debtors/" + uuid.NewString()}} {
		req := testutil.NewJSONRequest(route[0], route[1], nil)
		testutil.AssertStatus(t, h.do(req), 401)
		req = testutil.NewJSONRequest(route[0], route[1], nil)
		req.Header.Set("Authorization", "Bearer "+h.viewerToken())
		testutil.AssertStatus(t, h.do(req), 403)
	}
	req := testutil.NewJSONRequest("PUT", "/api/v1/invoices/datev/settings", datevSettings())
	req.Header.Set("Authorization", "Bearer "+h.managerToken())
	testutil.AssertStatus(t, h.do(req), 200)
}
