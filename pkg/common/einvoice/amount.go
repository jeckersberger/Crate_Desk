package einvoice

import (
	"fmt"
	"math/big"
	"strings"
)

// Decimal schreibt Cent oder Hundertstel Prozent als Dezimalzahl mit Punkt.
func Decimal(value int64) string {
	sign := ""
	if value < 0 {
		sign, value = "-", -value
	}
	return fmt.Sprintf("%s%d.%02d", sign, value/100, value%100)
}

func parseDecimal(value string) (*big.Rat, error) {
	value = strings.TrimSpace(value)
	if len(value) == 0 || len(value) > 40 || strings.Trim(value, "+-.0123456789") != "" {
		return nil, fmt.Errorf("ungültige Zahl %q", shorten(value, 40))
	}
	number, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil, fmt.Errorf("ungültige Zahl %q", value)
	}
	return number, nil
}

// maxCents hält Summen vieler Positionen sicher in int64.
var maxCents = big.NewInt(100_000_000_000_000)

func ratCents(number *big.Rat) (int64, error) {
	scaled := new(big.Rat).Mul(number, big.NewRat(100, 1))
	double := new(big.Int).Mul(scaled.Num(), big.NewInt(2))
	half := new(big.Int).Set(scaled.Denom())
	if double.Sign() < 0 {
		half.Neg(half)
	}
	cents := new(big.Int).Quo(double.Add(double, half), new(big.Int).Mul(scaled.Denom(), big.NewInt(2)))
	if new(big.Int).Abs(cents).Cmp(maxCents) > 0 {
		return 0, fmt.Errorf("der Betrag ist zu groß")
	}
	return cents.Int64(), nil
}

// parseCents liest eine Dezimalzahl als Cent, kaufmännisch gerundet.
func parseCents(value string) (int64, error) {
	number, err := parseDecimal(value)
	if err != nil {
		return 0, err
	}
	return ratCents(number)
}

func shorten(value string, limit int) string {
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return value
}
