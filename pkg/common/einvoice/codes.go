package einvoice

import (
	"regexp"
	"strings"
	"sync"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// addressSchemes sind die Kennungen elektronischer Adressen aus der EAS-Codeliste,
// Stand KoSIT-Prüfkonfiguration 2026-08-31.
const addressSchemes = " 0002 0007 0009 0037 0060 0088 0096 0097 0106 0130 0135 0142 0147 0151 0154 0158 0170 0177 0183 0184 0188 0190 0191 0192 0193 0194 0195 0196 0198 0199 0200 0201 0202 0203 0204 0205 0208 0209 0210 0211 0212 0213 0215 0216 0217 0218 0219 0220 0221 0225 0230 0235 0240 0242 0244 0245 0246 0248 9910 9913 9914 9915 9918 9919 9920 9922 9923 9924 9925 9926 9927 9928 9929 9930 9931 9932 9933 9934 9935 9936 9937 9938 9939 9940 9941 9942 9943 9944 9945 9946 9947 9948 9949 9950 9951 9952 9953 9957 9959 AN AQ AS AU EM "

// Häufige Kennungen elektronischer Adressen.
const (
	SchemeEmail     = "EM"
	SchemeLeitwegID = "0204"
)

// KnownAddressScheme prüft eine EAS-Kennung.
func KnownAddressScheme(code string) bool {
	return code != "" && !strings.Contains(code, " ") && strings.Contains(addressSchemes, " "+code+" ")
}

// unitCodes ordnet deutsche und englische Einheiten den Codes aus UN/ECE Rec. 20 und 21 zu.
var unitCodes = map[string]string{
	"stück": "H87", "stk": "H87", "st": "H87", "stck": "H87", "pauschal": "LS", "pauschale": "LS", "psch": "LS",
	"tag": "DAY", "tage": "DAY", "stunde": "HUR", "stunden": "HUR", "std": "HUR", "h": "HUR", "minute": "MIN", "minuten": "MIN", "min": "MIN",
	"woche": "WEE", "wochen": "WEE", "monat": "MON", "monate": "MON", "jahr": "ANN", "jahre": "ANN",
	"km": "KMT", "kilometer": "KMT", "m": "MTR", "meter": "MTR", "lfm": "MTR", "m²": "MTK", "qm": "MTK", "quadratmeter": "MTK", "m³": "MTQ", "kubikmeter": "MTQ",
	"kg": "KGM", "kilogramm": "KGM", "t": "TNE", "tonne": "TNE", "tonnen": "TNE", "l": "LTR", "liter": "LTR", "kwh": "KWH",
	"set": "SET", "sets": "SET", "satz": "SET", "paar": "PR", "person": "IE", "personen": "IE",
	"paket": "XPK", "pakete": "XPK", "karton": "XCT", "kartons": "XCT", "kiste": "XCS", "kisten": "XCS", "rolle": "XRO", "rollen": "XRO", "palette": "XPX", "paletten": "XPX",
	"einheit": "C62", "einheiten": "C62",
	// Einheiten englischer Belege.
	"pc": "H87", "pcs": "H87", "piece": "H87", "pieces": "H87", "lump sum": "LS", "flat rate": "LS",
	"day": "DAY", "days": "DAY", "hour": "HUR", "hours": "HUR", "hr": "HUR", "hrs": "HUR", "minutes": "MIN",
	"week": "WEE", "weeks": "WEE", "month": "MON", "months": "MON", "year": "ANN", "years": "ANN",
	"kilometre": "KMT", "kilometres": "KMT", "metre": "MTR", "metres": "MTR", "meters": "MTR", "sqm": "MTK", "cbm": "MTQ",
	"kilogram": "KGM", "kilograms": "KGM", "tonnes": "TNE", "litre": "LTR", "litres": "LTR", "liters": "LTR",
	"pair": "PR", "pairs": "PR", "persons": "IE", "people": "IE", "package": "XPK", "packages": "XPK", "carton": "XCT", "cartons": "XCT", "case": "XCS", "cases": "XCS",
	"roll": "XRO", "rolls": "XRO", "pallet": "XPX", "pallets": "XPX", "unit": "C62", "units": "C62",
}

var unitNames = map[string]string{
	"H87": "Stück", "C62": "Einheit", "LS": "pauschal", "DAY": "Tag", "HUR": "Stunde", "MIN": "Minute", "WEE": "Woche", "MON": "Monat", "ANN": "Jahr",
	"KMT": "km", "MTR": "m", "MTK": "m²", "MTQ": "m³", "KGM": "kg", "TNE": "t", "LTR": "l", "KWH": "kWh", "SET": "Set", "PR": "Paar", "IE": "Person",
	"XPK": "Paket", "XCT": "Karton", "XCS": "Kiste", "XRO": "Rolle", "XPX": "Palette",
}

// UnitCode liefert den Code zu einer Einheit; false, wenn keiner bekannt ist.
func UnitCode(unit string) (string, bool) {
	code, ok := unitCodes[strings.ToLower(strings.TrimSuffix(strings.TrimSpace(unit), "."))]
	return code, ok
}

// UnitName übersetzt einen Code zurück; unbekannte Codes bleiben stehen.
func UnitName(code string) string {
	if name, ok := unitNames[code]; ok {
		return name
	}
	return code
}

var countryNames = sync.OnceValue(func() map[string]string {
	names := map[string]string{"UK": "GB", "EL": "GR"}
	for first := 'A'; first <= 'Z'; first++ {
		for second := 'A'; second <= 'Z'; second++ {
			code := string(first) + string(second)
			if !isCountry(code) {
				continue
			}
			region := language.MustParseRegion(code)
			for _, namer := range []display.Namer{display.German.Regions(), display.English.Regions()} {
				if name := namer.Name(region); name != "" {
					names[strings.ToUpper(name)] = code
				}
			}
		}
	}
	return names
})

// noCountry sind Regionen, die nicht zur Länderliste der EN 16931 gehören (Prüfregel
// BR-CL-14, Stand KoSIT-Prüfkonfiguration 2026-08-31).
const noCountry = " AC CP CQ CS DG EA EZ FQ IC NT PC SS SU TA UN XK YU "

func isCountry(code string) bool {
	if strings.Contains(noCountry, " "+code+" ") {
		return false
	}
	region, err := language.ParseRegion(code)
	return err == nil && region.IsCountry() && region.Canonicalize().String() == code
}

// CountryCode liefert den ISO-3166-Code zu einem Code oder Ländernamen, sonst "".
func CountryCode(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) == 2 && isCountry(value) {
		return value
	}
	return countryNames()[value]
}

