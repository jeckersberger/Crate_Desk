package domain

import "testing"

func TestHeldQuantity(t *testing.T) {
	repair := func(q int) EquipmentHold { return EquipmentHold{Source: HoldRepair, Quantity: q} }
	echeck := func(q int) EquipmentHold { return EquipmentHold{Source: HoldECheck, Quantity: q} }
	for name, c := range map[string]struct {
		holds          []EquipmentHold
		total, blocked int64
		want           int64
	}{
		"none":                                {nil, 10, 2, 0},
		"repair covers blocked units":         {[]EquipmentHold{repair(2)}, 10, 2, 0},
		"repair exceeds blocked units":        {[]EquipmentHold{repair(2), repair(1)}, 10, 2, 1},
		"failed test counts on top":           {[]EquipmentHold{echeck(1)}, 10, 2, 1},
		"both sources":                        {[]EquipmentHold{repair(3), echeck(1)}, 10, 2, 2},
		"never more than the remaining stock": {[]EquipmentHold{echeck(9), echeck(9)}, 10, 2, 8},
		"single unit held twice":              {[]EquipmentHold{echeck(1), repair(1)}, 1, 0, 1},
		"single damaged unit":                 {[]EquipmentHold{echeck(1)}, 1, 1, 0},
	} {
		if got := HeldQuantity(c.holds, c.total, c.blocked); got != c.want {
			t.Errorf("%s: got %d, want %d", name, got, c.want)
		}
	}
}

func TestHoldRequestValidation(t *testing.T) {
	zero, one := 0, 1
	for _, r := range []HoldRequest{{}, {Source: "other"}, {Source: HoldECheck, Quantity: &zero}} {
		if r.Valid() {
			t.Errorf("accepted %+v", r)
		}
	}
	for _, r := range []HoldRequest{{Source: HoldECheck}, {Source: HoldRepair, Quantity: &one, Reason: "Lüfter"}} {
		if !r.Valid() {
			t.Errorf("rejected %+v", r)
		}
	}
	if (EquipmentHold{Source: HoldECheck}).Label() != "E-Check nicht bestanden" {
		t.Error("missing label")
	}
}
