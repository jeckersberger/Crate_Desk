package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"github.com/rs/zerolog"
)

type shortageOutbox struct {
	batches  [][]domain.LowStockAlert
	notified []uuid.UUID
	broken   bool
}

func (o *shortageOutbox) Refresh(context.Context) error {
	if o.broken {
		return errors.New("down")
	}
	return nil
}
func (o *shortageOutbox) Claim(context.Context) ([]domain.LowStockAlert, error) {
	if len(o.batches) == 0 {
		return nil, nil
	}
	batch := o.batches[0]
	o.batches = o.batches[1:]
	return batch, nil
}
func (o *shortageOutbox) MarkNotified(_ context.Context, ids []uuid.UUID) error {
	o.notified = append(o.notified, ids...)
	return nil
}

type roleSender struct {
	sent []notify.Message
	err  error
}

func (s *roleSender) Send(_ context.Context, m notify.Message) error {
	s.sent = append(s.sent, m)
	return s.err
}

func shortage(tenant uuid.UUID, name string) domain.LowStockAlert {
	return domain.LowStockAlert{ID: uuid.New(), TenantID: tenant, EquipmentID: uuid.New(), Name: name, Unit: "Rolle", Quantity: 3, MinimumStock: 10}
}

func TestLowStockNotifier_SingleMessagesAndSummary(t *testing.T) {
	tenant, warehouse := uuid.New(), uuid.New()
	tape := shortage(tenant, "Gaffa-Tape")
	north := shortage(tenant, "Nebelfluid")
	north.WarehouseID, north.WarehouseName = &warehouse, "Außenlager Nord"
	many := make([]domain.LowStockAlert, 10)
	for i := range many {
		many[i] = shortage(tenant, "Artikel "+string(rune('A'+i)))
	}
	outbox, sender := &shortageOutbox{batches: [][]domain.LowStockAlert{{tape, north}, many}}, &roleSender{}
	NewLowStockNotifier(outbox, sender, zerolog.Nop()).Deliver(context.Background())
	if len(sender.sent) != 3 || len(outbox.notified) != 12 {
		t.Fatalf("%d messages, %d marked", len(sender.sent), len(outbox.notified))
	}
	one, two, all := sender.sent[0], sender.sent[1], sender.sent[2]
	if one.ID != tape.ID || one.Title != "Mindestbestand unterschritten: Gaffa-Tape" || !strings.Contains(one.Text, "Im Lager: noch 3 Rolle, Mindestbestand 10") || *one.ReferenceID != tape.EquipmentID {
		t.Fatalf("%+v", one)
	}
	if !strings.Contains(two.Text, "Außenlager Nord: noch 3") {
		t.Fatalf("%+v", two)
	}
	if all.Title != "Mindestbestand unterschritten: 10 Artikel" || !strings.Contains(all.Text, "und 2 weitere") || all.ReferenceID != nil {
		t.Fatalf("%+v", all)
	}
	if all.UserID != nil || all.Type != "low_stock" {
		t.Fatalf("%+v", all)
	}
}

func TestLowStockNotifier_FailuresStayWaiting(t *testing.T) {
	tenant := uuid.New()
	outbox, sender := &shortageOutbox{batches: [][]domain.LowStockAlert{{shortage(tenant, "A")}}}, &roleSender{err: errors.New("down")}
	NewLowStockNotifier(outbox, sender, zerolog.Nop()).Deliver(context.Background())
	if len(sender.sent) != 1 || len(outbox.notified) != 0 {
		t.Fatal("a failed message must not count as delivered")
	}
	outbox = &shortageOutbox{batches: [][]domain.LowStockAlert{{shortage(tenant, "A")}}}
	NewLowStockNotifier(outbox, nil, zerolog.Nop()).Deliver(context.Background())
	if len(outbox.batches) != 1 {
		t.Fatal("without a credential nothing may be claimed")
	}
	outbox.broken = true
	NewLowStockNotifier(outbox, sender, zerolog.Nop()).Deliver(context.Background())
	if len(outbox.batches) != 1 {
		t.Fatal("nothing may be claimed after a failed refresh")
	}
}
