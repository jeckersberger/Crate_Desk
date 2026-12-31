package application

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	stderrors "errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/doctext"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// SkippedLine nennt eine nicht importierte Zeile und den Grund; Line ist 0, wenn das Format keine Zeilen hat.
type SkippedLine struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// ImportResult fasst einen Bankimport zusammen.
type ImportResult struct {
	Imported     int                       `json:"imported"`
	Duplicates   int                       `json:"duplicates"`
	Skipped      []SkippedLine             `json:"skipped"`
	Transactions []*domain.BankTransaction `json:"transactions"`
	// Suspected sind Buchungen, zu denen es Tag und Betrag schon mit anderem Text gibt. Sie wurden nicht übernommen.
	Suspected []*domain.BankTransaction `json:"suspected"`
}

const (
	maxZipFiles = 100
	maxZipBytes = 50 << 20
)

// parseStatement erkennt das Format am Inhalt, nicht am Dateinamen.
func parseStatement(ctx context.Context, data []byte) ([]*domain.BankTransaction, []SkippedLine, error) {
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return parseBankZip(ctx, data)
	case doctext.IsPDF(data):
		text, err := doctext.PDFText(ctx, data)
		switch {
		case stderrors.Is(err, doctext.ErrUnavailable):
			return nil, nil, badRequest("PDF-Dateien kann dieser Server nicht lesen. Bitte den Auszug als CSV- oder CAMT-Datei herunterladen.")
		case stderrors.Is(err, doctext.ErrUnreadable):
			return nil, nil, badRequest("Die PDF-Datei ist beschädigt oder mit einem Passwort geschützt.")
		case err != nil:
			return nil, nil, err
		}
		return parseBankPDF(text)
	case bytes.HasPrefix(bytes.TrimLeft(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}), " \r\n\t"), []byte("<")):
		return parseBankCAMT(data)
	case bytes.Contains(data[:min(len(data), 512)], []byte(":20:")):
		return nil, nil, badRequest("Das alte Format MT940 wird nicht gelesen. Bitte den Auszug als CAMT-, CSV- oder PDF-Datei herunterladen.")
	}
	return parseBankCSV(data)
}

// parseBankZip liest alle Auszüge eines ZIP-Archivs; Banken liefern CAMT-Dateien oft so.
func parseBankZip(ctx context.Context, data []byte) ([]*domain.BankTransaction, []SkippedLine, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, badRequest("Die ZIP-Datei ist beschädigt.")
	}
	transactions, skipped, known, left, files := []*domain.BankTransaction{}, []SkippedLine{}, map[string]bool{}, int64(maxZipBytes), 0
	for _, entry := range archive.File {
		if !slices.Contains([]string{".xml", ".csv", ".pdf"}, strings.ToLower(path.Ext(entry.Name))) || strings.HasPrefix(entry.Name, "__MACOSX/") {
			continue
		}
		if files++; files > maxZipFiles {
			return nil, nil, badRequest("Die ZIP-Datei enthält zu viele Dateien.")
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, nil, badRequest("Die ZIP-Datei ist beschädigt oder mit einem Passwort geschützt.")
		}
		content, err := io.ReadAll(io.LimitReader(reader, left+1))
		_ = reader.Close()
		if err != nil {
			return nil, nil, badRequest("Die ZIP-Datei ist beschädigt.")
		}
		if left -= int64(len(content)); left < 0 {
			return nil, nil, badRequest("Die ZIP-Datei ist entpackt zu groß.")
		}
		rows, more, err := parseStatement(ctx, content)
		if err != nil {
			return nil, nil, err
		}
		skipped = append(skipped, more...)
		for _, tx := range rows { // Auszüge im selben Archiv können sich überschneiden
			if !known[tx.Fingerprint] {
				known[tx.Fingerprint] = true
				transactions = append(transactions, tx)
			}
		}
	}
	if files == 0 {
		return nil, nil, badRequest("Die ZIP-Datei enthält keinen Kontoauszug.")
	}
	return transactions, skipped, nil
}

// bankCounter vergibt Fingerabdrücke; gleiche Buchungen innerhalb eines Auszugs werden durchgezählt.
type bankCounter map[string]int

func (c bankCounter) stamp(tx *domain.BankTransaction) {
	key := strings.Join([]string{tx.BookingDate, tx.ValueDate, strconv.FormatInt(tx.Amount, 10), tx.Currency, tx.Reference, tx.CounterpartyName, tx.CounterpartyIBAN}, "|")
	c[key]++
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", key, c[key])))
	tx.Fingerprint = hex.EncodeToString(sum[:])
}

