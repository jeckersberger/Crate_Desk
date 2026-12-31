package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"strings"
	"time"
)

func packingHash(action string, packlist, item uuid.UUID, body any) string {
	raw, _ := json.Marshal(struct {
		Action             string
		PacklistID, ItemID uuid.UUID
		Body               any
	}{action, packlist, item, body})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func packlistID(tenant, operation uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(tenant, []byte("packlist:"+operation.String()))
}
func terminalPackingProject(p *domain.Project) bool {
	return p.Status == "completed" || p.Status == "cancelled" || p.Status == "invoiced" || p.Status == "archived"
}
func (s *PacklistService) packingLock(ctx context.Context, tenant, project uuid.UUID, fn func(context.Context, domain.PackingJournal, *domain.Project) error) error {
	locker, ok := s.projectRepo.(domain.ProjectLocker)
	if !ok {
		return packingUnavailable()
	}
	journal, ok := s.packlistRepo.(domain.PackingJournal)
	if !ok {
		return packingUnavailable()
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return locker.WithProjectLock(ctx, project, tenant, func(txctx context.Context) error {
		p, err := s.projectRepo.GetByID(txctx, project, tenant)
		if err != nil {
			return err
		}
		return fn(txctx, journal, p)
	})
}
func (s *PacklistService) CreatePackingHeader(ctx context.Context, tenant, user uuid.UUID, req CreatePacklistRequest) (*domain.Packlist, error) {
	if req.OperationID == uuid.Nil || req.ProjectID == uuid.Nil || strings.TrimSpace(req.Name) == "" {
		return nil, apperrors.ErrBadRequest
	}
	id := packlistID(tenant, req.OperationID)
	hash := packingHash("create_header", id, uuid.Nil, req)
	var result *domain.Packlist
	err := s.packingLock(ctx, tenant, req.ProjectID, func(txctx context.Context, journal domain.PackingJournal, p *domain.Project) error {
		op, err := journal.FindPackingOperation(txctx, tenant, req.OperationID)
		if err != nil {
			return err
		}
		if op != nil && op.RequestHash != hash {
			return apperrors.ErrConflict
		}
		if op == nil {
			if terminalPackingProject(p) {
				return apperrors.Wrap(apperrors.ErrConflict, "Projekt zuerst wieder öffnen")
			}
			header := &domain.Packlist{ID: id, ProjectID: req.ProjectID, TenantID: tenant, Name: req.Name, Status: "draft", CreatedBy: &user, CreatedAt: time.Now(), Revision: 1, OperationID: &req.OperationID}
			op, err = journal.PreparePackingOperation(txctx, tenant, &domain.PackingOperation{OperationID: req.OperationID, ProjectID: p.ID, PacklistID: id, Action: "create_header", RequestHash: hash, Header: header})
			if err != nil {
				return err
			}
		}
		if op.Header == nil {
			return apperrors.ErrConflict
		}
		result = op.Header
		if err := journal.SavePackingHeader(txctx, result, true); err != nil {
			return err
		}
		raw, _ := json.Marshal(result)
		return journal.FinishPackingOperation(txctx, tenant, req.OperationID, raw)
	})
	return result, err
}
func (s *PacklistService) UpdatePackingHeader(ctx context.Context, auth string, tenant, id uuid.UUID, req UpdatePacklistStatusRequest) (*domain.Packlist, error) {
	if req.OperationID == uuid.Nil || (req.Status != "draft" && req.Status != "packing" && req.Status != "complete") {
		return nil, apperrors.ErrBadRequest
	}
	header, err := s.packlistRepo.GetByID(ctx, id, tenant)
	if err != nil {
		return nil, err
	}
	if s.core == nil {
		return nil, packingUnavailable()
	}
	hash := packingHash("header_status", id, uuid.Nil, req)
	var result *domain.Packlist
	err = s.packingLock(ctx, tenant, header.ProjectID, func(txctx context.Context, journal domain.PackingJournal, p *domain.Project) error {
		fresh, err := s.packlistRepo.GetByID(txctx, id, tenant)
		if err != nil {
			return err
		}
		op, err := journal.FindPackingOperation(txctx, tenant, req.OperationID)
		if err != nil {
			return err
		}
		if op != nil && op.RequestHash != hash {
			return apperrors.ErrConflict
		}
		if op == nil {
			if terminalPackingProject(p) {
				return apperrors.Wrap(apperrors.ErrConflict, "Projekt zuerst wieder öffnen")
			}
			action := "open_packing"
			if req.Status == "complete" {
				action = "close_packing"
			}
			lifecycle := &rental.PackingLifecycleCommand{OperationID: req.OperationID, Action: action, ProjectID: p.ID, PacklistID: id}
			fresh.Status = req.Status
			fresh.Revision++
			fresh.OperationID = &req.OperationID
			op, err = journal.PreparePackingOperation(txctx, tenant, &domain.PackingOperation{OperationID: req.OperationID, ProjectID: p.ID, PacklistID: id, Action: "header_status", RequestHash: hash, Header: fresh, Lifecycle: lifecycle})
			if err != nil {
				return err
			}
		}
		if req.Status == "complete" {
			items, err := s.PackingItems(txctx, auth, tenant, id)
			if err != nil {
				return err
			}
			for _, item := range items {
				if item.ReconciliationRequired || item.Outstanding > 0 || (item.Status != "cancelled" && item.QuantityPlanned > item.QuantityReturned+item.QuantityDamaged) {
					return apperrors.Wrap(apperrors.ErrConflict, "Packliste enthält noch offenes oder nicht abgeglichenes Material")
				}
			}
		}
		if op.Header == nil || op.Lifecycle == nil {
			return apperrors.ErrConflict
		}
		current, err := s.packlistRepo.GetByID(txctx, id, tenant)
		if err != nil {
			return err
		}
		if current.Revision > op.Header.Revision || current.Revision < op.Header.Revision-1 || (current.Revision == op.Header.Revision && current.Status != op.Header.Status) {
			return apperrors.ErrConflict
		}
		if _, err := s.core.ExecutePackingLifecycle(txctx, auth, *op.Lifecycle); err != nil {
			return err
		}
		result = op.Header
		if err := journal.SavePackingHeader(txctx, result, false); err != nil {
			return err
		}
		raw, _ := json.Marshal(result)
		return journal.FinishPackingOperation(txctx, tenant, req.OperationID, raw)
	})
	return result, err
}
