package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestComputeChecksum_CoversEveryField(t *testing.T) {
	user, entity := uuid.New(), uuid.New()
	base := func() *AuditLog {
		return &AuditLog{ID: uuid.UUID{1}, TenantID: uuid.UUID{2}, UserID: &user, Action: "update", EntityType: "project", EntityID: &entity,
			Step: "status", Details: map[string]string{"label": "A", "status": "active"}, CreatedAt: time.Unix(1700000000, 123000), PrevChecksum: "abc"}
	}
	reference := base().ComputeChecksum()
	if other := base(); other.ComputeChecksum() != reference {
		t.Fatal("the checksum must be reproducible")
	}
	stranger := uuid.New()
	for name, change := range map[string]func(*AuditLog){
		"id": func(e *AuditLog) { e.ID = uuid.UUID{9} }, "tenant": func(e *AuditLog) { e.TenantID = uuid.UUID{9} },
		"user": func(e *AuditLog) { e.UserID = &stranger }, "no user": func(e *AuditLog) { e.UserID = nil },
		"action": func(e *AuditLog) { e.Action = "delete" }, "type": func(e *AuditLog) { e.EntityType = "invoice" },
		"entity": func(e *AuditLog) { e.EntityID = &stranger }, "step": func(e *AuditLog) { e.Step = "" },
		"details": func(e *AuditLog) { e.Details["label"] = "B" }, "time": func(e *AuditLog) { e.CreatedAt = e.CreatedAt.Add(time.Microsecond) },
		"previous": func(e *AuditLog) { e.PrevChecksum = "abd" },
	} {
		entry := base()
		change(entry)
		if entry.ComputeChecksum() == reference {
			t.Errorf("changing %s must change the checksum", name)
		}
	}
}
