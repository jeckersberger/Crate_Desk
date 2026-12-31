package rental

import (
	"net/http"
	"time"
	_ "time/tzdata" // Europe/Berlin without system data

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Berlin is the zone in which whole days begin and end. Every period is half
// open, [from, until), and a whole day ends at the next local midnight, so days
// with a clock change have 23 or 25 hours.
var Berlin = mustZone("Europe/Berlin")

const calendarDay = "2006-01-02"

// How rental days are counted for the price.
const (
	BillingCalendar = "calendar" // every calendar day that is touched
	BillingHours24  = "hours24"  // every started 24 hours
)

func mustZone(name string) *time.Location {
	zone, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return zone
}

// DayStart is the first moment of a calendar date; only year, month and day count.
func DayStart(date time.Time) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, Berlin)
}

// DayEnd is the exclusive end of a calendar date.
func DayEnd(date time.Time) time.Time {
	return time.Date(date.Year(), date.Month(), date.Day()+1, 0, 0, 0, 0, Berlin)
}

// Day is the calendar date of a moment, as UTC midnight like a DATE column.
func Day(at time.Time) time.Time {
	local := at.In(Berlin)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

// LastDay is the last calendar date touched by a period with this exclusive end.
func LastDay(until time.Time) time.Time { return Day(until.Add(-time.Nanosecond)) }

// Midnight reports whether a moment is the start of a calendar day.
func Midnight(at time.Time) bool { return DayStart(at.In(Berlin)).Equal(at) }

// AfterBuffer is when material is free again. Full days of a buffer are calendar
// days, so a day of preparation always ends at the same time of day.
func AfterBuffer(at time.Time, buffer time.Duration) time.Time {
	days := int(buffer / (24 * time.Hour))
	return at.In(Berlin).AddDate(0, 0, days).Add(buffer % (24 * time.Hour)).UTC()
}

// ParseBounds reads a period whose bounds are calendar dates (the last one is
// included) or exact times in RFC 3339 (the end is excluded).
func ParseBounds(from, until string) (time.Time, time.Time, error) {
	start, ok := parseBound(from, DayStart)
	if !ok {
		return time.Time{}, time.Time{}, badPeriod("Bitte einen gültigen Beginn angeben: Datum (JJJJ-MM-TT) oder Zeitpunkt mit Zeitzone.")
	}
	end, ok := parseBound(until, DayEnd)
	if !ok || !end.After(start) {
		return time.Time{}, time.Time{}, badPeriod("Bitte ein gültiges Ende angeben: Datum (JJJJ-MM-TT) oder Zeitpunkt mit Zeitzone, nach dem Beginn.")
	}
	return start.UTC(), end.UTC(), nil
}

func parseBound(value string, wholeDay func(time.Time) time.Time) (time.Time, bool) {
	if len(value) == len(calendarDay) {
		date, err := time.Parse(calendarDay, value)
		return wholeDay(date), err == nil && date.Year() >= 1
	}
	at, err := ParseMoment(value)
	return at, err == nil
}

// ParseMoment reads an exact time to the minute. Seconds would never show in
// the interface and would make two seemingly equal times differ.
func ParseMoment(value string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, value)
	if err != nil || at.Year() < 1 || at.Year() > 9998 {
		return time.Time{}, badPeriod("Bitte einen gültigen Zeitpunkt mit Zeitzone angeben.")
	}
	return at.Truncate(time.Minute).UTC(), nil
}

// BillingDays counts the rental days of a period. Started 24 hours follow the
// clock on the wall: Saturday 12:00 to Sunday 12:00 stays one day when the
// clocks change in between.
func BillingDays(from, until time.Time, mode string) int {
	if !until.After(from) {
		return 0
	}
	if mode == BillingHours24 {
		wall := wallClock(until).Sub(wallClock(from))
		return max(1, int((wall+24*time.Hour-1)/(24*time.Hour)))
	}
	return int(LastDay(until).Sub(Day(from))/(24*time.Hour)) + 1
}

func wallClock(at time.Time) time.Time {
	local := at.In(Berlin)
	return time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
}

// FormatPeriod writes a period the way people read it: whole days without a
// time, everything else with it.
func FormatPeriod(from, until time.Time) string {
	start, end := FormatStart(from), FormatEnd(until)
	if start == end {
		return start
	}
	return start + " bis " + end
}

func FormatStart(from time.Time) string {
	if Midnight(from) {
		return from.In(Berlin).Format("02.01.2006")
	}
	return FormatMoment(from)
}

func FormatEnd(until time.Time) string {
	if Midnight(until) {
		return LastDay(until).Format("02.01.2006")
	}
	return FormatMoment(until)
}

func FormatMoment(at time.Time) string { return at.In(Berlin).Format("02.01.2006, 15:04 Uhr") }

func badPeriod(message string) error {
	return apperrors.New("BAD_REQUEST", message, http.StatusBadRequest)
}
