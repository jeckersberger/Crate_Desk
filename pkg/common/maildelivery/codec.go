package maildelivery

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"

	"github.com/google/uuid"
)

type Codec struct{ aead cipher.AEAD }

func NewCodec(encoded string) (*Codec, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("SMTP_ENCRYPTION_KEY must be base64 encoded 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Codec{aead: aead}, nil
}
func (c *Codec) Seal(tenant uuid.UUID, purpose string, plaintext []byte) ([]byte, error) {
	if tenant == uuid.Nil || purpose == "" {
		return nil, errors.New("encryption scope required")
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return c.aead.Seal(nonce, nonce, plaintext, []byte("cratedesk:"+tenant.String()+":"+purpose)), nil
}
func (c *Codec) Open(tenant uuid.UUID, purpose string, sealed []byte) ([]byte, error) {
	if tenant == uuid.Nil || purpose == "" || len(sealed) < c.aead.NonceSize() {
		return nil, errors.New("invalid encrypted payload")
	}
	n := c.aead.NonceSize()
	return c.aead.Open(nil, sealed[:n], sealed[n:], []byte("cratedesk:"+tenant.String()+":"+purpose))
}
