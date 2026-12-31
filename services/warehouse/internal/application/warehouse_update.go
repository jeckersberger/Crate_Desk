package application

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/warehouse/internal/domain"
)

// UpdateWarehouseRequest holds optional fields for changing a warehouse.
type UpdateWarehouseRequest struct {
	Name                *string `json:"name,omitempty"`
	Code                *string `json:"code,omitempty"`
	Kind                *string `json:"kind,omitempty"`
	Address             *string `json:"address,omitempty"`
	CapacityDescription *string `json:"capacity_description,omitempty"`
	ContactName         *string `json:"contact_name,omitempty"`
	ContactPhone        *string `json:"contact_phone,omitempty"`
	ContactEmail        *string `json:"contact_email,omitempty"`
	IsActive            *bool   `json:"is_active,omitempty"`
	// Authorization of the caller, used to ask for the stock in the warehouse.
	Authorization string `json:"-"`
}

func assign[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

// Update changes a warehouse. A warehouse that still holds stock stays open.
func (s *WarehouseService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateWarehouseRequest) (*domain.Warehouse, error) {
	current, err := s.warehouseRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("update warehouse – fetch: %w", err)
	}
	next := *current
	assign(&next.Name, req.Name)
	assign(&next.Code, req.Code)
	assign(&next.Kind, req.Kind)
	assign(&next.Address, req.Address)
	assign(&next.CapacityDescription, req.CapacityDescription)
	assign(&next.ContactName, req.ContactName)
	assign(&next.ContactPhone, req.ContactPhone)
	assign(&next.ContactEmail, req.ContactEmail)
	assign(&next.IsActive, req.IsActive)
	if err := checkWarehouse(&next); err != nil {
		return nil, err
	}
	if current.IsActive && !next.IsActive {
		places, err := s.warehouseRepo.PlaceIDs(ctx, id, tenantID)
		if err != nil {
			return nil, err
		}
		if err := requireEmpty(ctx, s.stock, req.Authorization, places, "In diesem Lager", "deaktivieren"); err != nil {
			return nil, err
		}
	}
	if err := s.warehouseRepo.Update(ctx, &next); err != nil {
		return nil, fmt.Errorf("update warehouse: %w", err)
	}
	s.logger.Info().Str("warehouse_id", id.String()).Str("tenant_id", tenantID.String()).Bool("active", next.IsActive).Msg("warehouse updated")
	return &next, nil
}

// checkWarehouse tidies the entries and rejects unusable ones.
func checkWarehouse(w *domain.Warehouse) error {
	for _, field := range []*string{&w.Name, &w.Code, &w.Address, &w.CapacityDescription, &w.ContactName, &w.ContactPhone, &w.ContactEmail} {
		*field = strings.TrimSpace(*field)
	}
	if w.Kind == "" {
		w.Kind = domain.WarehouseKindMain
	}
	bad := func(message string) error { return apperrors.Wrap(apperrors.ErrBadRequest, message) }
	switch {
	case w.Name == "" || !validLabel(w.Name, 255):
		return bad("Bitte einen Namen für das Lager angeben (höchstens 255 Zeichen).")
	case !validLabel(w.Code, 50):
		return bad("Das Kürzel darf höchstens 50 Zeichen lang sein.")
	case w.Kind != domain.WarehouseKindMain && w.Kind != domain.WarehouseKindExternal:
		return bad("Bitte Hauptlager oder Außenlager auswählen.")
	case !validText(w.Address, 1000) || !validText(w.CapacityDescription, 1000):
		return bad("Adresse und Beschreibung dürfen höchstens je 1000 Zeichen lang sein.")
	case !validLabel(w.ContactName, 255) || !validLabel(w.ContactPhone, 100):
		return bad("Der Name der Ansprechperson darf höchstens 255 Zeichen lang sein, die Telefonnummer höchstens 100.")
	}
	if w.ContactEmail != "" {
		if address, err := mail.ParseAddress(w.ContactEmail); err != nil || address.Address != w.ContactEmail || !validLabel(w.ContactEmail, 255) {
			return bad("Die E-Mail-Adresse der Ansprechperson ist ungültig. Bitte prüfen oder leer lassen.")
		}
	}
	return nil
}

// validText is validLabel with line breaks allowed.
func validText(value string, max int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= max && strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t'
	}) < 0
}

// requireEmpty refuses a step that would hide stock. Without an answer from
// the inventory service the step is refused as well.
func requireEmpty(ctx context.Context, stock domain.StockReader, authorization string, places []uuid.UUID, where, action string) error {
	if len(places) == 0 {
		return nil
	}
	found, err := stock.PlaceStock(ctx, authorization, places)
	if err != nil {
		return apperrors.New("STOCK_CHECK_UNAVAILABLE", "Es konnte nicht geprüft werden, ob dort noch Material liegt. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	if found.Quantity > 0 {
		articles := fmt.Sprintf("%d Artikeln", found.Articles)
		if found.Articles == 1 {
			articles = "einem Artikel"
		}
		return apperrors.New("PLACE_NOT_EMPTY", fmt.Sprintf("%s liegt noch Bestand: %d Stück von %s. Bitte zuerst umlagern, danach %s.", where, found.Quantity, articles, action), http.StatusConflict)
	}
	if found.Arriving > 0 {
		return apperrors.New("PLACE_NOT_EMPTY", fmt.Sprintf("Eine Umlagerung ist noch dorthin unterwegs (%d Stück). Bitte zuerst annehmen oder stornieren, danach %s.", found.Arriving, action), http.StatusConflict)
	}
	return nil
}
