package httphandler

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
)

// NewRouter creates and configures the chi router with all crew-service routes.
func NewRouter(
	crewHandler *CrewHandler,
	assignmentHandler *AssignmentHandler,
	qualificationHandler *QualificationHandler,
	timeTrackingHandler *TimeTrackingHandler,
	availabilityHandler *AvailabilityHandler,
	availabilityBlockHandler *AvailabilityBlockHandler,
	skillMatchHandler *SkillMatchHandler,
	bookingRequestHandler *BookingRequestHandler,
	accountHandler *AccountHandler,
	healthHandler http.HandlerFunc,
	livenessHandler http.HandlerFunc,
	jwtMiddleware func(http.Handler) http.Handler,
	corsMiddleware func(http.Handler) http.Handler,
	recoveryMiddleware func(http.Handler) http.Handler,
	requestIDMiddleware func(http.Handler) http.Handler,
	modules ...func(chi.Router),
) *chi.Mux {
	r := chi.NewRouter()

	// Global middleware (order matters: outermost first).
	r.Use(recoveryMiddleware)
	r.Use(middleware.MaxBodySize(1 << 20)) // 1 MB body limit
	r.Use(requestIDMiddleware)
	r.Use(language.Middleware)
	r.Use(corsMiddleware)

	// Health endpoints (no auth required).
	r.Get("/health", healthHandler)
	r.Get("/livez", livenessHandler)

	// Public response links contain a high-entropy token and do not require a login.
	r.Get("/api/v1/crew-booking-requests/{token}/details", bookingRequestHandler.Details)
	r.Post("/api/v1/crew-booking-requests/{token}/respond", bookingRequestHandler.Respond)

	// Protected routes (JWT required).
	r.Group(func(r chi.Router) {
		r.Use(jwtMiddleware)
		for _, register := range modules {
			register(r)
		}

		// Crew member endpoints.
		r.Route("/api/v1/crew", func(r chi.Router) {
			// Read: all authenticated users
			r.Get("/", crewHandler.List)
			r.Get("/members", crewHandler.List)
			r.Get("/availability", availabilityHandler.ListAll)
			r.Get("/availability-blocks", availabilityBlockHandler.ListAll)
			r.Post("/match-skills", skillMatchHandler.MatchSkills)

			// Availability block endpoints at /availability/blocks (frontend API).
			r.Route("/availability/blocks", func(r chi.Router) {
				r.Get("/", availabilityBlockHandler.ListBlocks)

				// Write: manager or admin only
				r.Group(func(r chi.Router) {
					r.Use(middleware.RequireRole("admin", "manager"))
					r.Post("/", availabilityBlockHandler.CreateBlock)
					r.Delete("/{id}", availabilityBlockHandler.DeleteBlock)
				})
			})

			r.With(middleware.RequireRole("admin", "manager")).Get("/free", assignmentHandler.Free)
			r.Get("/{id}", crewHandler.Get)
			r.Get("/{id}/assignments", assignmentHandler.ListForMember)
			r.Get("/{id}/qualifications", qualificationHandler.ListForMember)
			r.Get("/{id}/availability", availabilityHandler.ListForMember)
			r.Get("/{id}/availability-blocks", availabilityBlockHandler.ListForMember)

			// Die eigenen Einsätze: jede angemeldete Person mit verknüpftem Crew-Mitglied.
			r.Get("/me", assignmentHandler.Me)
			r.Get("/me/assignments", assignmentHandler.ListOwn)
			r.With(middleware.RequireRole("admin", "manager", "user")).Post("/me/assignments/{assignmentId}/response", assignmentHandler.AnswerOwn)

			// Zeiterfassung: Wer die Crew nicht verwaltet, sieht und erfasst nur die eigene Zeit (prüft der Dienst).
			r.Route("/time-tracking", func(r chi.Router) {
				r.Get("/active/{memberId}", timeTrackingHandler.GetActive)
				r.Get("/entries", timeTrackingHandler.ListEntries)
				r.Get("/entries/{entryId}/events", timeTrackingHandler.History)
				r.Get("/summary", timeTrackingHandler.Summary)
				r.Get("/export", timeTrackingHandler.Export)

				r.Group(func(r chi.Router) {
					r.Use(middleware.RequireRole("admin", "manager", "user"))
					r.Post("/check-in", timeTrackingHandler.CheckIn)
					r.Post("/break-start", timeTrackingHandler.StartBreak)
					r.Post("/break-end", timeTrackingHandler.EndBreak)
					r.Post("/check-out", timeTrackingHandler.CheckOut)
					r.Post("/entries", timeTrackingHandler.CreateEntry)
					r.Put("/entries/{entryId}", timeTrackingHandler.UpdateEntry)
				})
				r.With(middleware.RequireRole("admin", "manager")).Post("/entries/{entryId}/cancel", timeTrackingHandler.CancelEntry)
			})

			// Write: manager or admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin", "manager"))
				r.Post("/", crewHandler.Create)
				r.Post("/availability", availabilityHandler.Set)
				r.Put("/{id}", crewHandler.Update)
				r.Post("/{id}/assignments", assignmentHandler.CreateForMember)
				r.Put("/{id}/assignments/{assignmentId}/status", assignmentHandler.ChangeStatus)
				r.Put("/{id}/assignments/{assignmentId}/times", assignmentHandler.Move)
				r.Post("/{id}/qualifications", qualificationHandler.CreateForMember)
				r.Delete("/{id}/qualifications/{qualificationId}", qualificationHandler.DeleteForMember)
				r.Post("/{id}/availability-blocks", availabilityBlockHandler.Create)
				r.Delete("/{id}/availability-blocks/{blockId}", availabilityBlockHandler.Delete)
			})

			// Delete: admin only
			r.With(middleware.RequireRole("admin")).Delete("/{id}", crewHandler.Delete)

			// Benutzerkonto verknüpfen oder lösen: admin only
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireRole("admin"))
				r.Put("/{id}/account", accountHandler.Set)
				r.Get("/{id}/account-events", accountHandler.History)
			})
		})

		// Global assignment listing (with optional project_id filter).
		r.Get("/api/v1/crew-assignments", assignmentHandler.ListAll)
		r.Route("/api/v1/crew-booking-requests", func(r chi.Router) {
			r.Get("/", bookingRequestHandler.List)
			r.With(middleware.RequireRole("admin", "manager")).Post("/", bookingRequestHandler.Create)
		})
	})

	return r
}
