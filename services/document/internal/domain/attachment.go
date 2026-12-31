package domain

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// MaxAttachmentSize is the largest accepted file. The database enforces the same limit.
const MaxAttachmentSize = 10 << 20

// MaxAttachmentLabel is the longest description of a file in characters.
const MaxAttachmentLabel = 120

var (
	ErrAttachmentEmpty      = apperrors.New("ATTACHMENT_EMPTY", "Die Datei ist leer", http.StatusBadRequest)
	ErrAttachmentTooLarge   = apperrors.New("ATTACHMENT_TOO_LARGE", "Die Datei ist größer als 10 MB", http.StatusRequestEntityTooLarge)
	ErrAttachmentType       = apperrors.New("ATTACHMENT_TYPE", "Dateityp nicht erlaubt oder Inhalt passt nicht zur Dateiendung. Erlaubt sind PDF, Bilder, Office-Dateien ohne Makros, Text und CSV.", http.StatusUnsupportedMediaType)
	ErrAttachmentName       = apperrors.New("ATTACHMENT_NAME", "Der Dateiname fehlt oder ist länger als 255 Zeichen", http.StatusBadRequest)
	ErrEquipmentFileType    = apperrors.New("ATTACHMENT_TYPE", "Am Gerät sind nur PDF-Dateien und Bilder möglich", http.StatusUnsupportedMediaType)
	ErrAttachmentLabel      = apperrors.New("ATTACHMENT_LABEL", "Die Bezeichnung darf höchstens 120 Zeichen lang sein", http.StatusBadRequest)
	ErrAttachmentReference  = apperrors.New("ATTACHMENT_REFERENCE", "Das zugehörige Dokument wurde nicht gefunden", http.StatusNotFound)
	ErrAttachmentNoContent  = apperrors.New("ATTACHMENT_NO_CONTENT", "Zu diesem alten Eintrag ist keine Datei gespeichert", http.StatusNotFound)
	ErrInvalidReferenceType = apperrors.New("ATTACHMENT_REFERENCE_TYPE", "reference_type ist ungültig", http.StatusBadRequest)
)

// Attachment is a file linked to a business record.
type Attachment struct {
	ID            uuid.UUID  `json:"id"`
	TenantID      uuid.UUID  `json:"tenant_id"`
	ReferenceID   uuid.UUID  `json:"reference_id"`
	ReferenceType string     `json:"reference_type"`
	FileName      string     `json:"file_name"`
	Label         string     `json:"label,omitempty"`
	FileSize      int        `json:"file_size"`
	MimeType      string     `json:"mime_type,omitempty"`
	SHA256        string     `json:"sha256,omitempty"`
	HasContent    bool       `json:"has_content"`
	UploadedBy    *uuid.UUID `json:"uploaded_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}
