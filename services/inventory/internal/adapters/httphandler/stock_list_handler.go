package httphandler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
)

// StockListStore reads the warehouse overview.
type StockListStore interface {
	SyncPlaces(ctx context.Context, tenant uuid.UUID, places []domain.StockPlace) error
	ListStock(ctx context.Context, tenant uuid.UUID, filter domain.StockListFilter) ([]domain.StockListItem, int64, error)
	StockMovements(ctx context.Context, tenant, equipment uuid.UUID, page, perPage int) ([]domain.StockMovement, int64, error)
	SetWarehouseMinimum(ctx context.Context, tenant, equipment, warehouse uuid.UUID, minimum int) error
	PlaceStock(ctx context.Context, tenant uuid.UUID, places []uuid.UUID) (domain.PlaceStock, error)
}

// placeRefresh limits how often the places are fetched while someone types a search.
const placeRefresh = 2 * time.Second

// StockListHandler answers the warehouse overview. Place names belong to the
// warehouse service; a copy is refreshed with the rights of the caller.
type StockListHandler struct {
	store      StockListStore
	references *RentalHandler
	mu         sync.Mutex
	synced     map[uuid.UUID]time.Time
}

func registerStockList(r chi.Router, store StockListStore, references *RentalHandler) {
	h := &StockListHandler{store: store, references: references, synced: map[uuid.UUID]time.Time{}}
	r.Get("/api/v1/equipment/stock-list", h.List)
	r.Post("/api/v1/equipment/place-stock", h.PlaceStock)
	r.Get("/api/v1/equipment/{id}/movements", h.Movements)
	r.With(middleware.RequireRole("admin", "manager")).Put("/api/v1/equipment/{id}/warehouse-minimums/{warehouse_id}", h.SetMinimum)
}

func (h *StockListHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	filter, err := stockListFilter(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	h.refreshPlaces(r.Context(), claims.TenantID, r.Header.Get("Authorization"))
	items, total, err := h.store.ListStock(r.Context(), claims.TenantID, filter)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: filter.Page, PerPage: filter.PerPage, Total: total})
}

func stockListFilter(r *http.Request) (domain.StockListFilter, error) {
	q := r.URL.Query()
	page := pagination.Parse(r)
	f := domain.StockListFilter{Search: q.Get("search"), Kind: q.Get("kind"), Low: q.Get("low") == "true", Sort: q.Get("sort"), Descending: q.Get("dir") == "desc", Page: page.Page, PerPage: page.PerPage}
	if f.Sort == "" {
		f.Sort = "name"
	}
	if !postgres.ValidStockSort(f.Sort) || utf8.RuneCountInString(f.Search) > 200 || !utf8.ValidString(f.Search) || f.Kind != "" && f.Kind != domain.KindDevice && f.Kind != domain.KindConsumable {
		return f, apperrors.Wrap(apperrors.ErrBadRequest, "Die Filterangaben sind ungültig. Bitte die Filter zurücksetzen.")
	}
	for name, target := range map[string]**uuid.UUID{"category_id": &f.CategoryID, "warehouse_id": &f.WarehouseID, "location_id": &f.LocationID} {
		raw := q.Get(name)
		if raw == "" {
			continue
		}
		id, err := parseUUID(raw)
		if err != nil {
			return f, err
		}
		*target = &id
	}
	return f, nil
}

// refreshPlaces never fails the list: with the warehouse service down, the last
// known names are better than no overview at all.
func (h *StockListHandler) refreshPlaces(ctx context.Context, tenant uuid.UUID, authorization string) {
	h.mu.Lock()
	recent := time.Since(h.synced[tenant]) < placeRefresh
	if !recent {
		h.synced[tenant] = time.Now()
	}
	h.mu.Unlock()
	if recent {
		return
	}
	places, err := h.references.places(ctx, authorization)
	if err == nil {
		err = h.store.SyncPlaces(ctx, tenant, places)
	}
	if err != nil {
		h.mu.Lock()
		delete(h.synced, tenant)
		h.mu.Unlock()
	}
}

// places loads all storage places of the caller's company.
func (h *RentalHandler) places(ctx context.Context, authorization string) ([]domain.StockPlace, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.warehouseURL+"/api/v1/locations/directory", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", authorization)
	res, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("places unavailable: " + strconv.Itoa(res.StatusCode))
	}
	var envelope struct {
		Data []domain.StockPlace `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&envelope); err != nil {
		return nil, err
	}
	for _, p := range envelope.Data {
		if p.LocationID == uuid.Nil || p.Code == "" {
			return nil, errors.New("places invalid")
		}
	}
	return envelope.Data, nil
}

// Movements returns the stock history of one article, newest first.
func (h *StockListHandler) Movements(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	page := pagination.Parse(r)
	items, total, err := h.store.StockMovements(r.Context(), claims.TenantID, id, page.Page, page.PerPage)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: page.Page, PerPage: page.PerPage, Total: total})
}

// SetMinimum stores the minimum for one building; 0 removes it.
func (h *StockListHandler) SetMinimum(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	warehouse, err := parseUUID(chi.URLParam(r, "warehouse_id"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var body struct {
		MinimumStock *int `json:"minimum_stock"`
	}
	if err := decodeMasterdata(r, &body); err != nil || body.MinimumStock == nil {
		apperrors.HandleError(w, apperrors.Wrap(apperrors.ErrBadRequest, "Der Mindestbestand muss eine ganze Zahl ab 0 sein."))
		return
	}
	h.refreshPlaces(r.Context(), claims.TenantID, r.Header.Get("Authorization"))
	if err := h.store.SetWarehouseMinimum(r.Context(), claims.TenantID, id, warehouse, *body.MinimumStock); err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.NoContent(w)
}

// PlaceStock tells the warehouse service whether places may be deactivated.
func (h *StockListHandler) PlaceStock(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var body struct {
		LocationIDs []uuid.UUID `json:"location_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.LocationIDs) == 0 || len(body.LocationIDs) > 20000 {
		apperrors.HandleError(w, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte mindestens einen Lagerplatz angeben."))
		return
	}
	result, err := h.store.PlaceStock(r.Context(), claims.TenantID, body.LocationIDs)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
