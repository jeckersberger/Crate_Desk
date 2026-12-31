package domain

import (
	"context"
	"github.com/google/uuid"
	"time"
)

type FinalizeSession struct {
	SessionType   string      `json:"session_type"`
	ProjectID     uuid.UUID   `json:"project_id"`
	EventIDs      []uuid.UUID `json:"event_ids"`
	SignatureData *string     `json:"signature_data,omitempty"`
}
type SessionProtocol struct {
	ManifestJSON    *string      `json:"manifest_json"`
	Session         *ScanSession `json:"session"`
	Events          []*ScanEvent `json:"events"`
	FinalizedAt     *time.Time   `json:"finalized_at"`
	SHA256          *string      `json:"sha256"`
	SignatureSHA256 *string      `json:"signature_sha256"`
	Photos          []Photo      `json:"photos"`
}
type SessionSummary struct {
	ID           uuid.UUID  `json:"id"`
	TenantID     uuid.UUID  `json:"tenant_id"`
	SessionType  string     `json:"session_type"`
	ProjectID    *uuid.UUID `json:"project_id"`
	StartedBy    uuid.UUID  `json:"started_by"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at"`
	ItemsCount   int        `json:"items_count"`
	Status       string     `json:"status"`
	FinalizedAt  *time.Time `json:"finalized_at"`
	SHA256       *string    `json:"sha256"`
	EventCount   int        `json:"event_count"`
	PhotoCount   int        `json:"photo_count"`
	HasSignature bool       `json:"has_signature"`
}
type SessionFilter struct {
	ProjectID     uuid.UUID
	SessionType   string
	Page, PerPage int
}
type ProtocolRepository interface {
	Finalize(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, FinalizeSession) (*SessionProtocol, bool, error)
	Protocol(context.Context, uuid.UUID, uuid.UUID) (*SessionProtocol, error)
	ListSessions(context.Context, uuid.UUID, SessionFilter) ([]SessionSummary, int64, error)
}
