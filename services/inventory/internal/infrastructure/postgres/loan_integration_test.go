package postgres

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type loanFixture struct {
	*rentalFixture
	loans *LoanRepo
	loan  domain.LoanSync
}

func loanTest(t *testing.T, devices ...domain.LoanDevice) *loanFixture {
	t.Helper()
	f := rentalTest(t, 1)
	from := time.Now().UTC().Truncate(time.Hour).Add(48 * time.Hour)
	return &loanFixture{f, NewLoanRepo(f.pool), domain.LoanSync{TenantID: f.tenant, ActorID: f.actor, LoanID: uuid.New(), Partner: "Bühne Süd", ProjectID: f.project, From: from, Until: from.Add(26 * time.Hour), Devices: devices}}
}

func lamp(barcode string) domain.LoanDevice {
	return domain.LoanDevice{SourceID: uuid.New(), Name: "Lampe", Unit: "Stück", Quantity: 1, Barcode: barcode}
}

func (f *loanFixture) sync(t *testing.T) []domain.LoanedDevice {
	t.Helper()
	devices, err := f.loans.Sync(context.Background(), f.loan)
	if err != nil {
		t.Fatal(err)
	}
	return devices
}

func (f *loanFixture) id(d domain.LoanDevice) uuid.UUID {
	return loanEquipmentID(f.tenant, f.loan.LoanID, d.SourceID)
}

func (f *loanFixture) use(id uuid.UUID, project uuid.UUID, action string) error {
	c := rental.Command{OperationID: uuid.New(), Action: action, ProjectID: &project, EquipmentID: id, Quantity: 1}
	if action == rental.Checkin {
		c.Disposition = rental.Serviceable
	}
	_, err := f.execute(c)
	return err
}

func TestLoanIsUsableExactlyInItsPeriod(t *testing.T) {
	device := lamp("EQP-1")
	f := loanTest(t, device)
	got := f.sync(t)
	if len(got) != 1 || !got[0].Active || got[0].Note != "" {
		t.Fatalf("sync: %+v", got)
	}
	id := f.id(device)
	booked, err := f.repo.List(context.Background(), f.tenant, f.project, true)
	if err != nil || len(booked) != 1 || booked[0].EquipmentID != id || !booked[0].StartsAt.Equal(f.loan.From) || !booked[0].EndsAt.Equal(f.loan.Until) {
		t.Fatalf("not assigned to the project: %+v %v", booked, err)
	}
	if again := f.sync(t); len(again) != 1 || again[0].Note != "" {
		t.Fatalf("repeated sync: %+v", again)
	}
	f.equipment = id
	free := func(from, to time.Time) int64 { n, _ := f.available(t, from, to); return n }
	if _, err := f.execute(rental.Command{OperationID: uuid.New(), Action: rental.Release, ProjectID: &f.project, EquipmentID: id}); err != nil {
		t.Fatal(err)
	}
	minute := time.Minute
	if free(f.loan.From, f.loan.Until) != 1 || free(f.loan.From.Add(-minute), f.loan.Until) != 0 || free(f.loan.From, f.loan.Until.Add(minute)) != 0 {
		t.Fatal("the loan period is not exact to the minute")
	}
	// Someone removed it from the project; the next message does not put it back.
	f.sync(t)
	if free(f.loan.From, f.loan.Until) != 1 {
		t.Fatal("assigned again against the user's decision")
	}
	err = f.reserve(f.loan.From.Add(-minute), f.loan.Until, 1)
	requireConflict(t, err)
	if !strings.Contains(err.Error(), "Bühne Süd") {
		t.Fatalf("the message does not name the reason: %v", err)
	}
	if err := f.reserve(f.loan.From, f.loan.Until, 1); err != nil {
		t.Fatal(err)
	}
	// Shortening the loan makes the reservation a shortage.
	f.loan.Until = f.loan.Until.Add(-time.Hour)
	f.sync(t)
	shortages, err := NewAvailabilityRepo(f.pool).ListShortages(context.Background(), f.tenant, f.loan.From, f.loan.Until.Add(48*time.Hour))
	if err != nil || len(shortages) != 1 || shortages[0].Missing != 1 || shortages[0].LoanPartner != "Bühne Süd" || !shortages[0].From.Equal(f.loan.Until) || !shortages[0].To.Equal(f.loan.Until.Add(time.Hour)) {
		t.Fatalf("shortages: %+v %v", shortages, err)
	}
}

