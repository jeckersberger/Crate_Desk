package domain

import (
	"net/http"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Errors of the document domain with their HTTP representation.
var (
	ErrTemplateNotFound       = apperrors.New("TEMPLATE_NOT_FOUND", "Dokumentvorlage nicht gefunden", http.StatusNotFound)
	ErrDocumentNotFound       = apperrors.New("DOCUMENT_NOT_FOUND", "Dokument nicht gefunden", http.StatusNotFound)
	ErrDocumentNumberRequired = apperrors.New("DOCUMENT_NUMBER_REQUIRED", "Dokumentnummer ist erforderlich", http.StatusBadRequest)
	ErrNameRequired           = apperrors.New("NAME_REQUIRED", "Name ist erforderlich", http.StatusBadRequest)
	ErrTypeRequired           = apperrors.New("TYPE_REQUIRED", "Dokumenttyp ist erforderlich", http.StatusBadRequest)
	ErrTitleRequired          = apperrors.New("TITLE_REQUIRED", "Titel ist erforderlich", http.StatusBadRequest)
	ErrDocumentNumberTaken    = apperrors.New("DOCUMENT_NUMBER_TAKEN", "Diese Dokumentnummer ist bereits vergeben", http.StatusConflict)
	ErrDocumentNotEditable    = apperrors.New("DOCUMENT_NOT_EDITABLE", "Nur Entwürfe können bearbeitet werden", http.StatusConflict)
	ErrStatusTransition       = apperrors.New("STATUS_TRANSITION", "Dieser Statuswechsel ist nicht möglich", http.StatusConflict)
	ErrDocumentChanged        = apperrors.New("DOCUMENT_CHANGED", "Das Dokument wurde zwischenzeitlich geändert. Bitte neu laden.", http.StatusConflict)
	ErrReferenceRequired      = apperrors.New("REFERENCE_REQUIRED", "reference_id und reference_type sind erforderlich", http.StatusBadRequest)
)
