package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// ReadAccess liefert je Firma einen kurzlebigen Zugang, der nur lesen darf.
type ReadAccess interface {
	ReadTokens(ctx context.Context) (map[uuid.UUID]string, error)
}

// OverdueReturns fragt die Auswertung nach Material, das zurück sein sollte.
type OverdueReturns interface {
	OverdueReturns(ctx context.Context, token string) ([]domain.OverdueReturn, error)
}

// ReturnsReminder fasst die überfälligen Rückgaben einmal am Tag zusammen.
type ReturnsReminder struct {
	access  ReadAccess
	returns OverdueReturns
}

func NewReturnsReminder(access ReadAccess, returns OverdueReturns) *ReturnsReminder {
	return &ReturnsReminder{access: access, returns: returns}
}

// Daily implements notify.Daily.
func (r *ReturnsReminder) Daily(ctx context.Context, day string) ([]notify.Message, error) {
	tokens, err := r.access.ReadTokens(ctx)
	if err != nil {
		return nil, err
	}
	var messages []notify.Message
	var failed error
	for tenant, token := range tokens {
		overdue, err := r.returns.OverdueReturns(ctx, token)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("tenant %s: %w", tenant, err))
			continue
		}
		if len(overdue) == 0 {
			continue
		}
		title, text := returnsText(overdue)
		messages = append(messages, notify.Message{ID: notify.ID(domain.PrefReturnsOverdue, tenant.String(), day), TenantID: tenant,
			Type: domain.PrefReturnsOverdue, Title: title, Text: text, ReferenceType: "overdue_returns"})
	}
	return messages, failed
}

func returnsText(overdue []domain.OverdueReturn) (title, text string) {
	var pieces int64
	projects, names := map[uuid.UUID]bool{}, []string{}
	for _, entry := range overdue {
		pieces += entry.Quantity
		if !projects[entry.ProjectID] {
			projects[entry.ProjectID] = true
			names = append(names, entry.ProjectName)
		}
	}
	title = fmt.Sprintf("Rückgabe überfällig: %d Geräte", pieces)
	if pieces == 1 {
		title = "Rückgabe überfällig: 1 Gerät"
	}
	return title, "Noch nicht zurück: " + notify.List(names, 5)
}
