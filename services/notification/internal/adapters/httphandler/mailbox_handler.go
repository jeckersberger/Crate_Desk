package httphandler

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

type mailboxConnection struct {
	IMAPHost    string `json:"imap_host"`
	IMAPPort    int    `json:"imap_port"`
	IMAPTLSMode string `json:"imap_tls_mode"`
	SMTPHost    string `json:"smtp_host"`
	SMTPPort    int    `json:"smtp_port"`
	SMTPTLSMode string `json:"smtp_tls_mode"`
	Username    string `json:"username"`
}

type mailboxRequest struct {
	Type       string `json:"type"`
	Label      string `json:"label"`
	Email      string `json:"email"`
	SenderName string `json:"sender_name"`
	mailboxConnection
	Password string `json:"password"`
}

// mailboxResponse never contains the password. Connection details are only
// included for those who may change them.
type mailboxResponse struct {
	ID            uuid.UUID  `json:"id"`
	Type          string     `json:"type"`
	Label         string     `json:"label"`
	Email         string     `json:"email"`
	SenderName    string     `json:"sender_name"`
	CanManage     bool       `json:"can_manage"`
	LastSyncAt    *time.Time `json:"last_sync_at"`
	SyncError     string     `json:"sync_error"`
	SyncErrorText string     `json:"sync_error_text"`
	*mailboxConnection
}

func toMailboxResponse(m *domain.Mailbox, actor domain.Actor) mailboxResponse {
	result := mailboxResponse{ID: m.ID, Type: m.Type, Label: m.Label, Email: m.Email, SenderName: m.SenderName, CanManage: m.CanManage(actor),
		LastSyncAt: m.LastSyncAt, SyncError: m.SyncError, SyncErrorText: domain.MailCodeText(m.SyncError)}
	if result.CanManage {
		result.mailboxConnection = &mailboxConnection{IMAPHost: m.IMAPHost, IMAPPort: m.IMAPPort, IMAPTLSMode: m.IMAPTLSMode,
			SMTPHost: m.SMTPHost, SMTPPort: m.SMTPPort, SMTPTLSMode: m.SMTPTLSMode, Username: m.Username}
	}
	return result
}

func (b mailboxRequest) input() application.MailboxInput {
	return application.MailboxInput{Password: b.Password, MailboxSettings: domain.MailboxSettings{Type: b.Type, Label: b.Label, Email: b.Email, SenderName: b.SenderName,
		IMAPHost: b.IMAPHost, IMAPPort: b.IMAPPort, IMAPTLSMode: b.IMAPTLSMode, SMTPHost: b.SMTPHost, SMTPPort: b.SMTPPort, SMTPTLSMode: b.SMTPTLSMode, Username: b.Username}}
}

func (h *MailHandler) ListMailboxes(w http.ResponseWriter, r *http.Request) {
	actor := mailActor(r)
	mailboxes, err := h.mailboxes.List(r.Context(), actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	result := make([]mailboxResponse, 0, len(mailboxes))
	for _, m := range mailboxes {
		result = append(result, toMailboxResponse(m, actor))
	}
	response.Success(w, result)
}

func (h *MailHandler) CreateMailbox(w http.ResponseWriter, r *http.Request) {
	var body mailboxRequest
	if err := decodeStrict(r, &body); err != nil {
		h.fail(w, r, err)
		return
	}
	m, err := h.mailboxes.Create(r.Context(), mailActor(r), body.input())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.Created(w, toMailboxResponse(m, mailActor(r)))
}

func (h *MailHandler) UpdateMailbox(w http.ResponseWriter, r *http.Request) {
	var body mailboxRequest
	id, err := h.change(r, &body)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	m, err := h.mailboxes.Update(r.Context(), mailActor(r), id, body.input())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.Success(w, toMailboxResponse(m, mailActor(r)))
}

func (h *MailHandler) RemoveMailbox(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		err = h.mailboxes.Remove(r.Context(), mailActor(r), id)
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response.NoContent(w)
}

func (h *MailHandler) TestMailbox(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	result, err := h.mailboxes.Test(r.Context(), mailActor(r), id)
	h.respond(w, r, result, err)
}

func (h *MailHandler) SyncMailbox(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		h.fail(w, r, err)
		return
	}
	added, err := h.sync.SyncNow(r.Context(), mailActor(r), id)
	h.respond(w, r, map[string]int{"new_messages": added}, err)
}
