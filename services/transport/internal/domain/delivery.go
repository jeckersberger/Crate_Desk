package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image/png"
	"time"

	"github.com/google/uuid"
)

const (
	// SignatureMaxBytes limits the decoded signature image.
	SignatureMaxBytes  = 512 * 1024
	signatureMaxSide   = 4096
	signatureMaxPixels = 4_000_000
	// deliveryClockSkew tolerates devices whose clock runs slightly ahead.
	deliveryClockSkew = 5 * time.Minute
)

// DeliveryProof documents who received a delivery. It never changes once stored.
type DeliveryProof struct {
	ID              uuid.UUID `json:"id"`
	TenantID        uuid.UUID `json:"tenant_id"`
	OrderID         uuid.UUID `json:"order_id"`
	RecipientName   string    `json:"recipient_name"`
	DeliveredAt     time.Time `json:"delivered_at"`
	Notes           string    `json:"notes,omitempty"`
	SignaturePNG    []byte    `json:"signature_png"` // base64 in JSON
	SignatureSHA256 string    `json:"signature_sha256"`
	RecordedBy      uuid.UUID `json:"recorded_by"`
	RecordedByEmail string    `json:"recorded_by_email"`
	CreatedAt       time.Time `json:"created_at"`
}

// SetSignature decodes and stores the signature, which must be a complete PNG
// image as canonical base64 without a data URL prefix.
func (p *DeliveryProof) SetSignature(encoded string) error {
	if encoded == "" {
		return ErrMissingSignature
	}
	if len(encoded) > base64.StdEncoding.EncodedLen(SignatureMaxBytes) {
		return ErrSignatureTooLarge
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != encoded {
		return ErrInvalidSignature
	}
	if len(raw) > SignatureMaxBytes {
		return ErrSignatureTooLarge
	}
	// The header is checked first, so a small file cannot claim a huge image.
	config, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return ErrInvalidSignature
	}
	if config.Width > signatureMaxSide || config.Height > signatureMaxSide || config.Width*config.Height > signatureMaxPixels {
		return ErrSignatureTooLarge
	}
	if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
		return ErrInvalidSignature
	}
	sum := sha256.Sum256(raw)
	p.SignaturePNG, p.SignatureSHA256 = raw, hex.EncodeToString(sum[:])
	return nil
}

// Validate checks recipient, notes and the time of delivery. A wrong date could
// not be corrected later, so it must lie between the day before the tour and now.
func (p *DeliveryProof) Validate(order *TransportOrder, now time.Time) error {
	if p.RecipientName == "" || len([]rune(p.RecipientName)) > 255 {
		return ErrMissingRecipient
	}
	if tooLong(p.Notes) {
		return ErrTextTooLong
	}
	earliest := order.CreatedAt
	if order.ScheduledAt != nil && order.ScheduledAt.Before(earliest) {
		earliest = *order.ScheduledAt
	}
	if p.DeliveredAt.After(now.Add(deliveryClockSkew)) || p.DeliveredAt.Before(earliest.Add(-24*time.Hour)) {
		return ErrInvalidDeliveryTime
	}
	if len(p.SignaturePNG) == 0 {
		return ErrMissingSignature
	}
	return nil
}

// AcceptsProof reports whether a delivery proof can be recorded now.
func (o *TransportOrder) AcceptsProof() error {
	if o.HasDeliveryProof {
		return ErrProofExists
	}
	if o.Status != StatusInTransit && o.Status != StatusDelivered && o.Status != StatusCompleted {
		return ErrProofNotAllowed
	}
	return nil
}
