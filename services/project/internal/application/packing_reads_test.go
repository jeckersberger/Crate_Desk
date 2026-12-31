package application

import (
	"testing"

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

func TestPackingItemOfAConsumableIsSettledAfterIssue(t *testing.T) {
	line := rental.PackingLine{Status: "active", QuantityPacked: 10, Allocation: rental.Allocation{Quantity: 10, CheckedOut: 10, Returned: 10, Consumed: 7}}
	if item := packingItem(line); item.Status != "returned" || item.QuantityConsumed != 7 || item.Outstanding != 0 {
		t.Fatalf("%+v", item)
	}
	line.Allocation = rental.Allocation{Quantity: 10, CheckedOut: 4, Returned: 4, Consumed: 4}
	if item := packingItem(line); item.Status != "loaded" || item.QuantityConsumed != 4 {
		t.Fatalf("%+v", item)
	}
}
