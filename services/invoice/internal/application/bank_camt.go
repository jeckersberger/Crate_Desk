package application

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/encoding/charmap"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// CAMT.053 (Tagesauszug) und CAMT.052 (Umsätze) nach ISO 20022, Versionen 02 bis 08.
type camtDocument struct {
	Statements []camtStatement `xml:"BkToCstmrStmt>Stmt"`
	Reports    []camtStatement `xml:"BkToCstmrAcctRpt>Rpt"`
}

type camtStatement struct {
	Balances []struct {
		Code      string     `xml:"Tp>CdOrPrtry>Cd"`
		Amount    camtAmount `xml:"Amt"`
		Direction string     `xml:"CdtDbtInd"`
	} `xml:"Bal"`
	Entries []camtEntry `xml:"Ntry"`
}

type camtAmount struct {
	Value    string `xml:",chardata"`
	Currency string `xml:"Ccy,attr"`
}

type camtEntry struct {
	Amount    camtAmount `xml:"Amt"`
	Direction string     `xml:"CdtDbtInd"`
	Status    struct {
		Text string `xml:",chardata"`
		Code string `xml:"Cd"`
	} `xml:"Sts"`
	Booking camtDate `xml:"BookgDt"`
	Value   camtDate `xml:"ValDt"`
	Details []struct {
		EndToEnd  string    `xml:"Refs>EndToEndId"`
		Debtor    camtParty `xml:"RltdPties>Dbtr"`
		Creditor  camtParty `xml:"RltdPties>Cdtr"`
		DebtorAc  string    `xml:"RltdPties>DbtrAcct>Id>IBAN"`
		CreditAc  string    `xml:"RltdPties>CdtrAcct>Id>IBAN"`
		Text      []string  `xml:"RmtInf>Ustrd"`
		Reference []string  `xml:"RmtInf>Strd>CdtrRefInf>Ref"`
	} `xml:"NtryDtls>TxDtls"`
	Info string `xml:"AddtlNtryInf"`
}

type camtDate struct {
	Date string `xml:"Dt"`
	Time string `xml:"DtTm"`
}

func (d camtDate) day() string {
	value := strings.TrimSpace(d.Date)
	if value == "" {
		value = strings.TrimSpace(d.Time)
	}
	return parseGermanDate(value[:min(len(value), 10)])
}

// camtParty steht je nach Version direkt oder unter Pty.
type camtParty struct {
	Name  string `xml:"Nm"`
	Inner string `xml:"Pty>Nm"`
}

func (p camtParty) name() string { return tidy(p.Name + p.Inner) }

func tidy(value string) string { return strings.Join(strings.Fields(value), " ") }

var isoAmount = regexp.MustCompile(`^\d{1,15}(\.\d{1,5})?$`)

// signed liest einen Betrag verlustfrei in Cent.
func (a camtAmount) signed(direction string) (int64, bool) {
	value := strings.TrimSpace(a.Value)
	if !isoAmount.MatchString(value) {
		return 0, false
	}
	whole, cents, _ := strings.Cut(value, ".")
	if cents = strings.TrimRight(cents, "0"); len(cents) > 2 {
		return 0, false
	}
	amount, err := strconv.ParseInt(whole+cents+"00"[len(cents):], 10, 64)
	if err != nil || amount > maxTotal {
		return 0, false
	}
	switch strings.TrimSpace(direction) {
	case "CRDT":
		return amount, true
	case "DBIT":
		return -amount, true
	}
	return 0, false
}