func TestLoanPeriodMovesItsReservation(t *testing.T) {
	device := lamp("A")
	f := loanTest(t, device)
	f.sync(t)
	old := f.loan
	f.loan.From, f.loan.Until = f.loan.From.Add(time.Hour), f.loan.Until.Add(24*time.Hour)
	f.sync(t)
	booked, _ := f.repo.List(context.Background(), f.tenant, f.project, true)
	if !booked[0].StartsAt.Equal(f.loan.From) || !booked[0].EndsAt.Equal(f.loan.Until) {
		t.Fatalf("not moved: %+v", booked[0])
	}
	// Moving the own project beyond the loan names the loan as the reason.
	result, err := f.repo.ExecutePeriod(context.Background(), f.tenant, f.actor, rental.PeriodCommand{OperationID: uuid.New(), ProjectID: f.project,
		Moves: []rental.PeriodMove{{From: &f.loan.From, Until: &f.loan.Until, StartsAt: old.From, EndsAt: f.loan.Until}}}, func(context.Context, string, uuid.UUID) error { return nil })
	if err != nil || result.Accepted || len(result.Conflicts) != 1 || result.Conflicts[0].LoanPartner != "Bühne Süd" || !result.Conflicts[0].LoanFrom.Equal(f.loan.From) {
		t.Fatalf("period: %+v %v", result, err)
	}
}

