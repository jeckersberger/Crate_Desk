package httphandler

import (
	"encoding/base64"
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
)

type EmailHandler struct {
	emailService *application.EmailService
	logger       zerolog.Logger
}

func NewEmailHandler(emailService *application.EmailService, logger zerolog.Logger) *EmailHandler {
	return &EmailHandler{
		emailService: emailService,
		logger:       logger.With().Str("handler", "email").Logger(),
	}
}

type SendEmailRequest struct {
	To          string `json:"to"`
	Subject     string `json:"subject"`
	HTMLBody    string `json:"html_body"`
	Attachments []struct {
		Filename string `json:"filename"`
		Data     string `json:"data"` // base64 encoded
		MimeType string `json:"mime_type"`
	} `json:"attachments,omitempty"`
}

func (h *EmailHandler) Send(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	var req SendEmailRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if stderrors.As(err, &tooLarge) {
			response.Error(w, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", "Die E-Mail ist mit Anhängen größer als 18 MB. Bitte die Anhänge verkleinern.")
			return
		}
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ungültiger Request"))
		return
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		errors.HandleError(w, errors.ErrBadRequest)
		return
	}

	if req.To == "" || req.Subject == "" {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Empfänger und Betreff sind erforderlich"))
		return
	}

	sendReq := application.SendRequest{
		To:       req.To,
		Subject:  req.Subject,
		HTMLBody: req.HTMLBody,
	}

	if len(req.Attachments) > 10 {
		errors.HandleError(w, errors.ErrBadRequest)
		return
	}
	for _, a := range req.Attachments {
		data, err := base64.StdEncoding.Strict().DecodeString(a.Data)
		if err != nil {
			errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Ein Anhang ist fehlerhaft. Bitte die Datei erneut anhängen."))
			return
		}
		sendReq.Attachments = append(sendReq.Attachments, application.EmailAttachment{Filename: a.Filename, Data: data, MimeType: a.MimeType})
	}
	out := h.emailService.Send(r.Context(), claims.TenantID, sendReq)
	if out.Status != "accepted" {
		status := http.StatusBadGateway
		if out.Code == "invalid_message" {
			status = http.StatusBadRequest
		}
		response.Error(w, status, out.Code, "Der Mailserver hat den Versand nicht bestätigt (Status: "+out.Status+"). Bitte die E-Mail-Einstellungen prüfen.")
		return
	}
	response.Success(w, map[string]string{"status": "accepted", "to": req.To, "code": out.Code})
}

// SendInternal sends an automatic mail for another service, for example to a
// customer of the web shop. The outcome decides whether the caller may repeat it.
func (h *EmailHandler) SendInternal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		TenantID uuid.UUID `json:"tenant_id"`
		To       string    `json:"to"`
		Subject  string    `json:"subject"`
		HTMLBody string    `json:"html_body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TenantID == uuid.Nil || req.To == "" || req.Subject == "" || req.HTMLBody == "" {
		errors.HandleError(w, errors.ErrBadRequest)
		return
	}
	response.Success(w, h.emailService.Send(r.Context(), req.TenantID, application.SendRequest{To: req.To, Subject: req.Subject, HTMLBody: req.HTMLBody}))
}

// Status returns whether SMTP is configured.
func (h *EmailHandler) Status(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	response.Success(w, map[string]bool{"configured": h.emailService.IsConfigured(r.Context(), claims.TenantID)})
}
