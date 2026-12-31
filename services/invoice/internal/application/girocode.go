package application

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/skip2/go-qrcode"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

var (
	ibanPattern = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	bicPattern  = regexp.MustCompile(`^[A-Z]{6}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
)

const (
	giroMaxBytes   = 331
	giroMaxVersion = 13
	giroMaxCents   = 99_999_999_999 // 999.999.999,99 Euro
)

func validIBAN(iban string) bool {
	if !ibanPattern.MatchString(iban) {
		return false
	}
	digits := ""
	for _, char := range iban[4:] + iban[:4] {
		if char >= 'A' {
			digits += fmt.Sprint(int(char-'A') + 10)
		} else {
			digits += string(char)
		}
	}
	number, ok := new(big.Int).SetString(digits, 10)
	return ok && new(big.Int).Mod(number, big.NewInt(97)).Int64() == 1
}

func cut(value string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(value), " "))
	return strings.TrimSpace(string(runes[:min(len(runes), limit)]))
}

// giroPayload baut den Inhalt nach EPC069-12 (SEPA-Überweisung). Ohne gültige IBAN oder
// ohne Betrag gibt es keinen Code: ein falscher Code wäre schlimmer als keiner.
func giroPayload(company domain.Issuer, cents int64, reference string) string {
	iban := strings.ToUpper(strings.Join(strings.Fields(company.IBAN), ""))
	name := cut(firstNonEmpty(company.AccountHolder, company.Name), 70)
	if !validIBAN(iban) || name == "" || cents < 1 || cents > giroMaxCents {
		return ""
	}
	bic := strings.ToUpper(strings.Join(strings.Fields(company.BIC), ""))
	if !bicPattern.MatchString(bic) {
		bic = "" // in Version 002 innerhalb des SEPA-Raums freiwillig
	}
	payload := strings.Join([]string{"BCD", "002", "1", "SCT", bic, name, iban, fmt.Sprintf("EUR%d.%02d", cents/100, cents%100), "", "", cut(reference, 140)}, "\n")
	if len(payload) > giroMaxBytes {
		return ""
	}
	return payload
}

// giroModules liefert die Felder des QR-Codes; Fehlerkorrektur M und höchstens Version 13
// sind in EPC069-12 vorgeschrieben.
func giroModules(payload string) [][]bool {
	code, err := qrcode.New(payload, qrcode.Medium)
	if err != nil || code.VersionNumber > giroMaxVersion {
		return nil
	}
	return code.Bitmap()
}
