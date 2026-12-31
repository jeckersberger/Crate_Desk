package application

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

func sameLocation(a, b *uuid.UUID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func caseProofMatches(r *rental.CaseDispatchReceipt) bool {
	if r == nil || r.ManifestJSON == "" {
		return false
	}
	digest := sha256.Sum256([]byte(r.ManifestJSON))
	if hex.EncodeToString(digest[:]) != r.SHA256 {
		return false
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return false
	}
	var actual, manifest map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&actual) != nil {
		return false
	}
	d = json.NewDecoder(bytes.NewReader([]byte(r.ManifestJSON)))
	d.UseNumber()
	if d.Decode(&manifest) != nil || manifest == nil {
		return false
	}
	delete(actual, "sha256")
	delete(actual, "manifest_json")
	return reflect.DeepEqual(actual, manifest)
}

func validateCaseCommandReceipt(r *rental.CaseDispatchReceipt, tenant, actor, target uuid.UUID, c rental.CaseDispatchCommand) error {
	if !caseProofMatches(r) || r.TenantID != tenant || r.ActorID != actor || r.OperationID != c.OperationID || r.Action != c.Action || r.AcceptedAt.IsZero() || r.Dispatch == nil {
		return invalidCaseReceipt()
	}
	d := r.Dispatch
	if d.ID != target || d.TenantID != tenant || d.CaseID == uuid.Nil || d.ProjectID == uuid.Nil || d.Revision != c.ExpectedRevision+1 || d.Snapshot.Case.ID != d.CaseID || d.Policy.CaseID != d.CaseID || d.Policy.TenantID != tenant {
		return invalidCaseReceipt()
	}
	if c.Action == "checkout" {
		if d.Status != "checked_out" || d.Check == nil || c.CheckID == nil || d.Check.ID != *c.CheckID || d.Check.SHA256 != c.CheckSHA256 || !d.Check.Eligible || len(r.Movements) != len(d.Lines) || len(d.Lines) == 0 {
			return invalidCaseReceipt()
		}
		lines := map[uuid.UUID]rental.CaseDispatchLine{}
		for _, line := range d.Lines {
			lines[line.EquipmentID] = line
		}
		for _, m := range r.Movements {
			l, ok := lines[m.EquipmentID]
			if !ok || m.Quantity != l.Quantity || m.Result.Allocation.ID != l.AllocationID || !sameLocation(m.Result.FromLocationID, l.FromLocationID) {
				return invalidCaseReceipt()
			}
		}
	} else {
		if d.Status != "checked_out" && d.Status != "returned" || len(r.Movements) != len(c.Returns) || c.ContainerReturned != nil && *c.ContainerReturned && !d.ContainerReturned {
			return invalidCaseReceipt()
		}
		returns := map[uuid.UUID]rental.CaseDispatchReturn{}
		for _, line := range c.Returns {
			returns[line.EquipmentID] = line
		}
		for _, m := range r.Movements {
			l, ok := returns[m.EquipmentID]
			if !ok || m.Quantity != l.Quantity || m.Disposition != l.Disposition || !sameLocation(m.Result.ToLocationID, l.ToLocationID) {
				return invalidCaseReceipt()
			}
		}
	}
	return nil
}

func caseReceiptEvents(r *rental.CaseDispatchReceipt) ([]*domain.ScanEvent, error) {
	if r == nil || r.Dispatch == nil || !caseMovementAction(r.Action) || len(r.Movements) > 500 {
		return nil, invalidCaseReceipt()
	}
	d := r.Dispatch
	action := domain.ActionCheckout
	if r.Action == "return" {
		action = domain.ActionCheckin
	}
	seen := map[uuid.UUID]bool{}
	events := make([]*domain.ScanEvent, 0, len(r.Movements))
	for _, m := range r.Movements {
		result := m.Result
		if m.EquipmentID == uuid.Nil || seen[m.EquipmentID] || m.Quantity < 1 || m.Quantity > 2147483647 || result.OperationID != uuid.NewSHA1(r.OperationID, []byte("case-movement:"+m.EquipmentID.String())) || result.Allocation.ID == uuid.Nil || result.Allocation.EquipmentID != m.EquipmentID || result.Allocation.ProjectID != d.ProjectID || result.Action != action || !result.AcceptedAt.Equal(r.AcceptedAt) || result.StockRevision < 1 || result.StockRevision != m.After.StockRevision || m.Before.EquipmentID != m.EquipmentID || m.After.EquipmentID != m.EquipmentID {
			return nil, invalidCaseReceipt()
		}
		if action == domain.ActionCheckin && m.Disposition != rental.Serviceable && m.Disposition != rental.Damaged || action == domain.ActionCheckout && m.Disposition != "" {
			return nil, invalidCaseReceipt()
		}
		seen[m.EquipmentID] = true
		ref := &domain.CaseReference{DispatchID: d.ID, CaseID: d.CaseID, OperationID: r.OperationID, ReceiptSHA256: r.SHA256, PolicyRevision: d.Policy.Revision}
		if d.Check != nil {
			id := d.Check.ID
			ref.CheckID = &id
			ref.CheckSHA256 = d.Check.SHA256
		}
		equipment, project, allocation := m.EquipmentID, d.ProjectID, result.Allocation.ID
		location := result.FromLocationID
		if action == domain.ActionCheckin {
			location = result.ToLocationID
		}
		event := &domain.ScanEvent{ID: result.OperationID, TenantID: r.TenantID, UserID: r.ActorID, EquipmentID: &equipment, ProjectID: &project, AllocationID: &allocation, Quantity: int(m.Quantity), Action: action, Disposition: m.Disposition, LocationID: location, FromLocationID: result.FromLocationID, ToLocationID: result.ToLocationID, SourceUnassigned: action == domain.ActionCheckout && result.FromLocationID == nil, StockRevision: result.StockRevision, Timestamp: r.AcceptedAt, SyncedAt: r.AcceptedAt, CaseReference: ref}
		events = append(events, event)
	}
	return events, nil
}
