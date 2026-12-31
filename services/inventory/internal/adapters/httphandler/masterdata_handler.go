package httphandler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

type MasterdataStore interface {
	CreateEquipmentCommand(context.Context, uuid.UUID, uuid.UUID, domain.CreateEquipmentCommand) (domain.CreateEquipmentReceipt, error)
	CreateTypeCommand(context.Context, uuid.UUID, uuid.UUID, domain.CreateTypeCommand) (domain.TypeItemsReceipt, error)
	AddTypeItemsCommand(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, domain.AddTypeItemsCommand) (domain.AddTypeItemsReceipt, error)
	UpdateEquipmentMetadataCommand(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, domain.MetadataCommand) (domain.EquipmentMetadataReceipt, error)
	UpdateTypeMetadataCommand(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, domain.MetadataCommand) (domain.TypeMetadataReceipt, error)
}

type MasterdataHandler struct{ store MasterdataStore }

func NewMasterdataHandler(store MasterdataStore) *MasterdataHandler {
	return &MasterdataHandler{store: store}
}

func masterdataClaims(w http.ResponseWriter, r *http.Request) *middleware.Claims {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return nil
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return nil
	}
	return claims
}

func decodeMasterdata[T any](r *http.Request, target *T) error {
	return decodeLimited(r, target, 65536)
}

func decodeLimited[T any](r *http.Request, target *T, limit int) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(limit)+1))
	if err != nil || len(body) > limit {
		return apperrors.ErrBadRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return apperrors.ErrBadRequest
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return apperrors.ErrBadRequest
	}
	return nil
}

func checkMasterdataOperation(r *http.Request, operation uuid.UUID) error {
	if operation == uuid.Nil {
		return apperrors.Wrap(apperrors.ErrBadRequest, "operation_id ist erforderlich")
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		id, err := uuid.Parse(key)
		if err != nil || id != operation {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}

func legacyMasterdataConflict(w http.ResponseWriter, r *http.Request) {
	apperrors.HandleError(w, apperrors.Wrap(apperrors.ErrConflict, "Diesen Schreibvorgang über den entsprechenden /create-commands-, /item-commands- oder /metadata-commands-Endpunkt ausführen"))
}

func (h *MasterdataHandler) CreateEquipment(w http.ResponseWriter, r *http.Request) {
	claims := masterdataClaims(w, r)
	if claims == nil {
		return
	}
	var command domain.CreateEquipmentCommand
	if err := decodeMasterdata(r, &command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if err := checkMasterdataOperation(r, command.OperationID); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.CreateEquipmentCommand(r.Context(), claims.TenantID, claims.UserID, command)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Created(w, result)
}

func (h *MasterdataHandler) CreateType(w http.ResponseWriter, r *http.Request) {
	claims := masterdataClaims(w, r)
	if claims == nil {
		return
	}
	var command domain.CreateTypeCommand
	if err := decodeMasterdata(r, &command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if err := checkMasterdataOperation(r, command.OperationID); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.CreateTypeCommand(r.Context(), claims.TenantID, claims.UserID, command)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Created(w, result)
}

func (h *MasterdataHandler) AddTypeItems(w http.ResponseWriter, r *http.Request) {
	claims := masterdataClaims(w, r)
	if claims == nil {
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var command domain.AddTypeItemsCommand
	if err := decodeMasterdata(r, &command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if err := checkMasterdataOperation(r, command.OperationID); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.AddTypeItemsCommand(r.Context(), claims.TenantID, claims.UserID, id, command)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Created(w, result)
}

func (h *MasterdataHandler) EquipmentMetadata(w http.ResponseWriter, r *http.Request) {
	claims := masterdataClaims(w, r)
	if claims == nil {
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var command domain.MetadataCommand
	if err := decodeMasterdata(r, &command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if err := checkMasterdataOperation(r, command.OperationID); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.UpdateEquipmentMetadataCommand(r.Context(), claims.TenantID, claims.UserID, id, command)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *MasterdataHandler) TypeMetadata(w http.ResponseWriter, r *http.Request) {
	claims := masterdataClaims(w, r)
	if claims == nil {
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var command domain.MetadataCommand
	if err := decodeMasterdata(r, &command); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if err := checkMasterdataOperation(r, command.OperationID); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.UpdateTypeMetadataCommand(r.Context(), claims.TenantID, claims.UserID, id, command)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
