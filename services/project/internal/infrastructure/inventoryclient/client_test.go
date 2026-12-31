package inventoryclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func TestForecastIncludesPreparationTime(t *testing.T) {
	id := uuid.New()
	var ends []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			EquipmentID uuid.UUID `json:"equipment_id"`
			EndDate     string    `json:"end_date"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.EquipmentID != id || r.Header.Get("Authorization") != "Bearer x" {
			t.Error("unexpected request")
		}
		ends = append(ends, body.EndDate)
		available := 3
		if body.EndDate == "2026-05-03T16:30:00Z" {
			available = 1
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"equipment_id": id, "equipment_name": "Box", "available": available, "buffer_hours": 30}})
	}))
	defer server.Close()
	start := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	result, err := New(server.URL).Forecast(context.Background(), "Bearer x", id, start, start.Add(34*time.Hour+30*time.Minute), 2)
	if err != nil || result.Available != 1 || result.EquipmentName != "Box" || len(ends) != 2 {
		t.Fatalf("%+v %v %v", result, ends, err)
	}
}

func TestForecastNeverInventsAvailability(t *testing.T) {
	for status, want := range map[int]int{404: 404, 500: 503, 200: 503} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(`{"data":{}}`))
		}))
		_, err := New(server.URL).Forecast(context.Background(), "Bearer x", uuid.New(), time.Now(), time.Now(), 1)
		server.Close()
		var app *apperrors.AppError
		if !errors.As(err, &app) || app.HTTPStatus != want {
			t.Fatalf("%d: %v", status, err)
		}
	}
}
