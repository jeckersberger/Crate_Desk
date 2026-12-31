// Package personaldata enthält, was die Dienste beim Anonymisieren einer Person gemeinsam
// brauchen: wer gemeint ist, was dem entgegensteht und was entfernt wird oder bleibt.
package personaldata

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
)

// FormerPerson ersetzt Namen von Benutzern in Vermerken.
const FormerPerson = "Ehemalige Person"

// Subject nennt die betroffene Person: einen Kunden, einen Ansprechpartner dieses Kunden
// (Contact) oder einen Benutzer.
type Subject struct {
	CustomerID *uuid.UUID `json:"customer_id,omitempty"`
	UserID     *uuid.UUID `json:"user_id,omitempty"`
	Contact    *Contact   `json:"contact,omitempty"`
}

// Contact beschreibt einen Ansprechpartner so, wie er in Projekten steht.
type Contact struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (s Subject) valid() bool {
	if s.UserID != nil {
		return s.CustomerID == nil && s.Contact == nil
	}
	return s.CustomerID != nil && (s.Contact == nil || strings.TrimSpace(s.Contact.Name) != "")
}

// Item ist ein offener Vorgang, der das Anonymisieren verhindert.
type Item struct {
	Kind   string    `json:"kind"`
	ID     uuid.UUID `json:"id"`
	Label  string    `json:"label" translate:"true"`
	Reason string    `json:"reason" translate:"true"`
}

// Overview ist die Vorschau. Die Texte sind für die Oberfläche bestimmt.
type Overview struct {
	Open    []Item   `json:"open"`
	Removes []string `json:"removes" translate:"true"`
	Keeps   []string `json:"keeps" translate:"true"`
}

// Add hängt die Vorschau eines weiteren Dienstes an.
func (o *Overview) Add(other Overview) {
	o.Open = append(o.Open, other.Open...)
	o.Removes = append(o.Removes, other.Removes...)
	o.Keeps = append(o.Keeps, other.Keeps...)
}

// Normalize sorgt für leere Listen statt null.
func (o *Overview) Normalize() *Overview {
	if o.Open == nil {
		o.Open = []Item{}
	}
	if o.Removes == nil {
		o.Removes = []string{}
	}
	if o.Keeps == nil {
		o.Keeps = []string{}
	}
	return o
}

var (
	ErrOpenItems = errors.New("OPEN_ITEMS",
		"Es gibt noch offene Vorgänge. Bitte zuerst abschließen; die Vorschau zeigt, welche.", http.StatusConflict)
	ErrNameMismatch = errors.New("NAME_MISMATCH", "Der eingegebene Name stimmt nicht überein.", http.StatusBadRequest)
	ErrAlreadyDone  = errors.New("ALREADY_ANONYMIZED", "Die Personendaten wurden schon entfernt.", http.StatusConflict)
)

// SameName vergleicht den eingetippten Namen; nur Leerraum zählt nicht.
func SameName(typed, name string) bool {
	typed = strings.Join(strings.Fields(typed), " ")
	return typed != "" && typed == strings.Join(strings.Fields(name), " ")
}

// Store ist der Bestand eines Dienstes. Anonymize muss wiederholbar sein und offene
// Vorgänge in derselben Transaktion noch einmal ausschließen.
type Store interface {
	Preview(ctx context.Context, tenantID uuid.UUID, subject Subject) (Overview, error)
	Anonymize(ctx context.Context, tenantID uuid.UUID, subject Subject) error
}

// Routes stellt den Bestand den anderen Diensten bereit, nur für Administratoren.
// Die Person steht im Rumpf und damit in keinem Zugriffsprotokoll.
func Routes(prefix string, store Store) func(chi.Router) {
	return func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireRole("admin"))
			r.Post(prefix+"/personal-data/preview", serve(func(ctx context.Context, tenantID uuid.UUID, subject Subject) (any, error) {
				overview, err := store.Preview(ctx, tenantID, subject)
				return overview.Normalize(), err
			}))
			r.Post(prefix+"/personal-data/anonymize", serve(func(ctx context.Context, tenantID uuid.UUID, subject Subject) (any, error) {
				return nil, store.Anonymize(ctx, tenantID, subject)
			}))
		})
	}
}

func serve(run func(ctx context.Context, tenantID uuid.UUID, subject Subject) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		claims := middleware.GetClaims(r.Context())
		if claims == nil {
			errors.HandleError(w, errors.ErrUnauthorized)
			return
		}
		var subject Subject
		if json.NewDecoder(r.Body).Decode(&subject) != nil || !subject.valid() {
			errors.HandleError(w, errors.ErrBadRequest)
			return
		}
		result, err := run(r.Context(), claims.TenantID, subject)
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		if result == nil {
			response.NoContent(w)
			return
		}
		response.Success(w, result)
	}
}
