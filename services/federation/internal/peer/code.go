package peer

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// invitationCode is what the inviting company hands to its partner.
type invitationCode struct {
	Instance  uuid.UUID
	PublicKey ed25519.PublicKey
	Secret    []byte // 128 bit
	Address   string
}

const (
	codePrefix   = "CRATEDESK"
	secretSize   = 16
	checksumSize = 4
)

// Base32 survives messengers that turn _ or * into formatting.
var codeEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func newSecret() []byte {
	secret := make([]byte, secretSize)
	_, _ = rand.Read(secret)
	return secret
}

// String is the text to copy. The checksum only detects incomplete copies.
func (c invitationCode) String() string {
	raw := append(append(append([]byte{}, c.Instance[:]...), c.PublicKey...), c.Secret...)
	raw = append(raw, c.Address...)
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("%s%d-%s", codePrefix, Version, codeEncoding.EncodeToString(append(raw, sum[:checksumSize]...)))
}

func parseCode(text string) (invitationCode, error) {
	text = strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text))
	rest, ok := strings.CutPrefix(text, codePrefix)
	version, data, found := strings.Cut(rest, "-")
	if !ok || !found || len(text) > 2000 {
		return invitationCode{}, ErrInvalidCode
	}
	if version != fmt.Sprint(Version) {
		return invitationCode{}, ErrCodeVersion
	}
	raw, err := codeEncoding.DecodeString(data)
	const fixed = 16 + ed25519.PublicKeySize + secretSize
	if err != nil || len(raw) <= fixed+checksumSize {
		return invitationCode{}, ErrInvalidCode
	}
	raw, sum := raw[:len(raw)-checksumSize], raw[len(raw)-checksumSize:]
	if want := sha256.Sum256(raw); !bytes.Equal(want[:checksumSize], sum) {
		return invitationCode{}, ErrInvalidCode
	}
	code := invitationCode{PublicKey: raw[16 : 16+ed25519.PublicKeySize], Secret: raw[16+ed25519.PublicKeySize : fixed], Address: string(raw[fixed:])}
	copy(code.Instance[:], raw[:16])
	return code, nil
}

// invitationKey derives a signing key from the secret of an invitation. The
// inviting side stores only the public half: it can check the proof, but a
// copy of its database is not enough to redeem an open invitation.
func invitationKey(secret []byte) (ed25519.PrivateKey, error) {
	seed, err := hkdf.Key(sha256.New, secret, nil, "cratedesk-peer-invitation/1", ed25519.SeedSize)
	if err != nil {
		return nil, err
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// checkCode is the number both sides compare on the phone. Somebody between the
// two would need two connections with the same number. The inviting side picks
// the connection id only after it has seen the other key, so that number cannot
// be prepared, and the stretching makes searching for it afterwards hopeless.
func checkCode(a, b ed25519.PublicKey, connection uuid.UUID) (string, error) {
	if bytes.Compare(a, b) > 0 {
		a, b = b, a
	}
	raw, err := pbkdf2.Key(sha256.New, string(bytes.Join([][]byte{a, b, connection[:]}, nil)), []byte("cratedesk-peer-check/1"), 200_000, 8)
	if err != nil {
		return "", err
	}
	digits := fmt.Sprintf("%016d", binary.BigEndian.Uint64(raw)%1e16)
	return digits[:4] + " " + digits[4:8] + " " + digits[8:12] + " " + digits[12:], nil
}
