package domain

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
)

// quantityScale: Mengen werden auf ein Tausendstel genau gespeichert.
const quantityScale int64 = 1000

// ErrQuantity meldet eine unlesbare oder zu genaue Menge.
var ErrQuantity = errors.New("quantity must be a decimal number with at most three decimal places")

// Quantity ist eine Menge mit bis zu drei Nachkommastellen, intern in ganzen
// Tausendsteln. Der eigene Typ verhindert, dass Tausendstel und Stück verwechselt werden.
type Quantity struct{ thousandths int64 }

// Whole ist eine ganze Menge, etwa 3 Stück.
func Whole(units int64) Quantity { return Quantity{units * quantityScale} }

// QuantityFromThousandths ist eine Menge in Tausendsteln (2500 = 2,5).
func QuantityFromThousandths(value int64) Quantity { return Quantity{value} }

// Thousandths liefert die Menge in Tausendsteln.
func (q Quantity) Thousandths() int64 { return q.thousandths }

// Negated kehrt das Vorzeichen um; Stornopositionen brauchen das.
func (q Quantity) Negated() Quantity { return Quantity{-q.thousandths} }

// String schreibt die Menge mit Punkt und ohne überflüssige Nullen. Ganze Mengen
// ergeben die reine Zahl: Prüfwerte und XML früherer Rechnungen hängen daran.
func (q Quantity) String() string {
	units, rest := q.thousandths/quantityScale, q.thousandths%quantityScale
	if rest == 0 {
		return strconv.FormatInt(units, 10)
	}
	sign := ""
	if q.thousandths < 0 {
		sign, units, rest = "-", -units, -rest
	}
	fraction := strconv.FormatInt(quantityScale+rest, 10)[1:]
	return sign + strconv.FormatInt(units, 10) + "." + strings.TrimRight(fraction, "0")
}

// German schreibt die Menge mit Komma, etwa "2,5".
func (q Quantity) German() string { return strings.Replace(q.String(), ".", ",", 1) }

// ParseQuantity liest eine Dezimalzahl mit Punkt.
func ParseQuantity(value string) (Quantity, error) {
	digits, negative := strings.CutPrefix(value, "-")
	units, fraction, _ := strings.Cut(digits, ".")
	fraction = strings.TrimRight(fraction, "0")
	if units == "" || len(units) > 15 || len(fraction) > 3 || strings.Trim(units+fraction, "0123456789") != "" {
		return Quantity{}, ErrQuantity
	}
	result, err := strconv.ParseInt(units+(fraction + "000")[:3], 10, 64)
	if err != nil {
		return Quantity{}, ErrQuantity
	}
	if negative {
		result = -result
	}
	return Quantity{result}, nil
}

// MarshalJSON schreibt eine Zahl: 3 oder 2.5.
func (q Quantity) MarshalJSON() ([]byte, error) { return []byte(q.String()), nil }

// UnmarshalJSON liest eine Zahl, ohne sie in eine Gleitkommazahl umzuwandeln.
func (q *Quantity) UnmarshalJSON(raw []byte) (err error) {
	if string(raw) == "null" {
		return nil
	}
	*q, err = ParseQuantity(string(raw))
	return err
}

// times berechnet Menge x Cent x Basispunkte und rundet einmal kaufmännisch,
// Hälfte vom Nullpunkt weg. Zwischenwerte können größer als int64 werden.
func (q Quantity) times(cents, basisPoints int64) int64 {
	value := new(big.Int).Mul(big.NewInt(q.thousandths), big.NewInt(cents))
	value.Mul(value, big.NewInt(basisPoints))
	divisor := quantityScale * BasisPoints
	negative := value.Sign() < 0
	value.Abs(value).Add(value, big.NewInt(divisor/2)).Quo(value, big.NewInt(divisor))
	if negative {
		value.Neg(value)
	}
	return value.Int64()
}
