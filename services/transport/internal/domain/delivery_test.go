package domain

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"
)

func encodeImage(t *testing.T, width, height int, asJPEG bool) []byte {
	t.Helper()
	var buffer bytes.Buffer
	picture := image.NewGray(image.Rect(0, 0, width, height))
	var err error
	if asJPEG {
		err = jpeg.Encode(&buffer, picture, nil)
	} else {
		err = png.Encode(&buffer, picture)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestDeliveryProof_SetSignature(t *testing.T) {
	valid := encodeImage(t, 500, 200, false)
	encode := base64.StdEncoding.EncodeToString
	proof := &DeliveryProof{}
	if err := proof.SetSignature(encode(valid)); err != nil || !bytes.Equal(proof.SignaturePNG, valid) || len(proof.SignatureSHA256) != 64 {
		t.Fatalf("valid signature: %v %+v", err, proof)
	}
	for name, tt := range map[string]struct {
		value string
		want  error
	}{
		"empty":       {"", ErrMissingSignature},
		"data url":    {"data:image/png;base64," + encode(valid), ErrInvalidSignature},
		"no base64":   {"%%%", ErrInvalidSignature},
		"line breaks": {encode(valid)[:8] + "\n" + encode(valid)[8:], ErrInvalidSignature},
		"text":        {encode([]byte("<svg onload=alert(1)>")), ErrInvalidSignature},
		"jpeg":        {encode(encodeImage(t, 10, 10, true)), ErrInvalidSignature},
		"truncated":   {encode(valid[:len(valid)/2]), ErrInvalidSignature},
		"too wide":    {encode(encodeImage(t, 4097, 1, false)), ErrSignatureTooLarge},
		"many pixels": {encode(encodeImage(t, 4000, 1001, false)), ErrSignatureTooLarge},
		"many bytes":  {strings.Repeat("A", 700_000), ErrSignatureTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			rejected := &DeliveryProof{}
			if err := rejected.SetSignature(tt.value); !errors.Is(err, tt.want) || rejected.SignaturePNG != nil {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDeliveryProof_Validate(t *testing.T) {
	now := time.Date(2026, 5, 3, 12, 0, 0, 0, time.UTC)
	start := now.Add(-5 * time.Hour)
	order := &TransportOrder{ScheduledAt: &start, CreatedAt: now.Add(-2 * time.Hour)}
	for name, tt := range map[string]struct {
		name, notes string
		at          time.Time
		want        error
	}{
		"now":           {"Kim", "", now, nil},
		"clock skew":    {"Kim", "", now.Add(4 * time.Minute), nil},
		"future":        {"Kim", "", now.Add(time.Hour), ErrInvalidDeliveryTime},
		"wrong year":    {"Kim", "", now.AddDate(-1, 0, 0), ErrInvalidDeliveryTime},
		"no recipient":  {"", "", now, ErrMissingRecipient},
		"long name":     {strings.Repeat("ä", 256), "", now, ErrMissingRecipient},
		"longest name":  {strings.Repeat("ä", 255), "", now, nil},
		"long remark":   {"Kim", strings.Repeat("x", 2001), now, ErrTextTooLong},
		"before depart": {"Kim", "", start.Add(-time.Hour), nil},
	} {
		t.Run(name, func(t *testing.T) {
			proof := &DeliveryProof{RecipientName: tt.name, Notes: tt.notes, DeliveredAt: tt.at, SignaturePNG: []byte{1}}
			if err := proof.Validate(order, now); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}
