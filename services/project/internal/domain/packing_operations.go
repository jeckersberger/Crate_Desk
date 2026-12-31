package domain

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

type PackingOperation struct {
	OperationID uuid.UUID
	ProjectID   uuid.UUID
	PacklistID  uuid.UUID
	ItemID      uuid.UUID
	RequestHash string
	Action      string
	Lifecycle   *rental.PackingLifecycleCommand
	Packing     *rental.PackingCommand
	Movement    *rental.Command
	Original    *PacklistItem
	Header      *Packlist
}

type PackingJournal interface {
	FindPackingOperation(context.Context, uuid.UUID, uuid.UUID) (*PackingOperation, error)
	PreparePackingOperation(context.Context, uuid.UUID, *PackingOperation) (*PackingOperation, error)
	SavePackingItem(context.Context, uuid.UUID, uuid.UUID, *PacklistItem) error
	SavePackingHeader(context.Context, *Packlist, bool) error
	FinishPackingOperation(context.Context, uuid.UUID, uuid.UUID, json.RawMessage) error
}