// ImportStatement liest einen Kontoauszug (CSV, CAMT, PDF oder ZIP). Bereits
// vorhandene Buchungen werden erkannt, auch wenn sie aus einem anderen Format
// stammen. Im Zweifel wird nichts doppelt angelegt, sondern gemeldet; mit force
// werden diese Buchungen trotzdem übernommen.
func (s *BankingService) ImportStatement(ctx context.Context, tenantID uuid.UUID, data []byte, force bool) (*ImportResult, error) {
	transactions, skipped, err := parseStatement(ctx, data)
	if err != nil {
		return nil, err
	}
	result := &ImportResult{Skipped: skipped, Transactions: []*domain.BankTransaction{}, Suspected: []*domain.BankTransaction{}}
	if len(transactions) == 0 {
		return result, nil
	}
	batch := uuid.New()
	err = s.store.InTx(ctx, func(repos domain.Repositories) error {
		first, last := transactions[0].BookingDate, transactions[0].BookingDate
		for _, tx := range transactions {
			first, last = min(first, tx.BookingDate), max(last, tx.BookingDate)
		}
		stored, err := repos.Bank.ListBetween(ctx, tenantID, first, last)
		if err != nil {
			return err
		}
		fresh, known, doubtful := splitKnown(transactions, stored)
		result.Duplicates = known
		for _, tx := range doubtful {
			tx.ID, tx.TenantID = uuid.New(), tenantID
		}
		if force {
			fresh = append(fresh, doubtful...)
		} else {
			result.Suspected = append(result.Suspected, doubtful...)
		}
		for _, tx := range fresh {
			tx.ID, tx.TenantID, tx.ImportBatchID = uuid.New(), tenantID, &batch
			created, err := repos.Bank.Create(ctx, tx)
			if err != nil {
				return err
			}
			if !created {
				result.Duplicates++
				continue
			}
			result.Imported++
			result.Transactions = append(result.Transactions, tx)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("tenant_id", tenantID.String()).Int("imported", result.Imported).Int("duplicates", result.Duplicates).Int("suspected", len(result.Suspected)).Msg("bank transactions imported")
	return result, nil
}

// splitKnown trennt neue, sicher vorhandene und fragliche Buchungen. Jede
// gespeicherte Buchung erklärt höchstens eine aus der Datei; zwei echte
// Zahlungen über denselben Betrag am selben Tag bleiben so zwei.
func splitKnown(transactions, stored []*domain.BankTransaction) (fresh []*domain.BankTransaction, known int, doubtful []*domain.BankTransaction) {
	inFile, inStore := map[string]bool{}, map[string]bool{}
	for _, tx := range transactions {
		inFile[tx.Fingerprint] = true
	}
	day := func(tx *domain.BankTransaction) string { return fmt.Sprint(tx.BookingDate, tx.Amount, tx.Currency) }
	rest := map[string][]*domain.BankTransaction{}
	for _, tx := range stored {
		inStore[tx.Fingerprint] = true
		if !inFile[tx.Fingerprint] {
			rest[day(tx)] = append(rest[day(tx)], tx)
		}
	}
	var open []*domain.BankTransaction
	for _, tx := range transactions {
		if inStore[tx.Fingerprint] {
			known++
			continue
		}
		candidates := rest[day(tx)]
		if i := slices.IndexFunc(candidates, func(old *domain.BankTransaction) bool { return sameBooking(old, tx) }); i >= 0 {
			rest[day(tx)] = slices.Delete(candidates, i, i+1)
			known++
			continue
		}
		open = append(open, tx)
	}
	for _, tx := range open {
		if candidates := rest[day(tx)]; len(candidates) > 0 {
			rest[day(tx)] = candidates[1:]
			doubtful = append(doubtful, tx)
			continue
		}
		fresh = append(fresh, tx)
	}
	return fresh, known, doubtful
}

// sameBooking vergleicht zwei Buchungen mit gleichem Tag und Betrag: gleiche IBAN oder ein gemeinsames aussagekräftiges Wort.
// Nennen beide Verwendungszwecke verschiedene Nummern, kann derselbe Kunde zwei Rechnungen bezahlt haben.
func sameBooking(a, b *domain.BankTransaction) bool {
	if differentNumbers(a.Reference, b.Reference) {
		return false
	}
	if a.CounterpartyIBAN != "" && a.CounterpartyIBAN == b.CounterpartyIBAN {
		return true
	}
	words := bankWords(a)
	return slices.ContainsFunc(bankWords(b), func(word string) bool { return slices.Contains(words, word) })
}

var (
	bankNumber = regexp.MustCompile(`\d{4,}`)
	bankYear   = regexp.MustCompile(`^20\d\d$`)
)

// differentNumbers meldet, ob beide Texte Nummern enthalten und keine davon zusammenpasst.
func differentNumbers(a, b string) bool {
	numbers := func(text string) []string {
		return slices.DeleteFunc(bankNumber.FindAllString(text, -1), bankYear.MatchString)
	}
	first, second := numbers(a), numbers(b)
	return len(first) > 0 && len(second) > 0 && !slices.ContainsFunc(first, func(x string) bool {
		return slices.ContainsFunc(second, func(y string) bool { return strings.Contains(x, y) || strings.Contains(y, x) })
	})
}

var commonBankWord = regexp.MustCompile(`^(20\d\d|.*(ÜBERWEISUNG|UEBERWEISUNG|GUTSCHR|LASTSCHRIFT|DAUERAUFTRAG|ZAHLUNG|RECHNUNG|BUCHUNG|ENTGELT).*|KUNDE|KUNDENNUMMER|KUNDENNR|AUFTRAG|MIETE|DATUM|NOTPROVIDED|ONLINE|ECHTZEIT)$`)

func bankWords(tx *domain.BankTransaction) []string {
	words := strings.FieldsFunc(strings.ToUpper(tx.CounterpartyName+" "+tx.Reference), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.DeleteFunc(words, func(word string) bool {
		length := len([]rune(word))
		return length < 4 || length == 4 && !strings.ContainsFunc(word, unicode.IsDigit) || commonBankWord.MatchString(word)
	})
}