func TestLoanSwapReturnAndArchive(t *testing.T) {
	first, second, third := lamp("A"), lamp("B"), lamp("C")
	f := loanTest(t, first, second)
	f.sync(t)
	if err := f.use(f.id(first), f.project, rental.Checkout); err != nil {
		t.Fatal(err)
	}
	// Both are replaced by the partner: the one still out here stays.
	f.loan.Devices = []domain.LoanDevice{third}
	got := f.sync(t)
	if len(got) != 2 {
		t.Fatalf("after the swap: %+v", got)
	}
	state := map[uuid.UUID]domain.LoanedDevice{}
	for _, d := range got {
		state[d.EquipmentID] = d
	}
	if kept := state[f.id(first)]; !kept.Active || kept.Outstanding != 1 || kept.Note == "" {
		t.Fatalf("moved device: %+v", kept)
	}
	if !state[f.id(third)].Active {
		t.Fatal("replacement missing")
	}
	repo := NewEquipmentRepo(f.pool)
	if found, _ := repo.ResolveCandidates(context.Background(), f.tenant, "B", "barcode", nil); len(found) != 0 {
		t.Fatal("the replaced device still answers scans")
	}
	if err := f.use(f.id(first), f.project, rental.Checkin); err != nil {
		t.Fatal(err)
	}
	third.Back = true
	f.loan.Devices = []domain.LoanDevice{third}
	if err := f.use(f.id(third), f.project, rental.Checkout); err != nil {
		t.Fatal(err)
	}
	if got = f.sync(t); len(got) != 1 || !got[0].Active || !strings.Contains(got[0].Note, "noch ausgegeben") {
		t.Fatalf("returned there, still out here: %+v", got)
	}
	if err := f.use(f.id(third), f.project, rental.Checkin); err != nil {
		t.Fatal(err)
	}
	if got = f.sync(t); len(got) != 1 || got[0].Active || got[0].Note != "" {
		t.Fatalf("not archived: %+v", got)
	}
	list, total, err := repo.List(context.Background(), f.tenant, domain.EquipmentFilter{Page: 1, PerPage: 50})
	if err != nil || total != 1 || list[0].Loan != nil {
		t.Fatalf("archived loans in the list: %d %v", total, err)
	}
	usage, err := f.repo.EquipmentUsage(context.Background(), f.tenant, "2000-01-01", "2100-01-01", time.Now().Format("2006-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	marked := 0
	for _, u := range usage {
		if u.LoanPartner == "Bühne Süd" {
			marked++
		}
	}
	if marked != 2 {
		t.Fatalf("the evaluation marks %d borrowed devices", marked)
	}
}

func TestLoanEndsWhileReservedElsewhere(t *testing.T) {
	device := lamp("A")
	f := loanTest(t, device)
	f.sync(t)
	id := f.id(device)
	f.equipment = id
	f.must(t, rental.Command{OperationID: uuid.New(), Action: rental.Release, ProjectID: &f.project, EquipmentID: id})
	if err := f.reserve(f.loan.From, f.loan.Until, 1); err != nil {
		t.Fatal(err)
	}
	f.loan.Devices = nil
	if got := f.sync(t); len(got) != 1 || !got[0].Active || !strings.Contains(got[0].Note, "eingeplant") {
		t.Fatalf("%+v", got)
	}
	if shortages, err := NewAvailabilityRepo(f.pool).ListShortages(context.Background(), f.tenant, f.loan.From, f.loan.Until); err != nil || len(shortages) != 1 {
		t.Fatalf("the other project is not warned: %+v %v", shortages, err)
	}
}

func TestLoanCodesAndMasterdata(t *testing.T) {
	device := lamp("EQP-2026-00001")
	device.RFIDTag, device.SerialNumber = "ab12", "S-9"
	f := loanTest(t, device)
	ctx, repo, id := context.Background(), NewEquipmentRepo(f.pool), f.id(device)
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET barcode='EQP-2026-00001' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	f.sync(t)
	both, err := repo.ResolveCandidates(ctx, f.tenant, "EQP-2026-00001", "barcode", nil)
	if err != nil || len(both) != 2 || both[0].ID != f.equipment || both[0].Origin != "Eigenes Gerät" || both[1].ID != id || both[1].Origin != "Leihgerät von Bühne Süd" {
		t.Fatalf("candidates: %+v %v", both, err)
	}
	if one, err := repo.ResolveCandidates(ctx, f.tenant, "EQP-2026-00001", "barcode", &f.project); err != nil || len(one) != 1 || one[0].ID != id {
		t.Fatalf("the project does not decide: %+v %v", one, err)
	}
	service := application.NewEquipmentService(repo, NewHistoryRepo(f.pool), zerolog.Nop())
	for _, code := range [][2]string{{"AB12", "rfid"}, {"S-9", "serial"}, {"ab12", ""}} {
		found, err := service.ResolveByIdentifier(ctx, f.tenant, code[0], code[1], nil)
		if err != nil || found.ID != id || found.Loan == nil || found.Loan.Partner != "Bühne Süd" || found.Barcode != "" {
			t.Fatalf("%v: %+v %v", code, found, err)
		}
	}
	_, err = service.ResolveByIdentifier(ctx, f.tenant, "EQP-2026-00001", "", nil)
	requireConflict(t, err)

	// Nobody can turn it into own stock.
	requireConflict(t, repo.Deactivate(ctx, id, f.tenant))
	loaned, err := repo.GetByID(ctx, id, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	requireConflict(t, repo.Update(ctx, loaned))
	requireConflict(t, f.repo.SetAccessory(ctx, f.tenant, f.actor, f.equipment, id, domain.AccessoryRequest{Quantity: 1}))
	visible := true
	if err := NewShopRepo(f.pool).Change(ctx, f.tenant, f.actor, domain.ShopChange{Items: []domain.ShopRef{{Kind: domain.ShopDevice, ID: id}}, Visible: &visible}); err == nil {
		t.Fatal("borrowed device in the shop")
	}
	if items, _, err := NewShopRepo(f.pool).Items(ctx, f.tenant, domain.ShopFilter{Page: 1, PerPage: 50}); err != nil || len(items) != 1 || items[0].ID != f.equipment {
		t.Fatalf("shop offer: %+v %v", items, err)
	}
	count, err := f.repo.CreateCount(ctx, f.tenant, f.actor, rental.CountCreate{OperationID: uuid.New(), LocationIDs: []*uuid.UUID{nil}}, func(context.Context, string, uuid.UUID) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	var counted int
	if err := f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM stock_count_equipment WHERE tenant_id=$1 AND count_id=$2`, f.tenant, count.Check.ID).Scan(&counted); err != nil || counted != 1 {
		t.Fatalf("borrowed devices are counted: %d %v", counted, err)
	}
}

func TestCompanyBarcodePrefix(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	next := func(tenant uuid.UUID) (code string) {
		if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) (err error) { code, err = allocateBarcode(ctx, tx, tenant); return }); err != nil {
			t.Fatal(err)
		}
		return
	}
	code := next(f.tenant)
	if !regexp.MustCompile(`^[2-9A-HJ-NP-Z]{3}-\d{4}-00001$`).MatchString(code) || strings.HasPrefix(code, "EQP") || next(uuid.New()) == code {
		t.Fatalf("new company: %s", code)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET barcode='EQP-2025-00007' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	if code = next(f.tenant); !strings.HasPrefix(code, "EQP-") {
		t.Fatalf("existing labels: %s", code)
	}
}
