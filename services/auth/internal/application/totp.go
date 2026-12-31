package application

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 und alle gängigen Apps verwenden SHA-1; HMAC-SHA-1 ist dafür sicher.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpDigits     = 6
	totpPeriod     = 30
	totpDrift      = 1 // Schritte vor und zurück
	totpSecretSize = 20

	recoveryCodeCount = 10
	recoveryCodeSize  = 10 // Bytes, also 80 Bit
)

var (
	totpBase32 = base32.StdEncoding.WithPadding(base32.NoPadding)
	// Ohne I, L, O und U, damit sich die Codes sicher abschreiben lassen.
	recoveryBase32 = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)
)

func totpStep(now time.Time) int64 { return now.Unix() / totpPeriod }

// totpCode berechnet den Code eines Zeitschritts nach RFC 6238 (HOTP nach RFC 4226).
func totpCode(secret []byte, step int64, digits int) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	modulus := uint32(1)
	for range digits {
		modulus *= 10
	}
	return fmt.Sprintf("%0*d", digits, value%modulus)
}

// matchTOTP sucht den Zeitschritt, zu dem der Code passt. Es werden immer alle Schritte verglichen.
func matchTOTP(secret []byte, code string, now time.Time) (int64, bool) {
	current, matched := totpStep(now), int64(0)
	found := false
	for step := current - totpDrift; step <= current+totpDrift; step++ {
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, step, totpDigits)), []byte(code)) == 1 {
			matched, found = step, true
		}
	}
	return matched, found
}

func newTOTPSecret() ([]byte, error) {
	secret := make([]byte, totpSecretSize)
	_, err := rand.Read(secret)
	return secret, err
}

// totpURI ist der Inhalt des QR-Codes, den die Apps verstehen.
func totpURI(secret []byte, account string) string {
	return "otpauth://totp/CrateDesk:" + url.PathEscape(account) + "?secret=" + totpBase32.EncodeToString(secret) +
		fmt.Sprintf("&issuer=CrateDesk&algorithm=SHA1&digits=%d&period=%d", totpDigits, totpPeriod)
}

// newRecoveryCodes liefert die Codes zum Anzeigen und ihre Prüfsummen zum Speichern.
// Bei 80 Bit Zufall genügt eine einfache Prüfsumme; Ausprobieren ist aussichtslos.
func newRecoveryCodes() (codes, hashes []string, err error) {
	for range recoveryCodeCount {
		raw := make([]byte, recoveryCodeSize)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		plain := recoveryBase32.EncodeToString(raw)
		codes = append(codes, plain[:4]+"-"+plain[4:8]+"-"+plain[8:12]+"-"+plain[12:])
		hashes = append(hashes, hashToken(plain))
	}
	return codes, hashes, nil
}

// readCode bereinigt eine Eingabe und unterscheidet App-Code und Wiederherstellungscode.
func readCode(input string) (code string, recovery, ok bool) {
	if len(input) > 64 {
		return "", false, false
	}
	code = strings.NewReplacer(" ", "", "-", "", "–", "", "\t", "").Replace(strings.ToUpper(input))
	if len(code) == totpDigits && strings.Trim(code, "0123456789") == "" {
		return code, false, true
	}
	code = strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(code)
	if _, err := recoveryBase32.DecodeString(code); err != nil || len(code) != recoveryBase32.EncodedLen(recoveryCodeSize) {
		return "", false, false
	}
	return code, true, true
}