func parseBankCAMT(data []byte) ([]*domain.BankTransaction, []SkippedLine, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		if strings.EqualFold(charset, "iso-8859-1") || strings.EqualFold(charset, "windows-1252") {
			return charmap.Windows1252.NewDecoder().Reader(input), nil
		}
		return input, nil
	}
	var document camtDocument
	if err := decoder.Decode(&document); err != nil {
		return nil, nil, badRequest("Die XML-Datei ist beschädigt.")
	}
	statements := append(document.Statements, document.Reports...)
	if len(statements) == 0 {
		return nil, nil, badRequest("Die XML-Datei ist kein Kontoauszug im Format CAMT.053 oder CAMT.052.")
	}
	transactions, skipped, counter := []*domain.BankTransaction{}, []SkippedLine{}, bankCounter{}
	for _, statement := range statements {
		sum, pending := int64(0), 0
		for _, entry := range statement.Entries {
			if status := strings.TrimSpace(entry.Status.Text + entry.Status.Code); status != "" && status != "BOOK" {
				pending++
				continue
			}
			amount, ok := entry.Amount.signed(entry.Direction)
			booking := entry.Booking.day()
			if booking == "" {
				booking = entry.Value.day()
			}
			if !ok || booking == "" {
				return nil, nil, badRequest("Die CAMT-Datei enthält eine Buchung ohne lesbaren Betrag oder Tag. Es wurde nichts übernommen.")
			}
			sum += amount
			tx := entry.transaction()
			tx.Amount, tx.BookingDate = amount, booking
			counter.stamp(tx)
			transactions = append(transactions, tx)
		}
		if pending > 0 {
			skipped = append(skipped, SkippedLine{0, "Vorgemerkt, noch nicht gebucht: " + strconv.Itoa(pending)})
		}
		if opening, closing, ok := statement.balances(); ok && opening+sum != closing {
			return nil, nil, balanceMismatch(opening + sum - closing)
		}
	}
	return transactions, skipped, nil
}

// balances liefert Anfangs- und Endsaldo; Zwischensalden mehrteiliger Auszüge zählen nicht.
func (s camtStatement) balances() (opening, closing int64, ok bool) {
	found := map[bool]bool{}
	for _, balance := range s.Balances {
		code := strings.TrimSpace(balance.Code)
		if code != "OPBD" && code != "PRCD" && code != "CLBD" {
			continue
		}
		amount, readable := balance.Amount.signed(balance.Direction)
		if !readable {
			return 0, 0, false
		}
		if code == "CLBD" {
			closing = amount
		} else if code == "OPBD" || !found[false] {
			opening = amount
		}
		found[code == "CLBD"] = true
	}
	return opening, closing, found[true] && found[false]
}

func (e camtEntry) transaction() *domain.BankTransaction {
	tx := &domain.BankTransaction{ValueDate: e.Value.day(), Currency: strings.ToUpper(strings.TrimSpace(e.Amount.Currency)), MatchConfidence: "none", ImportSource: "camt"}
	if tx.Currency == "" {
		tx.Currency = "EUR"
	}
	incoming := strings.TrimSpace(e.Direction) == "CRDT"
	var texts, names []string
	add := func(list *[]string, value string) {
		if value = tidy(value); value != "" && !slices.Contains(*list, value) {
			*list = append(*list, value)
		}
	}
	for _, detail := range e.Details {
		party, account := detail.Creditor, detail.CreditAc
		if incoming {
			party, account = detail.Debtor, detail.DebtorAc
		}
		add(&names, party.name())
		if len(e.Details) == 1 {
			tx.CounterpartyIBAN = strings.ReplaceAll(strings.TrimSpace(account), " ", "")
		}
		for _, text := range append(detail.Text, detail.Reference...) {
			add(&texts, text)
		}
		if id := tidy(detail.EndToEnd); id != "NOTPROVIDED" {
			add(&texts, id)
		}
	}
	if len(texts) == 0 {
		add(&texts, e.Info)
	}
	tx.CounterpartyName, tx.Reference = shorten(strings.Join(names, ", "), 200), shorten(strings.Join(texts, " "), 1000)
	return tx
}

func shorten(value string, limit int) string {
	if runes := []rune(value); len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}

// balanceMismatch meldet, dass die Summe nicht aufgeht; dann wird nichts übernommen.
func balanceMismatch(difference int64) error {
	if difference < 0 {
		difference = -difference
	}
	return badRequest("Die gelesenen Buchungen ergeben nicht den neuen Kontostand (Unterschied %s €). Es wurde nichts übernommen. Bitte den Auszug als CSV- oder CAMT-Datei herunterladen.", formatDatevAmount(difference))
}
