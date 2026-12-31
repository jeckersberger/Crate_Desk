package application

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// Prüfwerte aus RFC 6238, Anhang B (SHA-1, acht Stellen).
func TestTOTP_RFC6238Vectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for seconds, want := range map[int64]string{
		59: "94287082", 1111111109: "07081804", 1111111111: "14050471",
		1234567890: "89005924", 2000000000: "69279037", 20000000000: "65353130",
	} {
		if got := totpCode(secret, totpStep(time.Unix(seconds, 0)), 8); got != want {
			t.Errorf("T=%d: %s, want %s", seconds, got, want)
		}
	}
}

// Prüfwerte aus RFC 4226, Anhang D (sechs Stellen, Zähler 0 bis 9).
func TestHOTP_RFC4226Vectors(t *testing.T) {
	for step, want := range []string{"755224", "287082", "359152", "969429", "338314", "254676", "287922", "162583", "399871", "520489"} {
		if got := totpCode([]byte("12345678901234567890"), int64(step), 6); got != want {
			t.Errorf("counter %d: %s, want %s", step, got, want)
		}
	}
}

func TestMatchTOTP_OneStepOfDrift(t *testing.T) {
	secret, now := []byte("12345678901234567890"), time.Unix(1_800_000_015, 0)
	for offset, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		step, ok := matchTOTP(secret, totpCode(secret, totpStep(now)+offset, 6), now)
		if ok != want || (ok && step != totpStep(now)+offset) {
			t.Errorf("offset %d: step %d ok %v", offset, step, ok)
		}
	}
}

func TestTOTPURI(t *testing.T) {
	uri, err := url.Parse(totpURI([]byte("12345678901234567890"), "erika+test@firma.example"))
	if err != nil || uri.Scheme != "otpauth" || uri.Host != "totp" || uri.Path != "/CrateDesk:erika+test@firma.example" ||
		uri.Query().Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || uri.Query().Get("issuer") != "CrateDesk" {
		t.Fatalf("unexpected URI %v %v", uri, err)
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, hashes, err := newRecoveryCodes()
	if err != nil || len(codes) != 10 || len(hashes) != 10 {
		t.Fatalf("%d codes, %d hashes, %v", len(codes), len(hashes), err)
	}
	seen := map[string]bool{}
	for i, code := range codes {
		if len(code) != 19 || seen[code] || strings.Contains(hashes[i], code) {
			t.Fatalf("unexpected code %d", i)
		}
		seen[code] = true
		for _, typed := range []string{code, strings.ToLower(code), " " + strings.ReplaceAll(code, "-", " ") + " ", strings.NewReplacer("0", "o", "1", "l").Replace(code)} {
			if plain, recovery, ok := readCode(typed); !ok || !recovery || hashToken(plain) != hashes[i] {
				t.Fatalf("typed code %q was not recognised", typed)
			}
		}
	}
}

func TestReadCode(t *testing.T) {
	if code, recovery, ok := readCode(" 123 456 "); code != "123456" || recovery || !ok {
		t.Fatal("spaces in an app code must be ignored")
	}
	for _, input := range []string{"", "12345", "1234567", "12345a", "１２３４５６", strings.Repeat("0", 65), "0000-0000-0000-000U"} {
		if _, _, ok := readCode(input); ok {
			t.Errorf("%q must be refused", input)
		}
	}
}
