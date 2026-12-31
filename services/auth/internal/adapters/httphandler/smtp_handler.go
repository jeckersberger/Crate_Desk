package httphandler

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	app "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

type SMTPHandler struct {
	service    *application.SMTPService
	credential string
}

func NewSMTPHandler(service *application.SMTPService, credential string) *SMTPHandler {
	return &SMTPHandler{service: service, credential: credential}
}
func smtpActor(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	w.Header().Set("Cache-Control", "no-store")
	c := middleware.GetClaims(r.Context())
	if c == nil {
		app.HandleError(w, app.ErrUnauthorized)
		return uuid.Nil, uuid.Nil, false
	}
	if c.Role != "admin" {
		app.HandleError(w, app.ErrForbidden)
		return uuid.Nil, uuid.Nil, false
	}
	return c.TenantID, c.UserID, true
}
func (h *SMTPHandler) Get(w http.ResponseWriter, r *http.Request) {
	tenant, _, ok := smtpActor(w, r)
	if !ok {
		return
	}
	result, err := h.service.Get(r.Context(), tenant)
	if err != nil {
		app.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *SMTPHandler) Save(w http.ResponseWriter, r *http.Request) {
	tenant, _, ok := smtpActor(w, r)
	if !ok {
		return
	}
	var cmd maildelivery.SaveConfig
	if err := decodeSMTP(w, r, &cmd, []string{"expected_revision", "host", "port", "username", "sender_name", "sender_email", "bcc_email", "tls_mode", "password_action"}); err != nil {
		app.HandleError(w, err)
		return
	}
	result, err := h.service.Save(r.Context(), tenant, cmd)
	if err != nil {
		app.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *SMTPHandler) Test(w http.ResponseWriter, r *http.Request) {
	tenant, actor, ok := smtpActor(w, r)
	if !ok {
		return
	}
	var cmd maildelivery.TestCommand
	if err := decodeSMTP(w, r, &cmd, []string{"operation_id", "expected_revision", "to"}); err != nil {
		app.HandleError(w, err)
		return
	}
	result, err := h.service.Test(r.Context(), tenant, actor, cmd)
	if err != nil {
		app.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *SMTPHandler) Internal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if len(h.credential) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Service-Credential")), []byte(h.credential)) != 1 || r.Header.Get("X-Mail-Purpose") != "notification" {
		app.HandleError(w, app.ErrUnauthorized)
		return
	}
	tenant, err := uuid.Parse(chi.URLParam(r, "tenantID"))
	if err != nil || tenant == uuid.Nil {
		app.HandleError(w, app.ErrBadRequest)
		return
	}
	c, revision, err := h.service.ConfigForTenant(r.Context(), tenant)
	if err != nil {
		app.HandleError(w, err)
		return
	}
	response.Success(w, struct {
		TenantID uuid.UUID           `json:"tenant_id"`
		Purpose  string              `json:"purpose"`
		Revision int64               `json:"revision"`
		Config   maildelivery.Config `json:"config"`
	}{tenant, "notification", revision, c})
}
func decodeSMTP(w http.ResponseWriter, r *http.Request, target any, required []string) error {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		return app.ErrBadRequest
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return app.ErrBadRequest
	}
	seen := map[string]bool{}
	for d.More() {
		token, err = d.Token()
		if err != nil {
			return app.ErrBadRequest
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return app.ErrBadRequest
		}
		seen[key] = true
		var value json.RawMessage
		if d.Decode(&value) != nil || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return app.ErrBadRequest
		}
	}
	if _, err = d.Token(); err != nil {
		return app.ErrBadRequest
	}
	if _, err = d.Token(); err != io.EOF {
		return app.ErrBadRequest
	}
	for _, key := range required {
		if !seen[key] {
			return app.ErrBadRequest
		}
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(target) != nil {
		return app.ErrBadRequest
	}
	return nil
}
