package postgres

import (
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"sort"
	"time"
)

type stockCommitment struct {
	allocation rental.Allocation
	quantity   int64
	start, end *time.Time
	overdue    bool
}

func effectiveCommitment(a rental.Allocation, now time.Time) stockCommitment {
	c := stockCommitment{allocation: a, quantity: int64(a.Quantity) - int64(a.Returned) - int64(a.ReturnedDamaged), start: a.StartsAt, end: a.EndsAt}
	if a.Status == "released" {
		c.quantity = 0
	}
	if a.Outstanding > 0 {
		if c.start != nil && c.start.After(now) {
			c.start = &now
		}
		if c.end != nil && !c.end.After(now) {
			c.end = nil
			c.overdue = true
		}
	}
	if c.start != nil {
		v := c.start.UTC()
		c.start = &v
	}
	if c.end != nil {
		v := c.end.UTC()
		c.end = &v
	}
	return c
}
func commitmentOverlaps(c stockCommitment, from, to *time.Time) bool {
	return c.quantity > 0 && !(c.end != nil && from != nil && !c.end.After(*from)) && !(c.start != nil && to != nil && !c.start.Before(*to))
}

type commitmentEdge struct {
	at    time.Time
	delta int64
}

func commitmentEdges(commitments []stockCommitment, from, to *time.Time) (int64, []commitmentEdge) {
	var base int64
	edges := []commitmentEdge{}
	for _, c := range commitments {
		if !commitmentOverlaps(c, from, to) {
			continue
		}
		if c.start == nil || (from != nil && !c.start.After(*from)) {
			base += c.quantity
		} else {
			edges = append(edges, commitmentEdge{*c.start, c.quantity})
		}
		if c.end != nil && (to == nil || c.end.Before(*to)) {
			edges = append(edges, commitmentEdge{*c.end, -c.quantity})
		}
	}
	sort.Slice(edges, func(i, j int) bool { return edges[i].at.Before(edges[j].at) })
	return base, edges
}
func commitmentPeak(commitments []stockCommitment, from, to *time.Time) int64 {
	current, edges := commitmentEdges(commitments, from, to)
	peak := current
	for i := 0; i < len(edges); {
		at := edges[i].at
		for i < len(edges) && edges[i].at.Equal(at) {
			current += edges[i].delta
			i++
		}
		if current > peak {
			peak = current
		}
	}
	return peak
}
func availabilityIntervals(commitments []stockCommitment, from, to time.Time, capacity int64) []domain.AvailabilityInterval {
	current, edges := commitmentEdges(commitments, &from, &to)
	result := []domain.AvailabilityInterval{}
	cursor := from
	appendInterval := func(end time.Time) {
		if end.After(cursor) {
			available := capacity - current
			if available < 0 {
				available = 0
			}
			result = append(result, domain.AvailabilityInterval{From: cursor, To: end, Reserved: current, Available: available})
			cursor = end
		}
	}
	for i := 0; i < len(edges); {
		at := edges[i].at
		appendInterval(at)
		for i < len(edges) && edges[i].at.Equal(at) {
			current += edges[i].delta
			i++
		}
	}
	appendInterval(to)
	return result
}
