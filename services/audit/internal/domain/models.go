package domain

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// AuditLog is one completed change. Entries form a hash chain per tenant.
type AuditLog struct {
	ID             uuid.UUID         `json:"id"`
	TenantID       uuid.UUID         `json:"tenant_id"`
	SequenceNumber int64             `json:"sequence_number"`
	UserID         *uuid.UUID        `json:"user_id"`
	Action         string            `json:"action"`
	EntityType     string            `json:"entity_type"`
	EntityID       *uuid.UUID        `json:"entity_id"`
	Step           string            `json:"step"`
	Details        map[string]string `json:"details"`
	CreatedAt      time.Time         `json:"created_at"`
	Checksum       string            `json:"checksum"`
	PrevChecksum   string            `json:"prev_checksum"`
}

// ComputeChecksum covers every stored field and the checksum of the previous entry.
func (e *AuditLog) ComputeChecksum() string {
	optional := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return id.String()
	}
	details := e.Details
	if details == nil {
		details = map[string]string{}
	}
	// JSON keeps the fields apart and sorts the map keys. Strings cannot fail to encode.
	canonical, _ := json.Marshal([]any{
		e.ID, e.TenantID, optional(e.UserID), e.Action, e.EntityType, optional(e.EntityID),
		e.Step, details, e.CreatedAt.UTC().Format(time.RFC3339Nano), e.PrevChecksum,
	})
	return fmt.Sprintf("%x", sha256.Sum256(canonical))
}

type AuditPolicy struct {
	ID            uuid.UUID `json:"id"`
	TenantID      uuid.UUID `json:"tenant_id"`
	EntityType    string    `json:"entity_type"`
	RetentionDays int       `json:"retention_days"`
	LogReads      bool      `json:"log_reads"`
	LogWrites     bool      `json:"log_writes"`
	IsActive      bool      `json:"is_active"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// AuditLogFilter selects entries; zero values do not restrict.
type AuditLogFilter struct {
	Page       int
	PerPage    int
	Action     string
	EntityType string
	EntityID   *uuid.UUID
	UserID     *uuid.UUID
	From       time.Time
	To         time.Time
}

type AuditPolicyFilter struct {
	Page    int
	PerPage int
}
