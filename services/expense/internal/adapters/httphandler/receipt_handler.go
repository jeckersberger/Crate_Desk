package httphandler

import (
	stderrors "errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/application"
	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

// maxReceiptBody lässt neben der Datei etwas Platz für den Formularrahmen.
const maxReceiptBody = domain.MaxReceiptBytes + 64<<10

type ReceiptHandler struct {
	service *application.ReceiptService
	logger  zerolog.Logger
}

func NewReceiptHandler(service *application.ReceiptService, logger zerolog.Logger) *ReceiptHandler {
	return &ReceiptHandler{service, logger.With().Str("handler", "expense-receipt").Logger()}
}

// AddReceipt nimmt eine Datei als multipart/form-data im Feld "file" an.
func (h *ReceiptHandler) AddReceipt(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusCreated, func(c call) (any, error) {
		expenseID, err := c.id("id")
		if err != nil {
			return nil, err
		}
		name, content, err := readFile(r)
		if err != nil {
			return nil, err
		}
		return h.service.AddReceipt(c.Context(), expenseID, c.tenantID, c.userID, name, content)
	})
}

func readFile(r *http.Request) (string, []byte, error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return "", nil, errors.Wrap(errors.ErrBadRequest, "Bitte die Datei als Formular im Feld \"file\" senden.")
	}
	for {
		part, err := reader.NextPart()
		if err != nil {
			return "", nil, uploadError(err)
		}
		if part.FormName() != "file" {
			continue
		}
		content, err := io.ReadAll(io.LimitReader(part, domain.MaxReceiptBytes+1))
		if err != nil {
			return "", nil, uploadError(err)
		}
		return part.FileName(), content, nil
	}
}

func uploadError(err error) error {
	var tooLarge *http.MaxBytesError
	if stderrors.As(err, &tooLarge) {
		return errors.New("BODY_TOO_LARGE", "Die Datei darf höchstens 10 MB groß sein.", http.StatusRequestEntityTooLarge)
	}
	return errors.Wrap(errors.ErrBadRequest, "Es wurde keine vollständige Datei übertragen.")
}

func (h *ReceiptHandler) ListReceipts(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		expenseID, err := c.id("id")
		if err != nil {
			return nil, err
		}
		return h.service.ListReceipts(c.Context(), expenseID, c.tenantID)
	})
}

func (h *ReceiptHandler) Delete(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		expenseID, err := c.id("id")
		if err != nil {
			return nil, err
		}
		id, err := c.id("receiptId")
		if err != nil {
			return nil, err
		}
		return empty{}, h.service.Delete(c.Context(), id, expenseID, c.tenantID)
	})
}

// Download liefert die Datei immer als Anhang, damit der Browser sie nicht ausführt.
func (h *ReceiptHandler) Download(w http.ResponseWriter, r *http.Request) {
	serve(w, r, h.logger, http.StatusOK, func(c call) (any, error) {
		expenseID, err := c.id("id")
		if err != nil {
			return nil, err
		}
		id, err := c.id("receiptId")
		if err != nil {
			return nil, err
		}
		receipt, err := h.service.Download(c.Context(), id, expenseID, c.tenantID)
		if err != nil {
			return nil, err
		}
		return file{receipt.FileName, receipt.MimeType, receipt.Content}, nil
	})
}

type file struct {
	name, mimeType string
	content        []byte
}

func (f file) write(w http.ResponseWriter) {
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": f.name})
	if disposition == "" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", f.mimeType)
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.content)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = w.Write(f.content)
}
