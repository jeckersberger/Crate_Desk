package domain

import (
	"cmp"
	"slices"
	"time"

	"github.com/google/uuid"
)

// TimeTotal ist eine Teilsumme; ID ist bei Person und Projekt gesetzt.
type TimeTotal struct {
	ID      *uuid.UUID `json:"id"`
	Name    string     `json:"name"`
	Minutes int        `json:"minutes"`
	Entries int        `json:"entries"`
}

// TimeSummary summiert abgeschlossene Arbeitszeiten ohne Pausen.
// Laufende Einträge werden nur gezählt, stornierte gar nicht berücksichtigt.
type TimeSummary struct {
	Minutes      int          `json:"minutes"`
	BreakMinutes int          `json:"break_minutes"`
	Entries      int          `json:"entries"`
	Running      int          `json:"running"`
	ByMember     []*TimeTotal `json:"by_member"`
	ByProject    []*TimeTotal `json:"by_project"`
	ByActivity   []*TimeTotal `json:"by_activity"`
	ByDay        []*TimeTotal `json:"by_day"`
}

type totals struct {
	index map[string]*TimeTotal
	list  []*TimeTotal
}

func (t *totals) add(id *uuid.UUID, name string, minutes int) {
	key := name
	if id != nil {
		key = id.String()
	}
	total := t.index[key]
	if total == nil {
		if t.index == nil {
			t.index = map[string]*TimeTotal{}
		}
		total = &TimeTotal{ID: id, Name: name}
		t.index[key], t.list = total, append(t.list, total)
	}
	total.Minutes += minutes
	total.Entries++
}

func (t *totals) sorted(order func(a, b *TimeTotal) int) []*TimeTotal {
	if t.list == nil {
		return []*TimeTotal{}
	}
	slices.SortStableFunc(t.list, order)
	return t.list
}

// SummarizeTimes bildet die Summen; zone bestimmt den Kalendertag des Beginns.
func SummarizeTimes(entries []*TimeEntry, zone *time.Location) *TimeSummary {
	summary := &TimeSummary{}
	var members, projects, activities, days totals
	for _, e := range entries {
		if e.Status == TimeEntryStatusActive {
			summary.Running++
		}
		if e.Status != TimeEntryStatusCompleted || e.DurationMinutes == nil {
			continue
		}
		minutes, member := *e.DurationMinutes, e.CrewMemberID
		summary.Minutes += minutes
		summary.BreakMinutes += e.BreakMinutes
		summary.Entries++
		members.add(&member, e.CrewMemberName, minutes)
		projects.add(e.ProjectID, "", minutes)
		activities.add(nil, e.Activity, minutes)
		days.add(nil, e.CheckInTime.In(zone).Format(dayFormat), minutes)
	}
	byMinutes := func(a, b *TimeTotal) int { return cmp.Compare(b.Minutes, a.Minutes) }
	byName := func(a, b *TimeTotal) int { return cmp.Compare(a.Name, b.Name) }
	summary.ByMember, summary.ByProject = members.sorted(byMinutes), projects.sorted(byMinutes)
	summary.ByActivity, summary.ByDay = activities.sorted(byMinutes), days.sorted(byName)
	return summary
}
