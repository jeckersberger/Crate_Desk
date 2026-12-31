package lending

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

func TestPriceForAPartner(t *testing.T) {
	kind := Ref{"type", uuid.New()}
	line := offered{Ref: kind, Quantity: 3, Priced: true, TotalNet: 10000}
	price := func(c conditions, o offered) int64 {
		if got := c.price(o, 4); got != nil {
			return *got
		}
		return -1
	}
	for name, test := range map[string]struct {
		terms PartnerTerms
		fixed map[Ref]int64
		line  offered
		want  int64
	}{
		"list price":              {line: line, want: 3333},
		"discount":                {terms: PartnerTerms{DiscountBP: 1000}, line: line, want: 3000},
		"on request":              {terms: PartnerTerms{PriceOnRequest: true}, line: line, want: -1},
		"without a list price":    {line: offered{Ref: kind, Quantity: 1}, want: -1},
		"fixed price comes first": {terms: PartnerTerms{DiscountBP: 1000, PriceOnRequest: true}, fixed: map[Ref]int64{kind: 500}, line: line, want: 2000},
		"free of charge":          {fixed: map[Ref]int64{kind: 0}, line: line, want: 0},
	} {
		if got := price(conditions{terms: test.terms, fixed: test.fixed}, test.line); got != test.want {
			t.Errorf("%s: %d, want %d", name, got, test.want)
		}
	}
}

func TestMatchNeverReportsMoreThanAgreed(t *testing.T) {
	loan, spot, single := uuid.New(), uuid.New(), uuid.New()
	other := uuid.New()
	terms := Terms{Lines: []Line{
		{Ref: Ref{"type", spot}, Name: "Spot", Quantity: 1, Pieces: 1},
		{Ref: Ref{"device", single}, Name: "Pult", Quantity: 1, Pieces: 2}, // with its power supply
		{Ref: Ref{"set", uuid.New()}, Name: "Kleines Set", Quantity: 1, Pieces: 3},
	}}
	devices := []lentDevice{
		{EquipmentID: uuid.New(), TypeID: &other, Name: "Kabel", Quantity: 5, CheckedOut: 5, Returned: 5, Damaged: 5},
		{EquipmentID: single, Name: "Pult", Quantity: 1},
		{EquipmentID: uuid.New(), TypeID: &spot, Name: "Spot 7", Quantity: 1},
	}
	reported, missing, extra := match(loan, terms, devices)
	sum := 0
	for _, d := range reported {
		sum += d.Quantity
		if d.Name == "Kabel" && (d.Quantity != 4 || d.Out != 4 || d.Back != 4 || d.Damaged != 4) {
			t.Fatalf("limited to what was agreed: %+v", d)
		}
	}
	if sum != 6 || len(missing) != 0 || len(extra) != 1 || extra[0] != "1 × Kabel" {
		t.Fatalf("%+v, missing %v, extra %v", reported, missing, extra)
	}
	swapped := append(slices.Clone(devices), lentDevice{EquipmentID: uuid.New(), TypeID: &spot, Name: "Spot 8", Quantity: 1, CheckedOut: 1})
	if reported, _, extra := match(loan, Terms{Lines: terms.Lines[:1]}, swapped[2:]); len(reported) != 1 || reported[0].Name != "Spot 8" || extra[0] != "1 × Spot 7" {
		t.Fatalf("the issued device counts, not the reserved one: %+v, extra %v", reported, extra)
	}
	if _, missing, _ := match(loan, terms, devices[1:]); len(missing) == 0 {
		t.Fatal("missing devices must be named")
	}
}

func TestProgress(t *testing.T) {
	for want, devices := range map[string][]Device{
		StatusConfirmed: {{Quantity: 2}},
		StatusOut:       {{Quantity: 2, Out: 1}},
		StatusReturning: {{Quantity: 2, Out: 2, Back: 1}},
		StatusClosed:    {{Quantity: 2, Out: 2, Back: 2}},
	} {
		if got := progress(devices, false); got != want {
			t.Errorf("%+v: %s, want %s", devices, got, want)
		}
	}
	// One of two was never collected: the loan ends with its period.
	partly := []Device{{Quantity: 1, Out: 1, Back: 1}, {Quantity: 1}}
	if progress(partly, false) != StatusReturning || progress(partly, true) != StatusClosed {
		t.Fatal("devices left behind")
	}
}

