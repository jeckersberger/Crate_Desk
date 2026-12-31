package httphandler

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/application"
	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// OrderHandler handles the HTTP endpoints of tours (transport orders).
type OrderHandler struct {
	orders *application.OrderService
}

// NewOrderHandler creates a new OrderHandler.
func NewOrderHandler(orders *application.OrderService) *OrderHandler {
	return &OrderHandler{orders: orders}
}

// Create handles POST /api/v1/transport-orders.
func (h *OrderHandler) Create(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusCreated, func(r request) (interface{}, error) {
		var in application.OrderInput
		if err := r.decode(&in); err != nil {
			return nil, err
		}
		return h.orders.Create(r.Context(), r.tenantID, r.actor, r.authorization(), in)
	})
}

// List handles GET /api/v1/transport-orders with the filters project_id,
// vehicle_id, status (one value, several separated by comma, or "open") and
// driver=me for the tours of the signed-in user.
func (h *OrderHandler) List(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		page := pagination.Parse(r.Request)
		query := r.URL.Query()
		filter := domain.TransportOrderFilter{Page: page.Page, PerPage: page.PerPage, Ascending: query.Get("sort") == "asc"}
		var err error
		if filter.ProjectID, err = optionalID(query, "project_id"); err != nil {
			return nil, err
		}
		if filter.VehicleID, err = optionalID(query, "vehicle_id"); err != nil {
			return nil, err
		}
		switch query.Get("driver") {
		case "":
		case "me":
			filter.DriverUserID = &r.actor.ID
		default:
			return nil, domain.ErrInvalidDriverList
		}
		if status := query.Get("status"); status == "open" {
			filter.Statuses = domain.OpenStatuses
		} else if status != "" {
			filter.Statuses = strings.Split(status, ",")
		}
		items, total, err := h.orders.List(r.Context(), r.tenantID, filter)
		if err != nil {
			return nil, err
		}
		return paged{items: items, meta: response.Meta{Page: page.Page, PerPage: page.PerPage, Total: total}}, nil
	})
}

func optionalID(query url.Values, key string) (*uuid.UUID, error) {
	raw := query.Get(key)
	if raw == "" {
		return nil, nil
	}
	id, err := parseUUID(raw)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// Summary handles GET /api/v1/transport-orders/summary?from=&to= (RFC 3339).
func (h *OrderHandler) Summary(w http.ResponseWriter, r *http.Request) {
	respond(w, r, http.StatusOK, func(r request) (interface{}, error) {
		from, errFrom := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
		to, errTo := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
		if errFrom != nil || errTo != nil {
			return nil, errors.Wrap(errors.ErrBadRequest, "from und to sind als RFC-3339-Zeitpunkte erforderlich")
		}
		return h.orders.Summary(r.Context(), r.tenantID, from, to)
	})
}

// withOrder adapts endpoints below /api/v1/transport-orders/{id}. A non-nil
// input is decoded from the request body before run is called.
func withOrder(status int, input func() interface{}, run func(r request, id uuid.UUID, in interface{}) (interface{}, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		respond(w, r, status, func(r request) (interface{}, error) {
			id, err := r.id("id")
			if err != nil {
				return nil, err
			}
			var in interface{}
			if input != nil {
				in = input()
				if err := r.decode(in); err != nil {
					return nil, err
				}
			}
			return run(r, id, in)
		})
	}
}

func (h *OrderHandler) getByID() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		return h.orders.GetByID(r.Context(), id, r.tenantID)
	})
}

func (h *OrderHandler) update() http.HandlerFunc {
	return withOrder(http.StatusOK, func() interface{} { return &application.OrderInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			return h.orders.Update(r.Context(), id, r.tenantID, r.authorization(), *in.(*application.OrderInput))
		})
}

func (h *OrderHandler) changeStatus() http.HandlerFunc {
	return withOrder(http.StatusOK, func() interface{} { return &application.StatusInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			return h.orders.ChangeStatus(r.Context(), id, r.tenantID, r.actor, *in.(*application.StatusInput))
		})
}

