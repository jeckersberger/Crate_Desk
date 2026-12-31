package httphandler

import (
	"bytes"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

func (h *MailHandler) List(w http.ResponseWriter, r *http.Request) {
	page := pagination.Parse(r)
	filter, err := mailFilter(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	filter.Limit, filter.Offset = page.Limit(), page.Offset()
	items, total, err := h.messages.List(r.Context(), mailActor(r), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: page.Page, PerPage: page.PerPage, Total: total})
}

func mailFilter(r *http.Request) (domain.MailFilter, error) {
	query := r.URL.Query()
	filter := domain.MailFilter{Direction: "inbound", MailboxType: query.Get("mailbox_type"), Search: query.Get("q")}
	invalid := errors.Wrap(errors.ErrBadRequest, "Ungültiger Filter.")
	if direction := query.Get("direction"); direction == "outbound" {
		filter.Direction = direction
	} else if direction != "" && direction != "inbound" {
		return filter, invalid
	}
	for name, target := range map[string]**uuid.UUID{"mailbox_id": &filter.MailboxID, "project_id": &filter.ProjectID} {
		if raw := query.Get(name); raw != "" {
			id, err := uuid.Parse(raw)
			if err != nil {
				return filter, invalid
			}
			*target = &id
		}
	}
	if raw := query.Get("is_read"); raw != "" {
		read, err := strconv.ParseBool(raw)
		if err != nil {
			return filter, invalid
		}
		filter.IsRead = &read
	}
	if raw := query.Get("archived"); raw != "" {
		archived, err := strconv.ParseBool(raw)
		if err != nil {
			return filter, invalid
		}
		filter.Archived = archived
	}
	return filter, nil
}

func (h *MailHandler) UnreadCounts(w http.ResponseWriter, r *http.Request) {
	counts, err := h.messages.UnreadCounts(r.Context(), mailActor(r))
	h.respond(w, r, counts, err)
}

func (h *MailHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	message, err := h.messages.Get(r.Context(), mailActor(r), id)
	h.respond(w, r, message, err)
}

func (h *MailHandler) SetRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IsRead *bool `json:"is_read"`
	}
	id, err := h.change(r, &body)
	if err == nil && body.IsRead == nil {
		err = errors.Wrap(errors.ErrBadRequest, "is_read fehlt.")
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	message, err := h.messages.SetRead(r.Context(), mailActor(r), id, *body.IsRead)
	h.respond(w, r, message, err)
}

func (h *MailHandler) SetArchived(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Archived *bool `json:"archived"`
	}
	id, err := h.change(r, &body)
	if err == nil && body.Archived == nil {
		err = errors.Wrap(errors.ErrBadRequest, "archived fehlt.")
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	message, err := h.messages.SetArchived(r.Context(), mailActor(r), id, *body.Archived)
	h.respond(w, r, message, err)
}

func (h *MailHandler) SetProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProjectID *uuid.UUID `json:"project_id"`
	}
	id, err := h.change(r, &body)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	message, err := h.messages.SetProject(r.Context(), mailActor(r), r.Header.Get("Authorization"), id, body.ProjectID)
	h.respond(w, r, message, err)
}

// Attachment always downloads: content from outside must not run in the
// origin of the application.
func (h *MailHandler) Attachment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	attachmentID, err := pathID(r, "attachmentID")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	attachment, err := h.messages.Attachment(r.Context(), mailActor(r), id, attachmentID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": domain.SafeFilename(attachment.Filename)}))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(attachment.Data))
}

func (h *MailHandler) change(r *http.Request, body any) (uuid.UUID, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return id, err
	}
	return id, decodeStrict(r, body)
}

func (h *MailHandler) respond(w http.ResponseWriter, r *http.Request, data any, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.Success(w, data)
}
