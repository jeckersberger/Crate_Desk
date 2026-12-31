package domain

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestDeliveryPrice(t *testing.T) {
	km := func(value int) *int { return &value }
	zones := []ShopZone{{Prefixes: []string{"9"}, Net: 4000}, {Prefixes: []string{"904", " 91 ", ""}, Net: 1500}}
	for name, c := range map[string]struct {
		pricing ShopDeliveryPricing
		goods   int64
		zip     string
		km      *int
		want    int64 // -1: on request
	}{
		"auf Anfrage":            {ShopDeliveryPricing{}, 100, "90402", nil, -1},
		"pauschal":               {ShopDeliveryPricing{Mode: DeliveryFlat, FlatNet: 2500}, 100, "10115", nil, 2500},
		"pauschal kostenlos":     {ShopDeliveryPricing{Mode: DeliveryFlat}, 100, "10115", nil, 0},
		"genaueste Postleitzahl": {ShopDeliveryPricing{Mode: DeliveryZones, Zones: zones}, 100, "90402", nil, 1500},
		"grobe Postleitzahl":     {ShopDeliveryPricing{Mode: DeliveryZones, Zones: zones}, 100, "95444", nil, 4000},
		"außerhalb der Gebiete":  {ShopDeliveryPricing{Mode: DeliveryZones, Zones: zones, FreeFromNet: 1}, 100, "10115", nil, -1},
		"Entfernung":             {ShopDeliveryPricing{Mode: DeliveryDistance, BaseNet: 2000, PerKmNet: 90, MaxKm: 50}, 100, "90402", km(42), 5780},
		"zu weit":                {ShopDeliveryPricing{Mode: DeliveryDistance, BaseNet: 2000, MaxKm: 50, FreeFromNet: 1}, 100, "90402", km(51), -1},
		"Entfernung unbekannt":   {ShopDeliveryPricing{Mode: DeliveryDistance, BaseNet: 2000, MaxKm: 50}, 100, "90402", nil, -1},
		"ab Warenwert kostenlos": {ShopDeliveryPricing{Mode: DeliveryFlat, FlatNet: 2500, FreeFromNet: 50000}, 50000, "90402", nil, 0},
		"knapp unter Warenwert":  {ShopDeliveryPricing{Mode: DeliveryFlat, FlatNet: 2500, FreeFromNet: 50000}, 49999, "90402", nil, 2500},
	} {
		if err := c.pricing.Normalize(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := c.pricing.Price(c.goods, c.zip, c.km)
		if (got == nil) != (c.want < 0) || got != nil && *got != c.want {
			t.Errorf("%s: %v statt %d", name, got, c.want)
		}
	}
}

func TestDeliveryPricingRefusesNonsense(t *testing.T) {
	zone := func(prefixes ...string) []ShopZone { return []ShopZone{{Prefixes: prefixes, Net: 1}} }
	for want, p := range map[string]ShopDeliveryPricing{
		"wie Lieferkosten":        {Mode: "x"},
		"zwischen 0 und":          {Mode: DeliveryFlat, FlatNet: -1},
		"mindestens ein Liefer":   {Mode: DeliveryZones},
		"1 bis 5 Ziffern":         {Mode: DeliveryZones, Zones: zone("90-91")},
		"mindestens eine Postlei": {Mode: DeliveryZones, Zones: zone(" ")},
		"mehreren":                {Mode: DeliveryZones, Zones: append(zone("90"), zone("90")...)},
		"höchste Entfernung":      {Mode: DeliveryDistance, BaseNet: 1},
		"Grundpreis":              {Mode: DeliveryDistance, MaxKm: 10},
	} {
		settings := DefaultShopSettings(uuid.New())
		settings.DeliveryPricing = p
		if err := settings.Normalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
}

func TestDeliveryOnlyKnowsGermanPostcodes(t *testing.T) {
	for _, place := range []ShopDestination{{"1010", "Wien", "AT"}, {"90402", "Paris", "FR"}, {"904", "Nürnberg", "DE"}, {"90402", " ", "DE"}, {"9040a", "Ort", ""}} {
		if place.Complete() {
			t.Errorf("%v hat einen Preis", place)
		}
	}
	place := ShopDestination{" 90402 ", "Neustadt  an der\tAisch", "DE"}
	if !place.Complete() || place.Zip != "90402" || place.City != "Neustadt an der Aisch" {
		t.Errorf("%+v", place)
	}
}
