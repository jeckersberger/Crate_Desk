package domain

import (
	"context"
	"github.com/google/uuid"
	"time"
)

const PhotoMaxBytes = 3 * 1024 * 1024
const PhotoMaxPerEvent = 5

type Photo struct {
	ID              uuid.UUID  `json:"id"`
	EventID         uuid.UUID  `json:"event_id"`
	TenantID        uuid.UUID  `json:"tenant_id"`
	EquipmentID     uuid.UUID  `json:"equipment_id"`
	ProjectID       uuid.UUID  `json:"project_id"`
	SessionID       *uuid.UUID `json:"session_id"`
	UploadedBy      uuid.UUID  `json:"uploaded_by"`
	SHA256          string     `json:"sha256"`
	ContentType     string     `json:"content_type"`
	ByteSize        int        `json:"byte_size"`
	Width           int        `json:"width"`
	Height          int        `json:"height"`
	CreatedAt       time.Time  `json:"created_at"`
	OccurredAt      time.Time  `json:"occurred_at"`
	ConditionRating *int       `json:"condition_rating"`
	ConditionNotes  string     `json:"condition_notes"`
	Disposition     string     `json:"disposition"`
	Quantity        int        `json:"quantity"`
	AllocationID    *uuid.UUID `json:"allocation_id"`
	// Action names the booking the photo belongs to; photos stored before it existed are returns.
	Action string `json:"action,omitempty"`
}

// AcceptsPhotos tells whether evidence may be attached: only to an issue or return that changed the stock.
func (e *ScanEvent) AcceptsPhotos() bool {
	if e.StockRevision <= 0 || e.EquipmentID == nil || *e.EquipmentID == uuid.Nil || e.ProjectID == nil || *e.ProjectID == uuid.Nil || e.Quantity < 1 {
		return false
	}
	if e.Action == ActionCheckin {
		return e.Disposition == "serviceable" || e.Disposition == "damaged"
	}
	return e.Action == ActionCheckout && e.Disposition == ""
}

type PhotoImage struct {
	Bytes         []byte
	ContentType   string
	Width, Height int
}
type PhotoFilter struct {
	EquipmentID, ProjectID *uuid.UUID
	Page, PerPage          int
}
type PhotoRepository interface {
	Put(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID, PhotoImage) (*Photo, bool, error)
	ListEvent(context.Context, uuid.UUID, uuid.UUID) ([]Photo, error)
	List(context.Context, uuid.UUID, PhotoFilter) ([]Photo, int64, error)
	Content(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*Photo, []byte, error)
}
