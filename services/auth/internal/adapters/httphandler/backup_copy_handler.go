package httphandler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/language"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// BackupCopyHandler verwaltet den zweiten Speicherort für Sicherungen.
type BackupCopyHandler struct{ copier *application.BackupCopier }

func NewBackupCopyHandler(copier *application.BackupCopier) *BackupCopyHandler {
	return &BackupCopyHandler{copier}
}

func (h *BackupCopyHandler) Routes(r chi.Router) {
	r.Get("/backup-copy", h.Status)
	r.Put("/backup-copy", h.Save)
	r.Post("/backup-copy/run", h.Run)
	r.Get("/backup-copy/files", h.Files)
	r.Post("/backup-copy/files/{filename}/fetch", h.Fetch)
}

// backupCopyView enthält nie ein Kennwort, nur ob eines hinterlegt ist.
type backupCopyView struct {
	Kind            string     `json:"kind"`
	URL             string     `json:"url"`
	Username        string     `json:"username"`
	Fingerprint     string     `json:"fingerprint"`
	HasPassword     bool       `json:"has_password"`
	Encrypted       bool       `json:"encrypted"`
	KeepDays        int        `json:"keep_days"`
	FolderAvailable bool       `json:"folder_available"`
	SameDrive       bool       `json:"same_drive"`
	Running         bool       `json:"running"`
	LastSuccessAt   *time.Time `json:"last_success_at,omitempty"`
	LastFile        string     `json:"last_file"`
	LastFailureAt   *time.Time `json:"last_failure_at,omitempty"`
	LastError       string     `json:"last_error"`
}

func (h *BackupCopyHandler) Status(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	status, err := h.copier.Status(r.Context())
	if err != nil {
		handleCopyError(w, err)
		return
	}
	s, result := status.Settings, status.Result
	view := backupCopyView{Kind: s.Kind, URL: s.URL, Username: s.Username, Fingerprint: s.Fingerprint, HasPassword: s.Password != "", Encrypted: s.Passphrase != "",
		KeepDays: s.KeepDays, FolderAvailable: status.FolderAvailable, SameDrive: status.SameDrive, Running: status.Running,
		LastSuccessAt: result.LastSuccessAt, LastFile: result.LastFile, LastFailureAt: result.LastFailureAt}
	if result.LastError != "" {
		view.LastError = language.Translate(language.Of(w), application.CopyError(result.LastError).Message())
	}
	response.Success(w, view)
}

func (h *BackupCopyHandler) Save(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	var input application.BackupCopyInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		handleCopyError(w, application.CopyInvalid)
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	if err := h.copier.Save(r.Context(), input); err != nil {
		handleCopyError(w, err)
		return
	}
	h.Status(w, r)
}

// Run stößt eine Kopie an; sie läuft im Hintergrund.
func (h *BackupCopyHandler) Run(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	h.copier.Trigger()
	h.Status(w, r)
}

func (h *BackupCopyHandler) Files(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	files, err := h.copier.Files(ctx)
	if err != nil {
		handleCopyError(w, err)
		return
	}
	response.Success(w, files)
}

func (h *BackupCopyHandler) Fetch(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	extendBackupDeadline(w)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), backupTransferLimit)
	defer cancel()
	entry, err := h.copier.Fetch(ctx, chi.URLParam(r, "filename"))
	if err != nil {
		handleCopyError(w, err)
		return
	}
	response.Success(w, entry)
}

func handleCopyError(w http.ResponseWriter, err error) {
	code := application.CopyCode(err)
	if code == application.CopyUnknown {
		handleBackupError(w, err)
		return
	}
	var certificate application.CopyCertificateError
	var details any
	if errors.As(err, &certificate) {
		details = map[string]string{"fingerprint": certificate.Fingerprint}
	}
	response.ErrorWithDetails(w, http.StatusUnprocessableEntity, "BACKUP_COPY_"+string(code), code.Message(), details)
}
