package httphandler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

func (h *RentalHandler) PackingCommand(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	var c rental.PackingCommand
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	verifyPacking := func(ctx context.Context, packlist, project uuid.UUID) error {
		return h.verifyPacklist(ctx, r.Header.Get("Authorization"), claims.TenantID, packlist, project, c.Action)
	}
	result, err := h.store.ExecutePacking(r.Context(), claims.TenantID, claims.UserID, c, verify, verifyPacking)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *RentalHandler) Packing(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	project, err := uuid.Parse(r.URL.Query().Get("project_id"))
	if err != nil || project == uuid.Nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	var packlist *uuid.UUID
	if raw := r.URL.Query().Get("packlist_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || id == uuid.Nil {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
		packlist = &id
	}
	if err := h.verifyReference(r.Context(), r.Header.Get("Authorization"), claims.TenantID, "project_exists", project); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if packlist != nil {
		if err := h.verifyPacklist(r.Context(), r.Header.Get("Authorization"), claims.TenantID, *packlist, project, ""); err != nil {
			apperrors.HandleError(w, err)
			return
		}
	}
	result, err := h.store.ListPacking(r.Context(), claims.TenantID, &project, packlist)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *RentalHandler) verifyPacklist(ctx context.Context, auth string, tenant, packlist, project uuid.UUID, action string) error {
	return h.verifyPackingReference(ctx, auth, tenant, packlist, project, action, "")
}

func (h *RentalHandler) verifyPackingReference(ctx context.Context, auth string, tenant, packlist, project uuid.UUID, action, gateState string) error {
	unavailable := apperrors.New("REFERENCE_UNAVAILABLE", "Die Packlisten-Verwaltung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	if h.projectURL == "" {
		return unavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.projectURL+"/api/v1/packlists/"+packlist.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	res, err := h.client.Do(req)
	if err != nil {
		return unavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return apperrors.ErrNotFound
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return apperrors.ErrForbidden
	}
	if res.StatusCode != 200 {
		return unavailable
	}
	var envelope struct {
		Data struct {
			ID                     uuid.UUID `json:"id"`
			TenantID               uuid.UUID `json:"tenant_id"`
			ProjectID              uuid.UUID `json:"project_id"`
			Status                 string    `json:"status"`
			ReconciliationRequired bool      `json:"reconciliation_required"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope); err != nil {
		return unavailable
	}
	if envelope.Data.ID != packlist || envelope.Data.ProjectID != project || envelope.Data.TenantID != tenant {
		return apperrors.ErrNotFound
	}
	if action == rental.ClosePacking && envelope.Data.ReconciliationRequired {
		return apperrors.Wrap(apperrors.ErrConflict, "Die Packliste enthält alte Positionen ohne Zuordnung. Bitte diese zuerst klären.")
	}
	if action == rental.OpenPacking {
		if gateState == "closed" && envelope.Data.Status != "complete" {
			return apperrors.Wrap(apperrors.ErrConflict, "Die Packliste wurde zwischenzeitlich geändert. Bitte neu laden.")
		}
		return nil
	}
	if envelope.Data.Status == "complete" && action != "" {
		return apperrors.Wrap(apperrors.ErrConflict, "Die Packliste ist abgeschlossen. Bitte zuerst wieder öffnen.")
	}
	return nil
}
