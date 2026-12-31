package httphandler

import (
	"net/http"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
)

const readingPath = "/api/v1/expenses/read-receipt"

// ReadingHandler liest Belege aus, ohne sie zu speichern.
type ReadingHandler struct {
	service *application.ReadingService
	logger  zerolog.Logger
}

func NewReadingHandler(service *application.ReadingService, logger zerolog.Logger) *ReadingHandler {
	return &ReadingHandler{service, logger.With().Str("handler", "receipt-reading").Logger()}
}

// Read nimmt PDF, JPEG oder PNG als multipart/form-data im Feld "file" an.
func (h *ReadingHandler) Read(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		_, content, err := readFile(r)
		if err != nil {
			return nil, err
		}
		return h.service.Read(c.Context(), c.tenantID, content)
	})
}
