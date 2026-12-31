package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/application"
)

// TransferHandler handles warehouse transfer HTTP endpoints.
type TransferHandler struct {
	transferService *application.TransferService
	logger          zerolog.Logger
}

// NewTransferHandler creates a new TransferHandler.
func NewTransferHandler(
	transferService *application.TransferService,
	logger zerolog.Logger,
) *TransferHandler {
	return &TransferHandler{
		transferService: transferService,
		logger:          logger.With().Str("handler", "transfer").Logger(),
	}
}

// List returns all transfers for the current tenant.
func (h *TransferHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	transfers, err := h.transferService.List(r.Context(), claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, transfers)
}

// Get returns a single transfer by its ID, including items.
func (h *TransferHandler) Get(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	id, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	result, err := h.transferService.GetByID(r.Context(), id, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, result)
}

// Legacy plans do not identify physical source and destination stock.
func (h *TransferHandler) Create(w http.ResponseWriter, r *http.Request) {
	rejectLegacyTransferWrite(w, r)
}

// Complete cannot turn a legacy plan into proof of physical receipt.
func (h *TransferHandler) Complete(w http.ResponseWriter, r *http.Request) {
	rejectLegacyTransferWrite(w, r)
}

func rejectLegacyTransferWrite(w http.ResponseWriter, r *http.Request) {
	if middleware.GetClaims(r.Context()) == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	errors.HandleError(w, errors.New("STOCK_TRANSFER_REQUIRED", "Dieser ältere Transferplan enthält keine verbindlichen Lagerorte. Bitte einen Lagertransfer unter /api/v1/stock-transfers anlegen. Vorhandene Pläne bleiben lesbar.", http.StatusConflict))
}
