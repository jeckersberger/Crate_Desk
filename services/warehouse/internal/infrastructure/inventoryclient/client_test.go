package inventoryclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestPlaceStockForwardsTokenAndRejectsBadAnswers(t *testing.T) {
	place := uuid.New()
	answer, status := `{"data":{"articles":1,"quantity":4,"arriving":2}}`, 200
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			LocationIDs []uuid.UUID `json:"location_ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Method != "POST" || r.URL.Path != "/api/v1/equipment/place-stock" || r.Header.Get("Authorization") != "Bearer x" || len(body.LocationIDs) != 1 || body.LocationIDs[0] != place {
			t.Errorf("%s %s %v", r.Method, r.URL.Path, body)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer server.Close()
	client := New(server.URL + "/")
	got, err := client.PlaceStock(context.Background(), "Bearer x", []uuid.UUID{place})
	if err != nil || got.Articles != 1 || got.Quantity != 4 || got.Arriving != 2 {
		t.Fatal(got, err)
	}
	answer = `{}`
	if _, err := client.PlaceStock(context.Background(), "Bearer x", []uuid.UUID{place}); err == nil {
		t.Fatal("an empty answer must not count as an empty place")
	}
	status = 500
	if _, err := client.PlaceStock(context.Background(), "Bearer x", []uuid.UUID{place}); err == nil {
		t.Fatal("an error must not count as an empty place")
	}
}
