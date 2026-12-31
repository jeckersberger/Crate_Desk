package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/application"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func TestLoanOfferShowsOnlyWhatIsReleased(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	light, moving, kind, set := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO categories(id,tenant_id,name,parent_id) VALUES($1,$3,'Licht',NULL),($2,$3,'Bewegt',$1)`, light, moving, f.tenant)
	exec(`INSERT INTO equipment_types(id,tenant_id,name,category_id,default_rental_price_day) VALUES($1,$2,'Movinghead 300',$3,5000)`, kind, f.tenant, moving)
	pieces := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for i, id := range pieces {
		exec(`INSERT INTO equipment(id,tenant_id,name,equipment_type_id,rental_price_day,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$2,'MH '||($3::int)::text,$4,5000,'available','operational',1,1,true)`, id, f.tenant, i+1, kind)
	}
	exec(`UPDATE equipment SET name='Nebelmaschine',category_id=$2,rental_price_day=2000 WHERE id=$1`, f.equipment, light)
	exec(`INSERT INTO equipment_bundles(id,tenant_id,name,is_active) VALUES($1,$2,'Lichtset',true)`, set, f.tenant)
	exec(`INSERT INTO equipment_bundle_items(id,bundle_id,equipment_type_id,quantity,is_optional) VALUES($1,$2,$3,2,false)`, uuid.New(), set, kind)
	// A borrowed device is never passed on.
	from := time.Date(2031, 5, 2, 8, 0, 0, 0, time.UTC)
	repo := NewLoanRepo(f.pool)
	if _, err := repo.Sync(ctx, domain.LoanSync{TenantID: f.tenant, ActorID: f.actor, LoanID: uuid.New(), Partner: "Dritte", ProjectID: f.project, From: from, Until: from.Add(48 * time.Hour), Devices: []domain.LoanDevice{lamp("X")}}); err != nil {
		t.Fatal(err)
	}
	service := application.NewLoanService(repo, func(s domain.LoanShares) application.ShopStore { return repo.SharedStore(s) }, application.NewPricingService(NewPriceRuleRepo(f.pool), nil, zerolog.Nop()))
	ask := func(req application.LoanOfferRequest) *application.LoanOffer {
		t.Helper()
		req.TenantID, req.StartDate, req.EndDate, req.Page, req.PerPage = f.tenant, from.Format(time.RFC3339), from.Add(24*time.Hour).Format(time.RFC3339), 1, 20
		if req.Quantity == 0 {
			req.Quantity = 5
		}
		offer, err := service.Offer(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return offer
	}
	category := domain.LoanShare{Kind: domain.ShareCategory, RefID: light}
	exclude := func(kind string, id uuid.UUID) domain.LoanShare { return domain.LoanShare{Kind: kind, RefID: id, Excluded: true} }

	if got := ask(application.LoanOfferRequest{}); got.Total != 0 || len(got.Lines) != 0 {
		t.Fatalf("without a release: %+v", got)
	}
	got := ask(application.LoanOfferRequest{Shares: domain.LoanShares{category}})
	if got.Total != 2 || got.Lines[0].Kind != domain.ShopType || got.Lines[0].ID != kind || got.Lines[0].Available != 3 || !got.Lines[0].Priced || got.Lines[1].ID != f.equipment || got.Lines[1].Available != 1 {
		t.Fatalf("category with everything below it: %+v", got)
	}
	got = ask(application.LoanOfferRequest{Shares: domain.LoanShares{category, exclude(domain.ShopDevice, pieces[0])}, Search: "moving 300"})
	if got.Total != 1 || got.Lines[0].Available != 2 || got.Lines[0].Allocations[0].EquipmentID == pieces[0] {
		t.Fatalf("excluded piece: %+v", got)
	}
	if got = ask(application.LoanOfferRequest{Shares: domain.LoanShares{category, exclude(domain.ShareCategory, moving)}}); got.Total != 1 || got.Lines[0].ID != f.equipment {
		t.Fatalf("excluded category: %+v", got)
	}
	single := domain.LoanShare{Kind: domain.ShopDevice, RefID: pieces[1]}
	if got = ask(application.LoanOfferRequest{Shares: domain.LoanShares{single}}); got.Total != 1 || got.Lines[0].Kind != domain.ShopDevice || got.Lines[0].Available != 1 {
		t.Fatalf("a single device: %+v", got)
	}
	bundle := domain.LoanShare{Kind: domain.ShopSet, RefID: set}
	if got = ask(application.LoanOfferRequest{Shares: domain.LoanShares{bundle, exclude(domain.ShopDevice, pieces[0]), exclude(domain.ShopDevice, pieces[1])}}); got.Total != 1 || got.Lines[0].Available != 0 {
		t.Fatalf("excluded pieces in a set: %+v", got)
	}
	// Accessories go along with a device, consumables stay at home.
	cable, gaffer := uuid.New(), uuid.New()
	exec(`INSERT INTO equipment(id,tenant_id,name,kind,status,condition,quantity_total,quantity_available,is_active) VALUES($1,$3,'Kabel','device','available','operational',10,10,true),($2,$3,'Gaffer','consumable','available','operational',10,10,true)`, cable, gaffer, f.tenant)
	exec(`INSERT INTO equipment_accessories(tenant_id,equipment_id,accessory_id,quantity,required) VALUES($1,$2,$3,2,true),($1,$2,$4,1,true)`, f.tenant, f.equipment, cable, gaffer)
	if got = ask(application.LoanOfferRequest{Shares: domain.LoanShares{{Kind: domain.ShopDevice, RefID: f.equipment}}, Quantity: 1}); got.Total != 1 || len(got.Lines[0].Included) != 1 || got.Lines[0].Included[0].Quantity != 2 || len(got.Lines[0].Allocations) != 2 {
		t.Fatalf("accessories without consumables: %+v", got)
	}
	// Asking for something that is not released is answered like something unknown.
	lines := []application.ShopLineRequest{{ShopRef: domain.ShopRef{Kind: domain.ShopType, ID: kind}, Quantity: 2}, {ShopRef: domain.ShopRef{Kind: domain.ShopDevice, ID: f.equipment}, Quantity: 1}}
	got = ask(application.LoanOfferRequest{Shares: domain.LoanShares{{Kind: domain.ShopType, RefID: kind}}, Lines: lines})
	if !got.Lines[0].Found || len(got.Lines[0].Allocations) != 2 || got.Lines[1].Found || got.Lines[1].Name != "" || got.Lines[1].Available != 0 {
		t.Fatalf("exact lines: %+v", got)
	}
}

