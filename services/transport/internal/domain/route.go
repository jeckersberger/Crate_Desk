package domain

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

var (
	ErrRouteNotConfigured = conflict("Die Routenplanung ist noch nicht eingerichtet. Kilometer bitte von Hand eintragen")
	ErrRouteAddress       = invalid("Bitte Start und Ziel mit Ort angeben (höchstens 300 Zeichen)")
	ErrRouteKeyFormat     = invalid("Der Schlüssel hat nicht das erwartete Format")
	ErrRouteKeyRejected   = invalid("Der Routendienst nimmt den Schlüssel nicht an")
	ErrRouteStartUnknown  = invalid("Die Startadresse wurde nicht gefunden")
	ErrRouteTargetUnknown = invalid("Die Zieladresse wurde nicht gefunden")
	ErrNoRoute            = invalid("Zwischen diesen Adressen wurde keine Straßenverbindung gefunden")
	ErrRouteLimit         = apperrors.New("ROUTE_UNAVAILABLE", "Das Tageskontingent des Routendienstes ist verbraucht. Kilometer bitte von Hand eintragen", http.StatusServiceUnavailable)
	ErrRouteUnavailable   = apperrors.New("ROUTE_UNAVAILABLE", "Der Routendienst antwortet nicht. Bitte später erneut versuchen oder die Kilometer von Hand eintragen", http.StatusServiceUnavailable)
	ErrRouteNoStorage     = apperrors.New("ROUTE_UNAVAILABLE", "Der Schlüssel kann nicht sicher gespeichert werden: Auf diesem Server fehlt SMTP_ENCRYPTION_KEY", http.StatusServiceUnavailable)
)

// Place is what the route service understood by an address.
type Place struct {
	Label string `json:"label"`
	// Exact is false when only the town or something similar was found.
	Exact bool    `json:"exact"`
	Lat   float64 `json:"-"`
	Lon   float64 `json:"-"`
}

// Route is a planned drive, one way.
type Route struct {
	From       Place   `json:"from"`
	To         Place   `json:"to"`
	DistanceKm float64 `json:"distance_km"`
	Minutes    int     `json:"minutes"`
}

// RoutePlanner is the external route service, used with the company's own key.
type RoutePlanner interface {
	Plan(ctx context.Context, key, from, to string, truck bool) (*Route, error)
	// Check verifies that the service accepts the key.
	Check(ctx context.Context, key string) error
}

// RouteAccessRepository stores the encrypted key of a company; nil means none.
type RouteAccessRepository interface {
	Get(ctx context.Context, tenantID uuid.UUID) ([]byte, error)
	Save(ctx context.Context, tenantID uuid.UUID, sealed []byte) error
	Delete(ctx context.Context, tenantID uuid.UUID) error
}

// Vault encrypts secrets for one company.
type Vault interface {
	Seal(tenant uuid.UUID, purpose string, plaintext []byte) ([]byte, error)
	Open(tenant uuid.UUID, purpose string, sealed []byte) ([]byte, error)
}