// CountryName ist der deutsche Name zu einem ISO-Code.
func CountryName(code string) string {
	if !isCountry(code) {
		return code
	}
	return display.German.Regions().Name(language.MustParseRegion(code))
}

// ValidLeitwegID prüft Aufbau und Prüfziffer (ISO 7064 mod 97-10) nach der
// Formatspezifikation der KoSIT: Grobadressierung, wahlweise Feinadressierung, Prüfziffer.
func ValidLeitwegID(value string) bool {
	parts := strings.Split(value, "-")
	if len(parts) < 2 || len(parts) > 3 || len(value) > 46 {
		return false
	}
	coarse, check := parts[0], parts[len(parts)-1]
	if len(coarse) < 2 || len(coarse) > 12 || len(check) != 2 || !isDigits(coarse) || !isDigits(check) {
		return false
	}
	if len(parts) == 3 && (parts[1] == "" || len(parts[1]) > 30) {
		return false
	}
	return mod97(strings.Join(parts, ""))
}

// Aufbau der USt-IdNr. in der EU, im Vereinigten Königreich und in der Schweiz; die
// Nummern anderer Länder prüft nur anyVatPattern.
var (
	knownVatPattern = regexp.MustCompile(`^(` +
		`ATU[0-9]{8}|BE[01][0-9]{9}|BG[0-9]{9,10}|CHE[0-9]{9}(MWST|TVA|IVA)?|CY[0-9]{8}[A-Z]|CZ[0-9]{8,10}|` +
		`DE[0-9]{9}|DK[0-9]{8}|EE[0-9]{9}|EL[0-9]{9}|ES[0-9A-Z][0-9]{7}[0-9A-Z]|FI[0-9]{8}|` +
		`FR[0-9A-Z]{2}[0-9]{9}|GB([0-9]{9}|[0-9]{12}|(GD|HA)[0-9]{3})|HR[0-9]{11}|HU[0-9]{8}|IE[0-9][0-9A-Z+*][0-9]{5}[A-Z]{1,2}|IT[0-9]{11}|` +
		`LT([0-9]{9}|[0-9]{12})|LU[0-9]{8}|LV[0-9]{11}|MT[0-9]{8}|NL[0-9A-Z+*]{12}|PL[0-9]{10}|` +
		`PT[0-9]{9}|RO[0-9]{2,10}|SE[0-9]{12}|SI[0-9]{8}|SK[0-9]{10}|XI([0-9]{9}|[0-9]{12}|(GD|HA)[0-9]{3})` +
		`)$`)
	anyVatPattern = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9+*]{2,18}$`)
)

const vatPrefixes = " AT BE BG CH CY CZ DE DK EE EL ES FI FR GB HR HU IE IT LT LU LV MT NL PL PT RO SE SI SK XI "

// NormalizeVatID entfernt Trennzeichen und vereinheitlicht den Vorsatz Griechenlands.
func NormalizeVatID(value string) string {
	value = strings.ToUpper(strings.Join(strings.FieldsFunc(value, func(char rune) bool { return strings.ContainsRune(" .-/\t\u00a0", char) }), ""))
	if rest, greek := strings.CutPrefix(value, "GR"); greek {
		return "EL" + rest
	}
	return value
}

// KnownVatID erkennt eine USt-IdNr. sicher am Aufbau ihres Landes.
func KnownVatID(value string) bool { return knownVatPattern.MatchString(value) }

// ValidVatID prüft nur den Aufbau. Ob die Nummer vergeben ist, weiß allein das
// Bundeszentralamt für Steuern.
func ValidVatID(value string) bool {
	if len(value) > 2 && strings.Contains(vatPrefixes, " "+value[:2]+" ") {
		return KnownVatID(value)
	}
	return anyVatPattern.MatchString(value) && strings.ContainsAny(value, "0123456789")
}

// ValidIBAN prüft Länge und Prüfziffer.
func ValidIBAN(value string) bool {
	if len(value) < 15 || len(value) > 34 || !isDigits(value[2:4]) {
		return false
	}
	return mod97(value[4:] + value[:4])
}

func isDigits(value string) bool {
	return value != "" && strings.Trim(value, "0123456789") == ""
}

func mod97(value string) bool {
	rest := 0
	for _, char := range strings.ToUpper(value) {
		switch {
		case char >= '0' && char <= '9':
			rest = (rest*10 + int(char-'0')) % 97
		case char >= 'A' && char <= 'Z':
			rest = (rest*100 + int(char-'A') + 10) % 97
		default:
			return false
		}
	}
	return rest == 1
}
