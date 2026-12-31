package application

import (
	"fmt"
	"time"
	_ "time/tzdata" // Zeitzonen auch ohne Systemdatenbank
)

// Calendar liefert den aktuellen Zeitpunkt am Betriebsort. Fälligkeiten sind
// Kalendertage; ohne feste Zeitzone würden sie nachts um einen Tag verrutschen.
type Calendar struct {
	location *time.Location
	now      func() time.Time
}

func NewCalendar(zone string) (Calendar, error) {
	location, err := time.LoadLocation(zone)
	if err != nil {
		return Calendar{}, fmt.Errorf("calendar: %w", err)
	}
	return Calendar{location: location, now: time.Now}, nil
}

// Now ist der aktuelle Zeitpunkt in der Zeitzone des Betriebs.
func (c Calendar) Now() time.Time { return c.now().In(c.location) }

// Today ist der heutige Kalendertag als JJJJ-MM-TT.
func (c Calendar) Today() string { return c.Now().Format("2006-01-02") }
