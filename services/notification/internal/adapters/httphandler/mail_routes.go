package httphandler

import (
	"encoding/json"
	stderrors "errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// MailHandler serves mailboxes, received messages, drafts and sending.
type MailHandler struct {
	mailboxes *application.MailboxService
	messages  *application.MailService
	outbound  *application.MailOutboundService
	sync      *application.MailSyncService
	logger    zerolog.Logger
}

func NewMailHandler(mailboxes *application.MailboxService, messages *application.MailService, outbound *application.MailOutboundService,
	sync *application.MailSyncService, logger zerolog.Logger) *MailHandler {
	return &MailHandler{mailboxes: mailboxes, messages: messages, outbound: outbound, sync: sync, logger: logger.With().Str("handler", "mail").Logger()}
}

// Routes mounts the module. Viewers have no access to correspondence at all.
func (h *MailHandler) Routes(r chi.Router) {
	r.Route("/api/v1/mail", func(r chi.Router) {
		r.Use(middleware.RequireRole("admin", "manager", "user"))
		r.Use(noStore)

		r.Get("/", h.List)
		r.Get("/unread-count", h.UnreadCounts)
		r.Get("/messages/{id}", h.Get)
		r.Put("/messages/{id}/read", h.SetRead)
		r.Put("/messages/{id}/archived", h.SetArchived)
		r.Put("/messages/{id}/project", h.SetProject)
		r.Get("/messages/{id}/attachments/{attachmentID}", h.Attachment)

		r.Get("/mailboxes", h.ListMailboxes)
		r.Post("/mailboxes", h.CreateMailbox)
		r.Put("/mailboxes/{id}", h.UpdateMailbox)
		r.Delete("/mailboxes/{id}", h.RemoveMailbox)
		r.With(slowRequest).Post("/mailboxes/{id}/test", h.TestMailbox)
		r.With(slowRequest).Post("/mailboxes/{id}/sync", h.SyncMailbox)

		r.Get("/drafts", h.ListDrafts)
		r.With(slowRequest).Put("/drafts/{id}", h.SaveDraft)
		r.Delete("/drafts/{id}", h.DeleteDraft)
		r.With(slowRequest).Post("/send", h.Send)
	})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// slowRequest extends the server-wide timeouts for uploads and mail server calls.
func slowRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		control := http.NewResponseController(w)
		_ = control.SetReadDeadline(time.Now().Add(2 * time.Minute))
		_ = control.SetWriteDeadline(time.Now().Add(4 * time.Minute))
		next.ServeHTTP(w, r)
	})
}

func mailActor(r *http.Request) domain.Actor {
	claims := middleware.GetClaims(r.Context()) // Guaranteed by RequireRole.
	return domain.Actor{TenantID: claims.TenantID, UserID: claims.UserID, Email: claims.Email, Role: claims.Role}
}

// decodeStrict reads exactly one JSON object without unknown fields.
func decodeStrict(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	var tooLarge *http.MaxBytesError
	if stderrors.As(err, &tooLarge) {
		return errors.New("BODY_TOO_LARGE", "Die Anfrage ist zu groß. Höchstens 10 MB Anhänge sind möglich.", http.StatusRequestEntityTooLarge)
	}
	if err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return errors.Wrap(errors.ErrBadRequest, "Die Anfrage ist ungültig.")
	}
	return nil
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	return parseUUID(chi.URLParam(r, name))
}

func (h *MailHandler) fail(w http.ResponseWriter, r *http.Request, err error) {
	var known *errors.AppError
	if !stderrors.As(err, &known) {
		h.logger.Error().Err(err).Str("path", r.URL.Path).Msg("mail request failed")
		err = errors.Wrap(errors.ErrInternal, "Interner Fehler. Bitte später erneut versuchen.")
	} else if known == errors.ErrNotFound {
		err = errors.Wrap(errors.ErrNotFound, "Der Eintrag wurde nicht gefunden.")
	}
	errors.HandleError(w, err)
}
