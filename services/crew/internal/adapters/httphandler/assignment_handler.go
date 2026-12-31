package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/application"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// AssignmentHandler handles crew assignment HTTP endpoints.
type AssignmentHandler struct {
	assignmentService *application.AssignmentService
	logger            zerolog.Logger
}

// NewAssignmentHandler creates a new AssignmentHandler.
func NewAssignmentHandler(
	assignmentService *application.AssignmentService,
	logger zerolog.Logger,
) *AssignmentHandler {
	return &AssignmentHandler{
		assignmentService: assignmentService,
		logger:            logger.With().Str("handler", "assignment").Logger(),
	}
}

// ---------------------------------------------------------------------------
// Endpoints
// ---------------------------------------------------------------------------

// CreateForMember handles POST /api/v1/crew/{id}/assignments — Assignment erstellen.
func (h *AssignmentHandler) CreateForMember(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	crewMemberID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	var req application.CreateAssignmentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Die Anfrage ist ungültig."))
		return
	}

	req.Authorization = r.Header.Get("Authorization")

	assignment, err := h.assignmentService.Create(r.Context(), crewMemberID, claims.TenantID, req)
	if err != nil {
		if stderrors.Is(err, domain.ErrInvalidAssignment) {
			response.Error(w, http.StatusBadRequest, "INVALID_ASSIGNMENT", "Projekt, Zeitraum, Status und Stunden prüfen")
			return
		}
		errors.HandleError(w, err)
		return
	}

	response.Created(w, assignment)
}

// ChangeStatus handles PUT /api/v1/crew/{id}/assignments/{assignmentId}/status.
func (h *AssignmentHandler) ChangeStatus(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	memberID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	id, err := parseUUID(chi.URLParam(r, "assignmentId"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := decodeStrict(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}
	assignment, err := h.assignmentService.ChangeStatus(r.Context(), id, memberID, claims.TenantID, req.Status)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, assignment)
}

// Move handles PUT /api/v1/crew/{id}/assignments/{assignmentId}/times.
func (h *AssignmentHandler) Move(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	memberID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	id, err := parseUUID(chi.URLParam(r, "assignmentId"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var req application.MoveAssignmentRequest
	if err := decodeStrict(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}
	assignment, err := h.assignmentService.Move(r.Context(), id, memberID, claims.TenantID, req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, assignment)
}

// Free handles GET /api/v1/crew/free?from=&until=&except_project=: who has time in an exact period.
func (h *AssignmentHandler) Free(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	query := r.URL.Query()
	from, err := time.Parse(time.RFC3339, query.Get("from"))
	until, untilErr := time.Parse(time.RFC3339, query.Get("until"))
	if err != nil || untilErr != nil {
		errors.HandleError(w, domain.ErrAssignmentTimes)
		return
	}
	except, err := optionalUUID(query.Get("except_project"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	members, err := h.assignmentService.Free(r.Context(), claims.TenantID, from, until, except)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, members)
}

// Me handles GET /api/v1/crew/me: the crew member linked to the account, or null.
func (h *AssignmentHandler) Me(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	member, err := h.assignmentService.Own(r.Context(), claims.TenantID, claims.UserID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, visibleMember(claims, member))
}

// ListOwn handles GET /api/v1/crew/me/assignments.
func (h *AssignmentHandler) ListOwn(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	assignments, err := h.assignmentService.ListOwn(r.Context(), claims.TenantID, claims.UserID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, assignments)
}

// AnswerOwn handles POST /api/v1/crew/me/assignments/{assignmentId}/response.
func (h *AssignmentHandler) AnswerOwn(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}
	id, err := parseUUID(chi.URLParam(r, "assignmentId"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var req application.AnswerAssignmentRequest
	if err := decodeStrict(r, &req); err != nil {
		errors.HandleError(w, err)
		return
	}
	assignment, err := h.assignmentService.AnswerOwn(r.Context(), claims.TenantID, id, actorOf(claims), req)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Success(w, assignment)
}

// ListForMember handles GET /api/v1/crew/{id}/assignments — Assignments eines Mitglieds.
func (h *AssignmentHandler) ListForMember(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	crewMemberID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	assignments, err := h.assignmentService.ListByMember(r.Context(), crewMemberID, claims.TenantID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, assignments)
}

// ListAll handles GET /api/v1/crew-assignments?project_id=&crew_member_id=&from=&to=
func (h *AssignmentHandler) ListAll(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		errors.HandleError(w, errors.ErrUnauthorized)
		return
	}

	query := r.URL.Query()
	filter := domain.AssignmentFilter{From: query.Get("from"), To: query.Get("to")}
	var err error
	if filter.ProjectID, err = optionalUUID(query.Get("project_id")); err == nil {
		filter.MemberID, err = optionalUUID(query.Get("crew_member_id"))
	}
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	assignments, err := h.assignmentService.ListAll(r.Context(), claims.TenantID, filter)
	if err != nil {
		errors.HandleError(w, err)
		return
	}

	response.Success(w, assignments)
}
