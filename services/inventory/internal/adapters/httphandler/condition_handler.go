package httphandler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// ConditionStore keeps meter readings and what waits to be cleaned.
type ConditionStore interface {
	Readings(ctx context.Context, tenant, equipment uuid.UUID) (*domain.EquipmentReadings, error)
	ProjectReadings(ctx context.Context, tenant, project uuid.UUID) ([]domain.ReadingDevice, error)
	AddReading(ctx context.Context, tenant, actor, equipment uuid.UUID, in domain.ReadingRequest) (*domain.Reading, error)
	OpenCleaning(ctx context.Context, tenant uuid.UUID, equipment *uuid.UUID) ([]domain.Cleaning, error)
	SetCleaned(ctx context.Context, tenant, actor, id uuid.UUID, cleaned int) (*domain.Cleaning, error)
}

// registerCondition adds the routes; writing needs the same roles as a booking.
func registerCondition(r chi.Router, store ConditionStore) {
	read := func(call func(r *http.Request, tenant uuid.UUID) (any, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.GetClaims(r.Context())
			if claims == nil {
				apperrors.HandleError(w, apperrors.ErrUnauthorized)
				return
			}
			result, err := call(r, claims.TenantID)
			if err != nil {
				apperrors.HandleError(w, err)
				return
			}
			response.Success(w, result)
		}
	}
	r.Get("/api/v1/equipment/{id}/readings", read(func(r *http.Request, tenant uuid.UUID) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		return store.Readings(r.Context(), tenant, id)
	}))
	r.Get("/api/v1/rental/projects/{id}/readings", read(func(r *http.Request, tenant uuid.UUID) (any, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		return store.ProjectReadings(r.Context(), tenant, id)
	}))
	r.Get("/api/v1/equipment-cleaning", read(func(r *http.Request, tenant uuid.UUID) (any, error) {
		var equipment *uuid.UUID
		if raw := r.URL.Query().Get("equipment_id"); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, apperrors.ErrBadRequest
			}
			equipment = &id
		}
		return store.OpenCleaning(r.Context(), tenant, equipment)
	}))
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireRole("admin", "manager", "user"))
		r.Post("/api/v1/equipment/{id}/readings", read(func(r *http.Request, tenant uuid.UUID) (any, error) {
			id, err := pathID(r)
			if err != nil {
				return nil, err
			}
			var in domain.ReadingRequest
			if err = strictBody(r, &in); err != nil {
				return nil, err
			}
			return store.AddReading(r.Context(), tenant, middleware.GetClaims(r.Context()).UserID, id, in)
		}))
		r.Put("/api/v1/equipment-cleaning/{id}", read(func(r *http.Request, tenant uuid.UUID) (any, error) {
			id, err := pathID(r)
			if err != nil {
				return nil, err
			}
			var in struct {
				Cleaned *int `json:"cleaned"`
			}
			if err = strictBody(r, &in); err != nil {
				return nil, err
			}
			if in.Cleaned == nil {
				return nil, apperrors.ErrBadRequest
			}
			return store.SetCleaned(r.Context(), tenant, middleware.GetClaims(r.Context()).UserID, id, *in.Cleaned)
		}))
	})
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apperrors.ErrBadRequest
	}
	return id, nil
}

func strictBody(r *http.Request, into any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(into) != nil || decoder.Decode(new(any)) != io.EOF {
		return apperrors.ErrBadRequest
	}
	return nil
}
