package domain

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

type ReservationOperation struct {
	RequestHash string
	Command     rental.RequirementCommand
	Original    Reservation
}

// ReservationJournal preparation must commit before the remote core command.
// SaveProjection participates in the project lock transaction.
type ReservationJournal interface {
	FindOperation(context.Context, uuid.UUID, uuid.UUID) (*ReservationOperation, error)
	PrepareOperation(context.Context, uuid.UUID, *ReservationOperation) (*ReservationOperation, error)
	SaveProjection(context.Context, *Reservation, *rental.RequirementResult) error
}

type ReservationHistoryGuard interface {
	RequireReservationHistoryPreserved(context.Context, uuid.UUID, uuid.UUID) error
}
