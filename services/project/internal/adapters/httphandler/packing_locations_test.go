package httphandler_test

import (
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"testing"
)

func TestPackingMovementForwardsLocationsAndFrozenReplay(t *testing.T) {
	h, pl, a := packingFixture(t)
	base := "/" + pl.ID.String()
	item := packingACK(t, packingRequest(t, h, "POST", base+"/items", map[string]any{"allocation_id": a.ID}, uuid.New(), 201))
	path := base + "/items/" + item.ID.String()
	packingRequest(t, h, "PATCH", path+"/packed", map[string]any{"quantity_packed": 3, "expected_revision": 1}, uuid.New(), 200)
	h.rentalCore.requireMovementSource = true
	packingRequest(t, h, "POST", path+"/movements", map[string]any{"action": "checkout", "quantity": 1}, uuid.New(), 409)
	source, destination := uuid.New(), uuid.New()
	operation := uuid.New()
	body := map[string]any{"action": "checkout", "quantity": 1, "location_id": source}
	// Remote acceptance survives a failed local save; retry forwards the frozen
	// selectors and recovers the original physical proof without another move.
	h.packlistRepo.saveErr = apperrors.New("FAIL", "save unavailable", 503)
	packingRequest(t, h, "POST", path+"/movements", body, operation, 503)
	h.packlistRepo.saveErr = nil
	first := packingRequest(t, h, "POST", path+"/movements", body, operation, 200)
	var ack struct {
		Data application.PackingMovementResult `json:"data"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Data.FromLocationID == nil || *ack.Data.FromLocationID != source || ack.Data.ToLocationID != nil || ack.Data.StockRevision != 1 {
		t.Fatalf("accepted source proof missing %+v", ack.Data)
	}
	before := len(h.rentalCore.commands)
	changed := map[string]any{"action": "checkout", "quantity": 1, "location_id": destination}
	packingRequest(t, h, "POST", path+"/movements", changed, operation, 409)
	if len(h.rentalCore.commands) != before {
		t.Fatal("changed selector reached authority")
	}
	back := map[string]any{"action": "checkin", "quantity": 1, "disposition": "damaged", "location_id": destination}
	returned := packingRequest(t, h, "POST", path+"/movements", back, uuid.New(), 200)
	if err := json.Unmarshal(returned.Body.Bytes(), &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Data.ToLocationID == nil || *ack.Data.ToLocationID != destination || ack.Data.FromLocationID != nil || ack.Data.StockRevision != 2 {
		t.Fatal("checkin destination proof missing")
	}
	replay := packingRequest(t, h, "POST", path+"/movements", body, operation, 200)
	if err := json.Unmarshal(replay.Body.Bytes(), &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Data.StockRevision != 1 || ack.Data.FromLocationID == nil || *ack.Data.FromLocationID != source {
		t.Fatal("replay fabricated proof from current state")
	}
	unassigned := uuid.New()
	packingRequest(t, h, "POST", path+"/movements", map[string]any{"action": "checkout", "quantity": 1, "source_unassigned": true}, unassigned, 200)
	command := h.rentalCore.commands[len(h.rentalCore.commands)-1]
	if !command.SourceUnassigned || command.LocationID != nil {
		t.Fatal("unassigned source not forwarded")
	}
	packingRequest(t, h, "POST", path+"/movements", map[string]any{"action": "checkout", "quantity": 1}, unassigned, 409)
	if h.rentalCore.packingLines[item.ID].Allocation.CheckedOut != 2 {
		t.Fatal("replay moved stock twice")
	}
	stored := h.packlistRepo.operations[h.tenantID.String()+operation.String()]
	if stored.Movement.LocationID == nil || *stored.Movement.LocationID != source {
		t.Fatal("source not frozen in journal")
	}
}

func TestPackingMovementRejectsInvalidSelectorsBeforeJournal(t *testing.T) {
	h, pl, _ := packingFixture(t)
	path := "/" + pl.ID.String() + "/items/" + uuid.NewString() + "/movements"
	for _, body := range []map[string]any{
		{"action": rental.Checkout, "quantity": 1, "location_id": "not-uuid"},
		{"action": rental.Checkout, "quantity": 1, "location_id": uuid.Nil},
		{"action": rental.Checkout, "quantity": 1, "location_id": uuid.New(), "source_unassigned": true},
		{"action": rental.Checkin, "quantity": 1, "source_unassigned": true},
		{"action": rental.Checkout, "quantity": 1, "source_unassigned": "true"},
		{"action": rental.Checkout, "quantity": 2147483648},
	} {
		packingRequest(t, h, "POST", path, body, uuid.New(), 400)
	}
	if len(h.packlistRepo.operations) != 0 || len(h.rentalCore.commands) != 0 {
		t.Fatal("invalid selector created durable pending command")
	}
}
