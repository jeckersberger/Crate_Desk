package domain

import "math"

// Pricing is what the customer pays for a tour: kilometres times rate. The own
// costs of the tour (TransportCost) are separate and never billed.
type Pricing struct {
	DistanceKm   *float64 `json:"distance_km"` // one way, one decimal place
	RoundTrip    bool     `json:"round_trip"`
	RouteMinutes *int     `json:"route_minutes"` // one way, as planned
	KmRateCents  *int     `json:"km_rate_cents"`
	Billable     bool     `json:"billable"`

	// Read-only results of DerivePrice; nil means there is nothing to bill.
	BilledKm    *float64 `json:"billed_km"`
	ChargeCents *int64   `json:"charge_cents"`
}

// Normalize rounds the distance to the stored precision and checks all values.
func (p *Pricing) Normalize() error {
	if p.DistanceKm != nil {
		if km := *p.DistanceKm; math.IsNaN(km) || km < 0 || km > 20000 {
			return ErrInvalidDistance
		}
		rounded := math.Round(*p.DistanceKm*10) / 10
		p.DistanceKm = &rounded
	}
	if !within(p.KmRateCents, 100000) || !within(p.RouteMinutes, 100000) {
		return ErrInvalidDistance
	}
	return nil
}

// DerivePrice calculates in tenths of a kilometre, so no cent is lost.
func (o *TransportOrder) DerivePrice() {
	o.BilledKm, o.ChargeCents = nil, nil
	if !o.Billable || o.Status == StatusCancelled || o.DistanceKm == nil || o.KmRateCents == nil {
		return
	}
	tenths := int64(math.Round(*o.DistanceKm * 10))
	if o.RoundTrip {
		tenths *= 2
	}
	if tenths == 0 || *o.KmRateCents == 0 {
		return
	}
	km, charge := float64(tenths)/10, (tenths*int64(*o.KmRateCents)+5)/10
	o.BilledKm, o.ChargeCents = &km, &charge
}