func TestTermsOfStrangersAreChecked(t *testing.T) {
	line := Line{Ref: Ref{"type", uuid.New()}, Name: "Spot", Unit: "Stück", Quantity: 1, Pieces: 1}
	good := Terms{From: at(1, 8, 0), Until: at(2, 8, 0), Lines: []Line{line}}
	if err := good.check(); err != nil {
		t.Fatal(err)
	}
	many := make([]Line, maxLines+1)
	for i := range many {
		many[i] = line
		many[i].ID = uuid.New()
	}
	changed := func(change func(*Line)) []Line {
		other := line
		change(&other)
		return []Line{other}
	}
	negative := int64(-1)
	for name, terms := range map[string]Terms{
		"end before start": {From: at(2, 8, 0), Until: at(1, 8, 0), Lines: []Line{line}},
		"two years":        {From: at(1, 8, 0), Until: at(1, 8, 0).AddDate(2, 0, 0), Lines: []Line{line}},
		"far away":         {From: time.Date(9000, 1, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(9000, 1, 2, 0, 0, 0, 0, time.UTC), Lines: []Line{line}},
		"nothing":          {From: at(1, 8, 0), Until: at(2, 8, 0)},
		"too many":         {From: at(1, 8, 0), Until: at(2, 8, 0), Lines: many},
		"twice":            {From: at(1, 8, 0), Until: at(2, 8, 0), Lines: []Line{line, line}},
		"negative":         {From: at(1, 8, 0), Until: at(2, 8, 0), Lines: changed(func(l *Line) { l.Quantity = -1 })},
		"huge":             {From: at(1, 8, 0), Until: at(2, 8, 0), Lines: changed(func(l *Line) { l.Quantity, l.Pieces = 1000, 1000 })},
		"unknown kind":     {From: at(1, 8, 0), Until: at(2, 8, 0), Lines: changed(func(l *Line) { l.Kind = "category" })},
		"control letters":  {From: at(1, 8, 0), Until: at(2, 8, 0), Lines: changed(func(l *Line) { l.Name = "a\x00b" })},
		"negative price":   {From: at(1, 8, 0), Until: at(2, 8, 0), Lines: changed(func(l *Line) { l.Price = &negative })},
	} {
		if terms.check() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestListJoinsLoansAndSubRentalsKeptByHand(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	loan := b.ask("pult", 1, at(1, 8, 0), at(2, 8, 0))
	b.exec(`INSERT INTO federation_requests(tenant_id,partner_id,status,start_date,end_date,item_description,quantity) VALUES($1,$2,'pending','2099-04-01','2099-04-03','Nebelmaschine',2)`, b.tenant, b.partner)
	list, total, err := b.loans.List(t.Context(), b.tenant, Filter{Role: roleBorrower, Page: 1, PerPage: 20})
	b.must(err)
	if total != 2 || list[0].Source != "manual" || list[0].Title != "2 × Nebelmaschine" || list[1].ID != loan.ID || *list[1].Total != 1000 {
		t.Fatalf("list: %+v", list)
	}
	if list, total, err = b.loans.List(t.Context(), b.tenant, Filter{Project: loan.ProjectID, Page: 1, PerPage: 20}); err != nil || total != 1 || list[0].Source != "loan" {
		t.Fatalf("of a project: %+v, %v", list, err)
	}
	for search, want := range map[string]int64{"PULT": 1, "nebel": 1, "100%": 0, " ": 2} {
		if _, total, err := b.loans.List(t.Context(), b.tenant, Filter{Role: roleBorrower, Search: search, Page: 1, PerPage: 20}); err != nil || total != want {
			t.Errorf("search %q: %d, %v", search, total, err)
		}
	}
	if _, total, _ := b.loans.List(t.Context(), uuid.New(), Filter{Page: 1, PerPage: 20}); total != 0 {
		t.Fatal("another company sees the list")
	}
}

// The listings of earlier versions become releases that nobody sees until the
// company switches them on.
func TestMigrationKeepsListingsAsReleases(t *testing.T) {
	pool, dir := testPool(t), t.TempDir()
	source := filepath.Join("..", "..", "migrations")
	files, _ := filepath.Glob(filepath.Join(source, "00[1-4]_*.sql"))
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(file)), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(t.Context(), pool, dir); err != nil {
		t.Fatal(err)
	}
	tenant, active, off := uuid.New(), uuid.New(), uuid.New()
	for _, row := range []struct {
		device uuid.UUID
		on     bool
		rate   int
	}{{active, true, 1500}, {active, true, 1200}, {off, false, 900}} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO shared_listings(tenant_id,equipment_id,is_active,daily_rate) VALUES($1,$2,$3,$4)`, tenant, row.device, row.on, row.rate); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RunMigrations(t.Context(), pool, source); err != nil {
		t.Fatal(err)
	}
	s := &Service{pool: pool}
	shares, err := s.Shares(t.Context(), tenant)
	if err != nil || len(shares) != 1 || shares[0].RefID != active || *shares[0].DayPrice != 1500 {
		t.Fatalf("releases: %+v, %v", shares, err)
	}
	if settings, err := s.Settings(t.Context(), tenant); err != nil || settings.Enabled {
		t.Fatal("releases start switched off")
	}
}
