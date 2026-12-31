package httphandler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/domain"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

func (h *AuthHandler) resolveRecoveryTenant(r *http.Request, slug string) (uuid.UUID, bool, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tenant, err := h.tenantRepo.GetBySlug(ctx, slug)
	if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, domain.ErrTenantNotFound) {
		return uuid.Nil, false, nil
	}
	if err != nil || tenant == nil {
		return uuid.Nil, false, domain.ErrRecoveryUnavailable
	}
	if !tenant.IsActive {
		return uuid.Nil, false, nil
	}
	return tenant.ID, true, nil
}

func decodeRecoveryBody(r *http.Request, target any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(raw) > 4096 {
		return errors.New("recovery request exceeds body limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("a single JSON object is required")
	}
	return nil
}

func validateForgotBody(r *http.Request, body *forgotPasswordBody) bool {
	body.Email = strings.TrimSpace(body.Email)
	body.TenantSlug = strings.TrimSpace(body.TenantSlug)
	if body.TenantSlug == "" {
		body.TenantSlug = strings.TrimSpace(r.Header.Get("X-Tenant-Slug"))
	}
	if len(body.Email) > 254 || body.TenantSlug == "" || len(body.TenantSlug) > 100 {
		return false
	}
	address, err := mail.ParseAddress(body.Email)
	if err != nil || address.Address != body.Email {
		return false
	}
	for _, char := range body.TenantSlug {
		if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' || char == '_') {
			return false
		}
	}
	return true
}
