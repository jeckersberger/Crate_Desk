package application

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func TestRentalDaysFollowTheCompanySetting(t *testing.T) {
	rules, devices, id, tenant := newMockPriceRuleRepo(), newMockEquipmentRepo(), uuid.New(), uuid.New()
	devices.equipment[id] = &domain.Equipment{ID: id, Name: "Box", RentalPriceDay: 1000}
	service := newTestPricingService(rules, devices)
	for _, tt := range []struct {
		mode, start, end string
		days             int
		counted          string
	}{
		{rental.BillingCalendar, "2026-08-01", "2026-08-03", 3, ""},
		{rental.BillingCalendar, "2026-08-01T18:00:00+02:00", "2026-08-02T10:00:00+02:00", 2, "2 Miettage, gezählt je Kalendertag: 01.08.2026, 18:00 Uhr bis 02.08.2026, 10:00 Uhr"},
		{rental.BillingHours24, "2026-08-01T18:00:00+02:00", "2026-08-02T10:00:00+02:00", 1, "1 Miettag, gezählt je angefangene 24 Stunden"},
		{rental.BillingHours24, "2026-08-01T18:00:00+02:00", "2026-08-02T18:01:00+02:00", 2, "2 Miettage"},
		{rental.BillingHours24, "2026-08-01", "2026-08-03", 3, "3 Miettage"},
		// Clocks go forward: noon to noon stays one day although it is 23 hours.
		{rental.BillingHours24, "2026-03-28T12:00:00+01:00", "2026-03-29T12:00:00+02:00", 1, "1 Miettag"},
		{rental.BillingHours24, "2026-10-24T12:00:00+02:00", "2026-10-25T12:00:00+01:00", 1, "1 Miettag"},
	} {
		if err := service.SaveBillingDay(context.Background(), tenant, uuid.New(), tt.mode); err != nil {
			t.Fatal(err)
		}
		result, err := service.CalculateBatch(context.Background(), tenant, "", PriceBatchRequest{Lines: []PriceLineRequest{{EquipmentID: &id, Quantity: 1, StartDate: tt.start, EndDate: tt.end}}})
		if err != nil {
			t.Fatal(tt, err)
		}
		line := result.Lines[0]
		if !line.Priced || line.Price == nil || line.Price.Days != tt.days {
			t.Errorf("%+v: %+v", tt, line)
			continue
		}
		if text := strings.Join(line.Price.Explanation, "\n"); tt.counted == "" && strings.Contains(text, "gezählt") || !strings.Contains(text, tt.counted) {
			t.Errorf("%+v: %s", tt, text)
		}
	}
	if service.SaveBillingDay(context.Background(), tenant, uuid.New(), "hours") == nil {
		t.Error("unknown setting accepted")
	}
}
