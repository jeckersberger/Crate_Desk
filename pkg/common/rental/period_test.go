package rental

import (
	"testing"
	"time"
)

func moment(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestParseBoundsWholeDaysFollowBerlin(t *testing.T) {
	for _, test := range []struct{ name, from, until, start, end string }{
		{"summer day", "2026-07-01", "2026-07-01", "2026-06-30T22:00:00Z", "2026-07-01T22:00:00Z"},
		{"clocks go forward: 23 hours", "2026-03-29", "2026-03-29", "2026-03-28T23:00:00Z", "2026-03-29T22:00:00Z"},
		{"clocks go back: 25 hours", "2026-10-25", "2026-10-25", "2026-10-24T22:00:00Z", "2026-10-25T23:00:00Z"},
		{"exact times", "2026-07-01T08:00:00+02:00", "2026-07-01T12:30:00+02:00", "2026-07-01T06:00:00Z", "2026-07-01T10:30:00Z"},
		{"day and time mixed", "2026-07-01", "2026-07-02T12:00:00+02:00", "2026-06-30T22:00:00Z", "2026-07-02T10:00:00Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			from, until, err := ParseBounds(test.from, test.until)
			if err != nil || !from.Equal(moment(t, test.start)) || !until.Equal(moment(t, test.end)) {
				t.Fatalf("got %v to %v (%v)", from, until, err)
			}
		})
	}
	for _, bad := range [][2]string{{"", "2026-07-01"}, {"2026-07-02", "2026-07-01"}, {"2026-07-01T12:00:00", "2026-07-02"}, {"2026-07-01T12:00:00Z", "2026-07-01T12:00:00Z"}, {"2026-02-30", "2026-03-01"}, {"01.07.2026", "2026-07-02"}} {
		if _, _, err := ParseBounds(bad[0], bad[1]); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

func TestBillingDays(t *testing.T) {
	for _, test := range []struct {
		name, from, until string
		calendar, hours24 int
	}{
		{"whole day", "2026-07-01", "2026-07-01", 1, 1},
		{"three whole days", "2026-07-01", "2026-07-03", 3, 3},
		{"noon to noon", "2026-07-01T12:00:00+02:00", "2026-07-02T12:00:00+02:00", 2, 1},
		{"one minute over", "2026-07-01T12:00:00+02:00", "2026-07-02T12:01:00+02:00", 2, 2},
		{"a few hours", "2026-07-01T08:00:00+02:00", "2026-07-01T10:00:00+02:00", 1, 1},
		{"ends at midnight", "2026-07-01T12:00:00+02:00", "2026-07-02T00:00:00+02:00", 1, 1},
		{"clocks forward", "2026-03-28T12:00:00+01:00", "2026-03-29T12:00:00+02:00", 2, 1},
		{"clocks back", "2026-10-24T12:00:00+02:00", "2026-10-25T12:00:00+01:00", 2, 1},
		{"whole days over the change", "2026-10-24", "2026-10-26", 3, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			from, until, err := ParseBounds(test.from, test.until)
			if err != nil {
				t.Fatal(err)
			}
			if days := BillingDays(from, until, BillingCalendar); days != test.calendar {
				t.Errorf("calendar days: %d", days)
			}
			if days := BillingDays(from, until, BillingHours24); days != test.hours24 {
				t.Errorf("24 hour days: %d", days)
			}
		})
	}
}

func TestAfterBufferKeepsTheTimeOfDay(t *testing.T) {
	for _, test := range []struct {
		at, want string
		hours    int
	}{
		{"2026-07-01T12:00:00+02:00", "2026-07-01T14:00:00+02:00", 2},
		{"2026-03-28T12:00:00+01:00", "2026-03-29T12:00:00+02:00", 24},
		{"2026-10-24T18:00:00+02:00", "2026-10-26T06:00:00+01:00", 36},
	} {
		if got := AfterBuffer(moment(t, test.at), time.Duration(test.hours)*time.Hour); !got.Equal(moment(t, test.want)) {
			t.Errorf("%s + %d h = %s", test.at, test.hours, got)
		}
	}
}

func TestFormatPeriod(t *testing.T) {
	for _, test := range [][3]string{
		{"2026-07-01", "2026-07-01", "01.07.2026"},
		{"2026-07-01", "2026-07-03", "01.07.2026 bis 03.07.2026"},
		{"2026-07-01", "2026-07-03T12:00:00+02:00", "01.07.2026 bis 03.07.2026, 12:00 Uhr"},
	} {
		from, until, err := ParseBounds(test[0], test[1])
		if err != nil {
			t.Fatal(err)
		}
		if got := FormatPeriod(from, until); got != test[2] {
			t.Errorf("got %q, want %q", got, test[2])
		}
	}
}
