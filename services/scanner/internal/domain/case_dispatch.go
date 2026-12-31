package domain

import (
	"context"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

// CaseReference freezes the inventory evidence that authorized this movement.
// It is absent on legacy events so their frozen manifests remain unchanged.
type CaseReference struct {
	DispatchID     uuid.UUID  `json:"dispatch_id"`
	CaseID         uuid.UUID  `json:"case_id"`
	OperationID    uuid.UUID  `json:"operation_id"`
	ReceiptSHA256  string     `json:"receipt_sha256"`
	CheckID        *uuid.UUID `json:"check_id,omitempty"`
	CheckSHA256    string     `json:"check_sha256,omitempty"`
	PolicyRevision int64      `json:"policy_revision"`
}

type CaseDispatchResult struct {
	Receipt *rental.CaseDispatchReceipt `json:"receipt"`
	Events  []*ScanEvent                `json:"events"`
}

type CaseDispatchResolution struct {
	Resolution *rental.CaseDispatchResolution `json:"resolution"`
	Events     []*ScanEvent                   `json:"events"`
}

type CaseEventRepository interface {
	RecordCaseDispatch(context.Context, *rental.CaseDispatchReceipt, []*ScanEvent) ([]*ScanEvent, error)
}
