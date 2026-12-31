package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// Zahlen und Zeiträume in den Erläuterungen, wie man sie in Deutschland schreibt.

func germanMoney(cents int64) string {
	euros := strconv.FormatInt(cents/100, 10)
	for i := len(euros) - 3; i > 0; i -= 3 {
		euros = euros[:i] + "." + euros[i:]
	}
	return fmt.Sprintf("%s,%02d €", euros, cents%100)
}

// germanDecimal schreibt value/scale ohne überflüssige Nullen; scale ist 100 oder 10000.
func germanDecimal(value, scale int64) string {
	digits := len(strconv.FormatInt(scale, 10)) - 1
	fraction := strings.TrimRight(fmt.Sprintf("%0*d", digits, value%scale), "0")
	if fraction == "" {
		return strconv.FormatInt(value/scale, 10)
	}
	return strconv.FormatInt(value/scale, 10) + "," + fraction
}

func germanPercent(basisPoints int64) string { return germanDecimal(basisPoints, 100) + " %" }

func germanFactor(basisPoints int64) string {
	text := germanDecimal(basisPoints, PriceBasisPoints)
	if !strings.Contains(text, ",") {
		text += ",0"
	}
	return text
}

func countDays(days int) string {
	if days == 1 {
		return "1 Tag"
	}
	return strconv.Itoa(days) + " Tage"
}

// inDays steht nach „ab“ und „von“.
func inDays(days int) string {
	if days == 1 {
		return "1 Tag"
	}
	return strconv.Itoa(days) + " Tagen"
}

func furtherDays(days int64) string {
	if days == 1 {
		return "1 weiterer Tag"
	}
	return strconv.FormatInt(days, 10) + " weitere Tage"
}

func countWeeks(weeks int64) string {
	if weeks == 1 {
		return "1 Woche"
	}
	return strconv.FormatInt(weeks, 10) + " Wochen"
}
