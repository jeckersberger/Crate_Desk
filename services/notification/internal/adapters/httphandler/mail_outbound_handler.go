package httphandler

import (
	"encoding/base64"
	"mime"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/pagination"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type composeRequest struct {
	ID               uuid.UUID   `json:"id"`
	ExpectedRevision *int64      `json:"expected_revision"`
	MailboxID        *uuid.UUID  `json:"mailbox_id"`
	To               []string    `json:"to"`
	Cc               []string    `json:"cc"`
	Subject          string      `json:"subject"`
	BodyText         string      `json:"body_text"`
	ProjectID        *uuid.UUID  `json:"project_id"`
	ReplyToMessageID *uuid.UUID  `json:"reply_to_message_id"`
	AttachmentIDs    []uuid.UUID `json:"attachment_ids"`
	Attachments      []struct {
		Filename string `json:"filename"`
		MIMEType string `json:"mime_type"`
		Data     string `json:"data"` // base64
	} `json:"attachments"`
}

func (c composeRequest) input() (application.ComposeInput, error) {
	input := application.ComposeInput{ID: c.ID, ExpectedRevision: c.ExpectedRevision, MailboxID: c.MailboxID, To: c.To, Cc: c.Cc, Subject: c.Subject,
		BodyText: c.BodyText, ProjectID: c.ProjectID, ReplyToMessageID: c.ReplyToMessageID, AttachmentIDs: c.AttachmentIDs}
	for _, a := range c.Attachments {
		data, err := base64.StdEncoding.Strict().DecodeString(a.Data)
		if err != nil {
			return input, errors.Wrap(errors.ErrBadRequest, "Ein Anhang ist beschädigt.")
		}
		if len(data) == 0 {
			return input, errors.Wrap(errors.ErrBadRequest, "Leere Dateien können nicht angehängt werden.")
		}
		media, _, err := mime.ParseMediaType(a.MIMEType)
		if err != nil || !strings.Contains(media, "/") {
			media = "application/octet-stream"
		}
		input.NewAttachments = append(input.NewAttachments, domain.MailAttachment{Filename: domain.SafeFilename(a.Filename), MIMEType: media, Size: int64(len(data)), Data: data})
	}
	return input, nil
}

func (h *MailHandler) ListDrafts(w http.ResponseWriter, r *http.Request) {
	page := pagination.Parse(r)
	items, total, err := h.outbound.ListDrafts(r.Context(), mailActor(r), page.Limit(), page.Offset())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.SuccessWithMeta(w, items, response.Meta{Page: page.Page, PerPage: page.PerPage, Total: total})
}

func (h *MailHandler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	input, err := readCompose(r)
	if err == nil && input.ID != id {
		err = errors.Wrap(errors.ErrBadRequest, "Die Kennung des Entwurfs stimmt nicht überein.")
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	draft, err := h.outbound.SaveDraft(r.Context(), mailActor(r), r.Header.Get("Authorization"), input)
	h.respond(w, r, draft, err)
}

func (h *MailHandler) DeleteDraft(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		err = h.outbound.DeleteDraft(r.Context(), mailActor(r), id)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.NoContent(w)
}

// Send answers with 200 and the message as soon as the result is stored.
// Its status tells whether the mail server accepted the message.
func (h *MailHandler) Send(w http.ResponseWriter, r *http.Request) {
	input, err := readCompose(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	message, err := h.outbound.Send(r.Context(), mailActor(r), r.Header.Get("Authorization"), input)
	h.respond(w, r, message, err)
}

func readCompose(r *http.Request) (application.ComposeInput, error) {
	var body composeRequest
	if err := decodeStrict(r, &body); err != nil {
		return application.ComposeInput{}, err
	}
	return body.input()
}
