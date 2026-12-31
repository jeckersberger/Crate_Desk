package application

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

func deliveryInput(t *testing.T) DeliveryInput {
	t.Helper()
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, image.NewGray(image.Rect(0, 0, 50, 20))); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	return DeliveryInput{RecipientName: " Kim Kunde ", DeliveredAt: &now, Signature: base64.StdEncoding.EncodeToString(buffer.Bytes())}
}

func TestOrderService_RecordDelivery(t *testing.T) {
	start, end := 100, 150
	f := newOrderFixture(domain.StatusInTransit)
	in := deliveryInput(t)
	in.KmStart, in.KmEnd = &start, &end
	if _, err := f.service.RecordDelivery(trCtx, f.stored.ID, trTenantID, trActor, in); err != nil {
		t.Fatal(err)
	}
	if f.stored.Status != domain.StatusDelivered || *f.stored.KmEnd != end {
		t.Fatalf("tour must be delivered: %+v", f.stored)
	}
	if p := f.proofs.stored; p == nil || p.RecipientName != "Kim Kunde" || p.RecordedBy != trActor.ID || p.TenantID != trTenantID || p.OrderID != f.stored.ID {
		t.Fatalf("proof not stored: %+v", p)
	}
	if e := f.events.events; len(e) != 2 || e[0].Kind != domain.EventStatus || e[1].Kind != domain.EventProof {
		t.Fatalf("log incomplete: %+v", e)
	}

	// Adding the proof later leaves the status alone.
	f = newOrderFixture(domain.StatusCompleted)
	if _, err := f.service.RecordDelivery(trCtx, f.stored.ID, trTenantID, trActor, deliveryInput(t)); err != nil || f.stored.Status != domain.StatusCompleted {
		t.Fatalf("later proof: %v %+v", err, f.stored)
	}
	f = newOrderFixture(domain.StatusDelivered)
	_, err := f.service.RecordDelivery(trCtx, f.stored.ID, trTenantID, trActor, in)
	wantError(t, err, domain.ErrProofMileage)
	f.stored.HasDeliveryProof = true
	_, err = f.service.RecordDelivery(trCtx, f.stored.ID, trTenantID, trActor, deliveryInput(t))
	wantError(t, err, domain.ErrProofExists)
	for _, status := range []string{domain.StatusPlanned, domain.StatusLoading, domain.StatusCancelled} {
		f = newOrderFixture(status)
		_, err = f.service.RecordDelivery(trCtx, f.stored.ID, trTenantID, trActor, deliveryInput(t))
		wantError(t, err, domain.ErrProofNotAllowed)
	}
	in = deliveryInput(t)
	in.DeliveredAt = nil
	_, err = f.service.RecordDelivery(trCtx, f.stored.ID, trTenantID, trActor, in)
	wantError(t, err, domain.ErrInvalidDeliveryTime)
	if f.proofs.stored != nil || len(f.events.events) != 0 {
		t.Fatal("rejected proof must not store anything")
	}
}

func TestOrderService_ImportItems(t *testing.T) {
	f := newOrderFixture(domain.StatusPlanned)
	loaded := &domain.TransportItem{ID: uuid.New(), EquipmentID: uuid.New(), Quantity: 7}
	f.items.listByOrderFn = func(context.Context, uuid.UUID, uuid.UUID) ([]*domain.TransportItem, error) {
		return []*domain.TransportItem{loaded}, nil
	}
	weight, other := 12.5, uuid.New()
	result, err := f.service.ImportItems(trCtx, f.stored.ID, trTenantID, ImportInput{Items: []ItemInput{
		{EquipmentID: loaded.EquipmentID, Quantity: 2}, {EquipmentID: other, Quantity: 3, WeightKg: &weight},
	}})
	if err != nil || len(result.Added) != 1 || result.Added[0].EquipmentID != other || result.Added[0].Quantity != 3 {
		t.Fatalf("added: %+v %v", result, err)
	}
	if len(result.Existing) != 1 || result.Existing[0].Quantity != 7 {
		t.Fatalf("loaded positions stay untouched: %+v", result.Existing)
	}
	for name, items := range map[string][]ItemInput{
		"empty": nil, "too many": make([]ItemInput, 501), "twice": {{EquipmentID: other}, {EquipmentID: other}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.service.ImportItems(trCtx, f.stored.ID, trTenantID, ImportInput{Items: items})
			wantError(t, err, domain.ErrInvalidImport)
		})
	}
	_, err = f.service.ImportItems(trCtx, f.stored.ID, trTenantID, ImportInput{Items: []ItemInput{{EquipmentID: other, Quantity: -1}}})
	wantError(t, err, domain.ErrInvalidItem)
	f = newOrderFixture(domain.StatusInTransit)
	_, err = f.service.ImportItems(trCtx, f.stored.ID, trTenantID, ImportInput{Items: []ItemInput{{EquipmentID: other}}})
	wantError(t, err, domain.ErrOrderLocked)
}
