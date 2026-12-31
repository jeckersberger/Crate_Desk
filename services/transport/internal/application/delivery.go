package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// DeliveryInput holds the delivery proof. Signature is a PNG image as base64.
// Odometer readings are accepted only together with the arrival itself.
type DeliveryInput struct {
	RecipientName string     `json:"recipient_name"`
	DeliveredAt   *time.Time `json:"delivered_at"`
	Notes         string     `json:"notes,omitempty"`
	Signature     string     `json:"signature"`
	KmStart       *int       `json:"km_start,omitempty"`
	KmEnd         *int       `json:"km_end,omitempty"`
}

// RecordDelivery stores the proof once. A tour still on the road is reported as
// delivered in the same transaction.
func (s *OrderService) RecordDelivery(ctx context.Context, id, tenantID uuid.UUID, actor domain.Actor, in DeliveryInput) (*domain.TransportOrder, error) {
	if in.DeliveredAt == nil {
		return nil, domain.ErrInvalidDeliveryTime
	}
	proof := &domain.DeliveryProof{
		ID: uuid.New(), TenantID: tenantID, OrderID: id, RecipientName: strings.TrimSpace(in.RecipientName),
		DeliveredAt: *in.DeliveredAt, Notes: strings.TrimSpace(in.Notes), RecordedBy: actor.ID, RecordedByEmail: actor.Email,
	}
	if err := proof.SetSignature(in.Signature); err != nil {
		return nil, err
	}
	return s.change(ctx, id, tenantID, func(ctx context.Context, order *domain.TransportOrder) error {
		if err := order.AuthorizeWork(actor); err != nil {
			return err
		}
		if err := order.AcceptsProof(); err != nil {
			return err
		}
		if err := proof.Validate(order, time.Now()); err != nil {
			return err
		}
		if err := s.arrive(ctx, order, actor, in); err != nil {
			return err
		}
		if err := s.Proofs.Create(ctx, proof); err != nil {
			return err
		}
		return s.log(ctx, order, actor, domain.OrderEvent{Kind: domain.EventProof, Note: "Empfänger: " + proof.RecipientName})
	})
}

func (s *OrderService) arrive(ctx context.Context, order *domain.TransportOrder, actor domain.Actor, in DeliveryInput) error {
	if order.Status != domain.StatusInTransit {
		if in.KmStart != nil || in.KmEnd != nil {
			return domain.ErrProofMileage
		}
		return nil
	}
	previous := order.Status
	if err := order.Transition(domain.StatusDelivered, time.Now()); err != nil {
		return err
	}
	if err := order.SetMileage(in.KmStart, in.KmEnd); err != nil {
		return err
	}
	return s.log(ctx, order, actor, domain.OrderEvent{Kind: domain.EventStatus, FromStatus: previous, ToStatus: order.Status})
}

// GetDeliveryProof returns the stored proof including the signature.
func (s *OrderService) GetDeliveryProof(ctx context.Context, id, tenantID uuid.UUID) (*domain.DeliveryProof, error) {
	proof, err := s.Proofs.GetByOrder(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get delivery proof: %w", err)
	}
	return proof, nil
}
