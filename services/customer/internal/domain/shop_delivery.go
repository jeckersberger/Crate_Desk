package domain

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// How the shop prices a delivery. Whatever a rule does not cover stays on request.
const (
	DeliveryOnRequest = "request"
	DeliveryFlat      = "flat"
	DeliveryZones     = "zones"
	DeliveryDistance  = "distance"
)

const (
	maxDeliveryNet  = 10_000_000 // 100,000 euros
	maxDeliveryKm   = 2000
	maxShopZones    = 50
	maxZonePrefixes = 200
)

var (
	postcodePrefix = regexp.MustCompile(`^[0-9]{1,5}$`)
	postcode       = regexp.MustCompile(`^[0-9]{5}$`)
)

// ShopZone is one price for all postcodes that begin with one of the prefixes.
type ShopZone struct {
	Prefixes []string `json:"prefixes"`
	Net      int64    `json:"net"`
}

// ShopDeliveryPricing keeps the values of all rules, so switching loses nothing.
type ShopDeliveryPricing struct {
	Mode    string     `json:"mode"`
	FlatNet int64      `json:"flat_net"`
	Zones   []ShopZone `json:"zones"`
	// Distance: BaseNet plus PerKmNet for every kilometre one way, up to MaxKm.
	BaseNet  int64 `json:"base_net"`
	PerKmNet int64 `json:"per_km_net"`
	MaxKm    int   `json:"max_km"`
	// FreeFromNet is the value of the goods from which a priced delivery is free; 0 switches it off.
	FreeFromNet int64 `json:"free_from_net"`
}

func (p *ShopDeliveryPricing) Normalize() error {
	if p.Mode == "" {
		p.Mode = DeliveryOnRequest
	}
	for _, net := range []int64{p.FlatNet, p.BaseNet, p.PerKmNet, p.FreeFromNet} {
		if net < 0 || net > maxDeliveryNet {
			return invalid("Die Beträge für die Lieferung müssen zwischen 0 und 100.000 € liegen")
		}
	}
	if p.MaxKm < 0 || p.MaxKm > maxDeliveryKm {
		return invalid("Die höchste Entfernung muss zwischen 1 und 2.000 km liegen")
	}
	if err := p.normalizeZones(); err != nil {
		return err
	}
	switch p.Mode {
	case DeliveryOnRequest, DeliveryFlat:
	case DeliveryZones:
		if len(p.Zones) == 0 {
			return invalid("Bitte mindestens ein Liefergebiet mit Postleitzahlen anlegen")
		}
	case DeliveryDistance:
		if p.MaxKm == 0 {
			return invalid("Die höchste Entfernung muss zwischen 1 und 2.000 km liegen")
		}
		if p.BaseNet == 0 && p.PerKmNet == 0 {
			return invalid("Bitte einen Grundpreis oder einen Preis je Kilometer angeben")
		}
	default:
		return invalid("Bitte wählen, wie Lieferkosten berechnet werden")
	}
	return nil
}

func (p *ShopDeliveryPricing) normalizeZones() error {
	if len(p.Zones) > maxShopZones {
		return invalid("Höchstens 50 Liefergebiete sind möglich")
	}
	zones, seen := []ShopZone{}, map[string]bool{}
	for _, zone := range p.Zones {
		if zone.Net < 0 || zone.Net > maxDeliveryNet {
			return invalid("Die Beträge für die Lieferung müssen zwischen 0 und 100.000 € liegen")
		}
		prefixes := []string{}
		for _, prefix := range zone.Prefixes {
			if prefix = strings.TrimSpace(prefix); prefix == "" {
				continue
			}
			if !postcodePrefix.MatchString(prefix) {
				return invalid("Postleitzahlen bestehen aus 1 bis 5 Ziffern")
			}
			if seen[prefix] {
				return invalid(fmt.Sprintf("Die Postleitzahl %s steht in mehreren Liefergebieten", prefix))
			}
			seen[prefix] = true
			prefixes = append(prefixes, prefix)
		}
		if len(prefixes) == 0 {
			return invalid("Bitte zu jedem Liefergebiet mindestens eine Postleitzahl angeben")
		}
		if len(prefixes) > maxZonePrefixes {
			return invalid("Höchstens 200 Postleitzahlen je Liefergebiet sind möglich")
		}
		zones = append(zones, ShopZone{Prefixes: prefixes, Net: zone.Net})
	}
	p.Zones = zones
	return nil
}

// ShopDestination is what the price of a delivery depends on.
type ShopDestination struct {
	Zip     string `json:"zip"`
	City    string `json:"city"`
	Country string `json:"country"`
}

// Complete tidies the place and reports whether a price can be worked out. The
// rules only know German postcodes; everything else is priced by a person.
func (d *ShopDestination) Complete() bool {
	d.Zip, d.City = strings.TrimSpace(d.Zip), strings.Join(strings.Fields(d.City), " ")
	return (d.Country == "" || d.Country == "DE") && postcode.MatchString(d.Zip) && d.City != "" &&
		utf8.ValidString(d.City) && utf8.RuneCountInString(d.City) <= 100 && !strings.ContainsRune(d.City, 0)
}

// Price returns nil when the delivery is on request. km is nil unless the
// distance is known.
func (p *ShopDeliveryPricing) Price(goodsNet int64, zip string, km *int) *int64 {
	var net int64
	switch p.Mode {
	case DeliveryFlat:
		net = p.FlatNet
	case DeliveryZones:
		zone, length := -1, 0
		for i := range p.Zones {
			for _, prefix := range p.Zones[i].Prefixes {
				if len(prefix) > length && strings.HasPrefix(zip, prefix) {
					zone, length = i, len(prefix)
				}
			}
		}
		if zone < 0 {
			return nil
		}
		net = p.Zones[zone].Net
	case DeliveryDistance:
		if km == nil || *km > p.MaxKm {
			return nil
		}
		net = p.BaseNet + p.PerKmNet*int64(*km)
	default:
		return nil
	}
	if p.FreeFromNet > 0 && goodsNet >= p.FreeFromNet {
		net = 0
	}
	return &net
}
