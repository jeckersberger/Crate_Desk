package application

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/audit/internal/domain"
)

// maxEventAge bounds the reported time; deliveries are retried for seconds, not hours.
const maxEventAge = time.Hour

var (
	knownActions      = map[string]bool{"create": true, "update": true, "delete": true, "execute": true, "login": true}
	entityTypePattern = regexp.MustCompile(`^[a-z0-9-]{1,100}$`)
)

// AppendRequest is an event reported by another service for the signed-in user.
type AppendRequest struct {
	ID         uuid.UUID         `json:"id"`
	Action     string            `json:"action"`
	EntityType string            `json:"entity_type"`
	EntityID   *uuid.UUID        `json:"entity_id"`
	Step       string            `json:"step"`
	Details    map[string]string `json:"details"`
	OccurredAt time.Time         `json:"occurred_at"`
}

// VerifyResult describes a check of the whole hash chain.
type VerifyResult struct {
	Valid        bool   `json:"valid"`
	CheckedFrom  int64  `json:"checked_from"`
	CheckedTo    int64  `json:"checked_to"`
	TotalChecked int64  `json:"total_checked"`
	FirstBroken  *int64 `json:"first_broken,omitempty"`
}

type AuditLogService struct {
	repo   domain.AuditLogRepository
	logger zerolog.Logger
	now    func() time.Time
}

func NewAuditLogService(repo domain.AuditLogRepository, logger zerolog.Logger) *AuditLogService {
	return &AuditLogService{repo: repo, logger: logger.With().Str("service", "audit_log").Logger(), now: time.Now}
}

// Append stores an event of the given user.
func (s *AuditLogService) Append(ctx context.Context, tenantID, userID uuid.UUID, req AppendRequest) error {
	if req.ID == uuid.Nil || !knownActions[req.Action] || !entityTypePattern.MatchString(req.EntityType) || len([]rune(req.Step)) > 100 || len(req.Details) > 10 {
		return errors.Wrap(errors.ErrBadRequest, "Ungültiges Protokollereignis")
	}
	for key, value := range req.Details {
		if len(key) > 50 || len([]rune(value)) > 500 || strings.ContainsRune(value, 0) {
			return errors.Wrap(errors.ErrBadRequest, "Ungültige Angaben im Protokollereignis")
		}
	}
	now := s.now()
	occurred := req.OccurredAt
	if occurred.After(now) || now.Sub(occurred) > maxEventAge {
		occurred = now
	}
	return s.repo.Append(ctx, &domain.AuditLog{
		ID: req.ID, TenantID: tenantID, UserID: &userID, Action: req.Action, EntityType: req.EntityType, EntityID: req.EntityID,
		Step: req.Step, Details: req.Details, CreatedAt: occurred.UTC().Truncate(time.Microsecond), // precision of the database
	})
}

func (s *AuditLogService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.AuditLog, error) {
	return s.repo.GetByID(ctx, id, tenantID)
}

func (s *AuditLogService) List(ctx context.Context, tenantID uuid.UUID, filter domain.AuditLogFilter) ([]*domain.AuditLog, int64, error) {
	return s.repo.List(ctx, tenantID, filter)
}

// Verify recomputes the chain of a tenant from its first entry.
func (s *AuditLogService) Verify(ctx context.Context, tenantID uuid.UUID) (*VerifyResult, error) {
	result := &VerifyResult{Valid: true}
	previous := ""
	err := s.repo.Each(ctx, tenantID, domain.AuditLogFilter{}, true, func(entry *domain.AuditLog) error {
		if result.TotalChecked == 0 {
			result.CheckedFrom = entry.SequenceNumber
		}
		result.TotalChecked++
		result.CheckedTo = entry.SequenceNumber
		if result.Valid && (entry.PrevChecksum != previous || entry.Checksum != entry.ComputeChecksum()) {
			broken := entry.SequenceNumber
			result.Valid, result.FirstBroken = false, &broken
		}
		previous = entry.Checksum
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("verify audit chain: %w", err)
	}
	return result, nil
}

// ExportCSV writes the matching entries in chain order.
func (s *AuditLogService) ExportCSV(ctx context.Context, tenantID uuid.UUID, filter domain.AuditLogFilter, w io.Writer) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"sequence_number", "created_at", "user_id", "action", "entity_type", "entity_id", "step", "label", "status", "id", "checksum", "prev_checksum"}); err != nil {
		return err
	}
	optional := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return id.String()
	}
	err := s.repo.Each(ctx, tenantID, filter, false, func(e *domain.AuditLog) error {
		return out.Write([]string{strconv.FormatInt(e.SequenceNumber, 10), e.CreatedAt.UTC().Format(time.RFC3339Nano), optional(e.UserID), e.Action, e.EntityType,
			optional(e.EntityID), plainCell(e.Step), plainCell(e.Details["label"]), plainCell(e.Details["status"]), e.ID.String(), e.Checksum, e.PrevChecksum})
	})
	if err != nil {
		return fmt.Errorf("export audit log: %w", err)
	}
	out.Flush()
	return out.Error()
}

// plainCell keeps spreadsheet programs from running a text as a formula.
func plainCell(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}