// complete keeps the original short form of the last status change.
func (h *OrderHandler) complete() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		return h.orders.ChangeStatus(r.Context(), id, r.tenantID, r.actor, application.StatusInput{Status: domain.StatusCompleted})
	})
}

func (h *OrderHandler) correctMileage() http.HandlerFunc {
	return withOrder(http.StatusOK, func() interface{} { return &application.MileageInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			return h.orders.CorrectMileage(r.Context(), id, r.tenantID, r.actor, *in.(*application.MileageInput))
		})
}

func (h *OrderHandler) setPricing() http.HandlerFunc {
	return withOrder(http.StatusOK, func() interface{} { return &application.PricingInput{} }, func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
		return h.orders.SetPricing(r.Context(), id, r.tenantID, *in.(*application.PricingInput))
	})
}

func (h *OrderHandler) capacityCheck() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		return h.orders.CapacityCheck(r.Context(), id, r.tenantID)
	})
}

func (h *OrderHandler) listItems() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		return h.orders.ListItems(r.Context(), id, r.tenantID)
	})
}

func (h *OrderHandler) addItem() http.HandlerFunc {
	return withOrder(http.StatusCreated, func() interface{} { return &application.ItemInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			return h.orders.AddItem(r.Context(), id, r.tenantID, *in.(*application.ItemInput))
		})
}

func (h *OrderHandler) importItems() http.HandlerFunc {
	return withOrder(http.StatusOK, func() interface{} { return &application.ImportInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			return h.orders.ImportItems(r.Context(), id, r.tenantID, *in.(*application.ImportInput))
		})
}

func (h *OrderHandler) recordDelivery() http.HandlerFunc {
	return withOrder(http.StatusCreated, func() interface{} { return &application.DeliveryInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			return h.orders.RecordDelivery(r.Context(), id, r.tenantID, r.actor, *in.(*application.DeliveryInput))
		})
}

func (h *OrderHandler) getDeliveryProof() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		return h.orders.GetDeliveryProof(r.Context(), id, r.tenantID)
	})
}

func (h *OrderHandler) updateItem() http.HandlerFunc {
	return withOrder(http.StatusOK, func() interface{} { return &application.ItemInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			itemID, err := r.id("itemId")
			if err != nil {
				return nil, err
			}
			return h.orders.UpdateItem(r.Context(), id, itemID, r.tenantID, *in.(*application.ItemInput))
		})
}

func (h *OrderHandler) removeItem() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		itemID, err := r.id("itemId")
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": itemID.String()}, h.orders.RemoveItem(r.Context(), id, itemID, r.tenantID)
	})
}

func (h *OrderHandler) listCosts() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		return h.orders.ListCosts(r.Context(), id, r.tenantID)
	})
}

func (h *OrderHandler) addCost() http.HandlerFunc {
	return withOrder(http.StatusCreated, func() interface{} { return &application.CostInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			return h.orders.AddCost(r.Context(), id, r.tenantID, *in.(*application.CostInput))
		})
}

func (h *OrderHandler) removeCost() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		costID, err := r.id("costId")
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": costID.String()}, h.orders.RemoveCost(r.Context(), id, costID, r.tenantID)
	})
}

func (h *OrderHandler) listEvents() http.HandlerFunc {
	return withOrder(http.StatusOK, nil, func(r request, id uuid.UUID, _ interface{}) (interface{}, error) {
		return h.orders.ListEvents(r.Context(), id, r.tenantID)
	})
}

func (h *OrderHandler) addNote() http.HandlerFunc {
	return withOrder(http.StatusCreated, func() interface{} { return &application.NoteInput{} },
		func(r request, id uuid.UUID, in interface{}) (interface{}, error) {
			if err := h.orders.AddNote(r.Context(), id, r.tenantID, r.actor, *in.(*application.NoteInput)); err != nil {
				return nil, err
			}
			return h.orders.ListEvents(r.Context(), id, r.tenantID)
		})
}
