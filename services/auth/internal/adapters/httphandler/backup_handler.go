package httphandler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/auditlog"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/infrastructure/systembackup"
)

// Large files and complete cluster dumps need far more time than ordinary
// requests, which keep the short server-wide limits.
const backupTransferLimit = time.Hour

// BackupScheduleReader reports the state of the automatic backups.
type BackupScheduleReader interface {
	Status() application.BackupScheduleStatus
}

type BackupHandler struct {
	manager  application.BackupManager
	schedule BackupScheduleReader
}

func NewBackupHandler(manager application.BackupManager, schedule BackupScheduleReader) *BackupHandler {
	return &BackupHandler{manager: manager, schedule: schedule}
}

func extendBackupDeadline(w http.ResponseWriter) {
	deadline := time.Now().Add(backupTransferLimit)
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
}

// Schedule reports time, last success and last failure of automatic backups.
func (h *BackupHandler) Schedule(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	response.Success(w, h.schedule.Status())
}

func backupAdmin(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		response.Error(w, http.StatusUnauthorized, "UNAUTHORIZED", "Anmeldung erforderlich")
		return false
	}
	if claims.Role != "admin" {
		response.Error(w, http.StatusForbidden, "FORBIDDEN", "Nur Administratoren dürfen Backups verwalten")
		return false
	}
	return true
}

func (h *BackupHandler) Create(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	extendBackupDeadline(w)
	// A proxy or browser that stops waiting must not abort a running dump.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), backupTransferLimit)
	defer cancel()
	entry, err := h.manager.Create(ctx)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "BACKUP_FAILED", "Backup konnte nicht erstellt werden")
		return
	}
	response.Success(w, entry)
}

func (h *BackupHandler) List(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	entries, err := h.manager.List(r.Context())
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "BACKUP_LIST_FAILED", "Backups konnten nicht geladen werden")
		return
	}
	response.Success(w, entries)
}

func (h *BackupHandler) Download(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	file, err := h.manager.Open(r.Context(), chi.URLParam(r, "filename"))
	if err != nil {
		handleBackupError(w, err)
		return
	}
	defer file.Reader.Close()
	auditlog.Default().Record(bearerToken(r), auditlog.Event{Action: auditlog.ActionExecute, EntityType: "system", Step: "backups/download"})
	extendBackupDeadline(w)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", file.Entry.Filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", file.Entry.Size))
	_, _ = io.Copy(w, file.Reader)
}

func (h *BackupHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	if err := h.manager.Delete(r.Context(), chi.URLParam(r, "filename")); err != nil {
		handleBackupError(w, err)
		return
	}
	response.NoContent(w)
}

func (h *BackupHandler) Upload(w http.ResponseWriter, r *http.Request) {
	if !backupAdmin(w, r) {
		return
	}
	extendBackupDeadline(w)
	// Parts above 8 MB go to temporary files instead of memory.
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		response.Error(w, http.StatusBadRequest, "INVALID_BACKUP_UPLOAD", "Backup-Datei konnte nicht gelesen werden")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	file, header, err := r.FormFile("file")
	if err != nil {
		response.Error(w, http.StatusBadRequest, "BACKUP_FILE_REQUIRED", "Backup-Datei fehlt")
		return
	}
	defer file.Close()
	if !strings.HasSuffix(strings.ToLower(header.Filename), ".sql.gz") {
		response.Error(w, http.StatusBadRequest, "INVALID_BACKUP_FILE", "Nur .sql.gz-Backups werden akzeptiert")
		return
	}
	entry, err := h.manager.Import(r.Context(), file)
	if err != nil {
		handleBackupError(w, err)
		return
	}
	response.Success(w, entry)
}

func handleBackupError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		response.Error(w, http.StatusNotFound, "BACKUP_NOT_FOUND", "Backup wurde nicht gefunden")
	case errors.Is(err, systembackup.ErrInvalidFilename), errors.Is(err, systembackup.ErrInvalidBackup):
		response.Error(w, http.StatusBadRequest, "INVALID_BACKUP", "Backup-Datei ist ungültig")
	default:
		response.Error(w, http.StatusInternalServerError, "BACKUP_OPERATION_FAILED", "Backup-Vorgang ist fehlgeschlagen")
	}
}
