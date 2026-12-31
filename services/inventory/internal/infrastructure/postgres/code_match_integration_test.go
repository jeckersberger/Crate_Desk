package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestMatchCodesShowsEveryOwnDevice(t *testing.T) {
	f := rentalTest(t, 1)
	ctx, repo := context.Background(), NewEquipmentRepo(f.pool)
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment(id,tenant_id,name,sku,barcode,serial_number,status,condition,quantity_total,quantity_available,is_active,loan_id,loan_partner,loan_from,loan_until,loan_barcode) VALUES
		(gen_random_uuid(),$1,'A','ART-1','BC-A','SN-A','available','good',1,1,true,NULL,NULL,NULL,NULL,NULL),
		(gen_random_uuid(),$1,'B','ART-1','BC-B','BC-B','available','good',1,1,true,NULL,NULL,NULL,NULL,NULL),
		(gen_random_uuid(),$1,'Alt','ART-1','BC-ALT','','retired','good',1,1,false,NULL,NULL,NULL,NULL,NULL),
		(gen_random_uuid(),$1,'Fremd','',NULL,NULL,'available','good',1,1,true,gen_random_uuid(),'Partner',now(),now()+interval '1 day','BC-F')`, f.tenant); err != nil {
		t.Fatal(err)
	}
	found, err := repo.MatchCodes(ctx, f.tenant, []string{"bc-a ", "SN-A", "art-1", "BC-B", "BC-F", "BC-ALT", "", "fehlt"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range found {
		got[m.Code] += m.Name
	}
	if want := map[string]string{"bc-a ": "A", "SN-A": "A", "art-1": "AB", "BC-B": "B"}; len(got) != len(want) || got["bc-a "] != "A" || got["SN-A"] != "A" || got["art-1"] != "AB" || got["BC-B"] != "B" {
		t.Fatalf("got %v, want %v", got, want)
	}
	if foreign, err := repo.MatchCodes(ctx, uuid.New(), []string{"BC-A"}); err != nil || len(foreign) != 0 {
		t.Fatalf("other company: %v, %v", foreign, err)
	}
}
