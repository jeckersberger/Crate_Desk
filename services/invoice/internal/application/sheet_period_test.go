package application

import (
	"testing"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

func TestRentalPeriodShowsTimesWhereKnown(t *testing.T) {
	for _, tt := range [][3]string{
		{"2026-05-01", "2026-05-03", "01.05.2026 bis 03.05.2026"},
		{"2026-05-01", "2026-05-01", "01.05.2026"},
		{"2026-05-01", "2026-05-03T12:30", "01.05.2026 bis 03.05.2026, 12:30 Uhr"},
		{"2026-05-01T08:00", "2026-05-01T18:00", "01.05.2026, 08:00 Uhr bis 01.05.2026, 18:00 Uhr"},
		{"", "", ""},
	} {
		view := overview{}
		view.period(wording{}, domain.LayoutContext{RentalStart: tt[0], RentalEnd: tt[1]})
		if got := view.facts(wording{})[0][1]; got != tt[2] {
			t.Errorf("%v: %q", tt, got)
		}
	}
}
