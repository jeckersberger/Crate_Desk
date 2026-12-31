package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"github.com/rs/zerolog"
)

const (
	lowStockInterval = 30 * time.Second
	// More shortages than this at once, for example after an import, become one message.
	lowStockSingles = 3
	lowStockNames   = 8
)

// LowStockNotifier tells admins and managers when a minimum is undershot. It
// works beside the bookings and never as part of one.
type LowStockNotifier struct {
	outbox domain.LowStockOutbox
	sender notify.Sender
	logger zerolog.Logger
}

// NewLowStockNotifier creates the worker. Without a sender shortages are only recorded.
func NewLowStockNotifier(outbox domain.LowStockOutbox, sender notify.Sender, logger zerolog.Logger) *LowStockNotifier {
	return &LowStockNotifier{outbox: outbox, sender: sender, logger: logger.With().Str("worker", "low_stock").Logger()}
}

// Run works until the context ends.
func (n *LowStockNotifier) Run(ctx context.Context) {
	ticker := time.NewTicker(lowStockInterval)
	defer ticker.Stop()
	for {
		n.Deliver(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Deliver looks for new shortages and announces everything that waits. What
// fails stays waiting and is repeated later.
func (n *LowStockNotifier) Deliver(ctx context.Context) {
	if err := n.outbox.Refresh(ctx); err != nil {
		n.logger.Error().Err(err).Msg("refresh shortages")
		return
	}
	for n.sender != nil && ctx.Err() == nil {
		alerts, err := n.outbox.Claim(ctx)
		if err != nil {
			n.logger.Error().Err(err).Msg("claim shortages")
			return
		}
		if len(alerts) == 0 {
			return
		}
		groups := [][]domain.LowStockAlert{alerts}
		if len(alerts) <= lowStockSingles {
			groups = nil
			for i := range alerts {
				groups = append(groups, alerts[i:i+1])
			}
		}
		for _, group := range groups {
			n.announce(ctx, group)
		}
	}
}

func (n *LowStockNotifier) announce(ctx context.Context, alerts []domain.LowStockAlert) {
	message := lowStockMessage(alerts)
	if err := n.sender.Send(ctx, message); err != nil {
		n.logger.Warn().Err(err).Str("tenant_id", message.TenantID.String()).Msg("low stock notification failed, will be repeated")
		return
	}
	ids := make([]uuid.UUID, len(alerts))
	for i, a := range alerts {
		ids[i] = a.ID
	}
	if err := n.outbox.MarkNotified(ctx, ids); err != nil {
		n.logger.Error().Err(err).Str("tenant_id", message.TenantID.String()).Msg("mark shortages as notified")
	}
}

func lowStockMessage(alerts []domain.LowStockAlert) notify.Message {
	first := alerts[0]
	m := notify.Message{ID: first.ID, TenantID: first.TenantID, Type: "low_stock"}
	if len(alerts) == 1 {
		place := "Im Lager"
		if first.WarehouseID != nil {
			place = "In einem Lager"
			if first.WarehouseName != "" {
				place = first.WarehouseName
			}
		}
		m.Title = shortenText("Mindestbestand unterschritten: "+first.Name, 255)
		m.Text = fmt.Sprintf("%s: noch %d %s, Mindestbestand %d. Bitte nachbestellen oder umlagern.", place, first.Quantity, first.Unit, first.MinimumStock)
		m.ReferenceID, m.ReferenceType = &first.EquipmentID, "equipment"
		return m
	}
	names, ids := []string{}, []byte{}
	seen := map[uuid.UUID]bool{}
	for _, a := range alerts {
		ids = append(ids, a.ID[:]...)
		if !seen[a.EquipmentID] {
			seen[a.EquipmentID] = true
			names = append(names, a.Name)
		}
	}
	m.ID = uuid.NewSHA1(first.TenantID, ids)
	m.Title = fmt.Sprintf("Mindestbestand unterschritten: %d Artikel", len(names))
	more := ""
	if len(names) > lowStockNames {
		more = fmt.Sprintf(" und %d weitere", len(names)-lowStockNames)
		names = names[:lowStockNames]
	}
	m.Text = strings.Join(names, ", ") + more + ". Die Übersicht steht unter Lager mit dem Filter „Unter Mindestbestand“."
	m.ReferenceType = "low_stock"
	return m
}

func shortenText(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}
