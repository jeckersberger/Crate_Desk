package application

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

func (r *CreateDocumentRequest) normalize() {
	for _, field := range []*string{&r.Title, &r.Type, &r.DocumentNumber, &r.ReferenceType, &r.MimeType} {
		*field = strings.TrimSpace(*field)
	}
}

func (r *CreateDocumentRequest) validate() error {
	switch {
	case r.Title == "":
		return domain.ErrTitleRequired
	case r.Type == "":
		return domain.ErrTypeRequired
	case r.DocumentNumber == "":
		return domain.ErrDocumentNumberRequired
	}
	for _, field := range []struct {
		label, value string
		max          int
	}{
		{"Titel", r.Title, 255}, {"Dokumenttyp", r.Type, 50}, {"Dokumentnummer", r.DocumentNumber, 100},
		{"Bezugsart", r.ReferenceType, 50}, {"Inhaltstyp", r.MimeType, 100},
	} {
		if utf8.RuneCountInString(field.value) > field.max {
			return apperrors.Wrap(apperrors.ErrBadRequest, fmt.Sprintf("%s darf höchstens %d Zeichen lang sein", field.label, field.max))
		}
	}
	if (r.ReferenceID == nil) != (r.ReferenceType == "") {
		return domain.ErrReferenceRequired
	}
	return nil
}

func (s *DocumentService) checkTemplate(ctx context.Context, tenantID uuid.UUID, templateID *uuid.UUID) error {
	if templateID == nil {
		return nil
	}
	if _, err := s.templateRepo.GetByID(ctx, *templateID, tenantID); err != nil {
		return domain.ErrTemplateNotFound
	}
	return nil
}

// Update replaces the editable fields of a draft.
func (s *DocumentService) Update(ctx context.Context, id, tenantID uuid.UUID, req CreateDocumentRequest) (*domain.Document, error) {
	req.normalize()
	if err := req.validate(); err != nil {
		return nil, err
	}
	if err := s.checkTemplate(ctx, tenantID, req.TemplateID); err != nil {
		return nil, err
	}
	doc, err := s.documentRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get document: %w", err)
	}
	if doc.Status != domain.StatusDraft {
		return nil, domain.ErrDocumentNotEditable
	}
	doc.TemplateID, doc.DocumentNumber, doc.Type, doc.Title = req.TemplateID, req.DocumentNumber, req.Type, req.Title
	doc.ReferenceID, doc.ReferenceType = req.ReferenceID, req.ReferenceType
	doc.Content, doc.FileSize = req.Content, len(req.Content)
	if req.MimeType != "" {
		doc.MimeType = req.MimeType
	}
	if err := s.documentRepo.UpdateDraft(ctx, doc); err != nil {
		return nil, fmt.Errorf("update document: %w", err)
	}
	return doc, nil
}

// ChangeStatus moves a document along the allowed transitions.
func (s *DocumentService) ChangeStatus(ctx context.Context, id, tenantID uuid.UUID, status string) (*domain.Document, error) {
	doc, err := s.documentRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get document: %w", err)
	}
	if !domain.CanChangeStatus(doc.Status, status) {
		return nil, domain.ErrStatusTransition
	}
	changed, err := s.documentRepo.ChangeStatus(ctx, id, tenantID, doc.Status, status)
	if err != nil {
		return nil, fmt.Errorf("change document status: %w", err)
	}
	return changed, nil
}