func TestLentReportsWhatThePartnerHas(t *testing.T) {
	f := rentalTest(t, 3)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET barcode='EQP-7',rfid_tag='AB12',serial_number='S1' WHERE id=$1`, f.equipment); err != nil {
		t.Fatal(err)
	}
	repo := NewLoanRepo(f.pool)
	lent := func() []domain.LentDevice {
		t.Helper()
		devices, err := repo.Lent(ctx, f.tenant, f.project)
		if err != nil {
			t.Fatal(err)
		}
		return devices
	}
	if len(lent()) != 0 {
		t.Fatal("empty project")
	}
	f.must(t, f.command(rental.Allocate, 3))
	f.must(t, f.command(rental.Checkout, 2))
	back := f.command(rental.Checkin, 1)
	back.Disposition = rental.Damaged
	f.must(t, back)
	got := lent()
	if len(got) != 1 || got[0].Quantity != 3 || got[0].CheckedOut != 2 || got[0].Returned != 1 || got[0].Damaged != 1 || got[0].Barcode != "EQP-7" || got[0].RFIDTag != "AB12" {
		t.Fatalf("%+v", got)
	}
	if other, err := repo.Lent(ctx, uuid.New(), f.project); err != nil || len(other) != 0 {
		t.Fatalf("foreign company: %+v %v", other, err)
	}
}
