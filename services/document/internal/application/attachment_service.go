package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

// ---------------------------------------------------------------------------
// Request DTOs
// ---------------------------------------------------------------------------

// CreateAttachmentRequest holds an uploaded file and the record it belongs to.
type CreateAttachmentRequest struct {
	ReferenceID   uuid.UUID
	ReferenceType string
	FileName      string
	Label         string
	Content       []byte
}

var referenceTypePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,49}$`)

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// AttachmentService implements the application-level use cases for attachments.
type AttachmentService struct {
	attachmentRepo domain.AttachmentRepository
	logger         zerolog.Logger
}

// NewAttachmentService constructs a new AttachmentService.
func NewAttachmentService(
	attachmentRepo domain.AttachmentRepository,
	logger zerolog.Logger,
) *AttachmentService {
	return &AttachmentService{
		attachmentRepo: attachmentRepo,
		logger:         logger.With().Str("service", "attachment").Logger(),
	}
}

// Create validates and stores an uploaded file.
func (s *AttachmentService) Create(
	ctx context.Context,
	tenantID uuid.UUID,
	uploadedBy *uuid.UUID,
	req CreateAttachmentRequest,
) (*domain.Attachment, error) {
	if req.ReferenceID == uuid.Nil || req.ReferenceType == "" {
		return nil, domain.ErrReferenceRequired
	}
	if !referenceTypePattern.MatchString(req.ReferenceType) {
		return nil, domain.ErrInvalidReferenceType
	}
	name := cleanFileName(req.FileName)
	if name == "" || utf8.RuneCountInString(name) > 255 {
		return nil, domain.ErrAttachmentName
	}
	if len(req.Content) == 0 {
		return nil, domain.ErrAttachmentEmpty
	}
	if len(req.Content) > domain.MaxAttachmentSize {
		return nil, domain.ErrAttachmentTooLarge
	}
	mimeType, ok := detectFileType(name, req.Content)
	if !ok {
		return nil, domain.ErrAttachmentType
	}
	if req.ReferenceType == domain.ReferenceEquipment || req.ReferenceType == domain.ReferenceEquipmentType {
		if mimeType != "application/pdf" && !strings.HasPrefix(mimeType, "image/") {
			return nil, domain.ErrEquipmentFileType
		}
	}
	label := cleanText(req.Label)
	if utf8.RuneCountInString(label) > domain.MaxAttachmentLabel {
		return nil, domain.ErrAttachmentLabel
	}
	// Only documents live in this service; other references belong to services
	// this one cannot query, so they are stored as given within the tenant.
	if req.ReferenceType == "document" {
		exists, err := s.attachmentRepo.DocumentExists(ctx, req.ReferenceID, tenantID)
		if err != nil {
			return nil, fmt.Errorf("check attachment reference: %w", err)
		}
		if !exists {
			return nil, domain.ErrAttachmentReference
		}
	}

	sum := sha256.Sum256(req.Content)
	att := &domain.Attachment{
		ID:            uuid.New(),
		TenantID:      tenantID,
		ReferenceID:   req.ReferenceID,
		ReferenceType: req.ReferenceType,
		FileName:      name,
		Label:         label,
		FileSize:      len(req.Content),
		MimeType:      mimeType,
		SHA256:        hex.EncodeToString(sum[:]),
		HasContent:    true,
		UploadedBy:    uploadedBy,
	}

	if err := s.attachmentRepo.Create(ctx, att, req.Content); err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Msg("failed to create attachment")
		return nil, fmt.Errorf("create attachment: %w", err)
	}

	s.logger.Info().
		Str("attachment_id", att.ID.String()).
		Str("tenant_id", tenantID.String()).
		Msg("attachment created")

	return att, nil
}

// GetByID retrieves an attachment by ID.
func (s *AttachmentService) GetByID(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) (*domain.Attachment, error) {
	att, err := s.attachmentRepo.GetByID(ctx, id, tenantID)
	if err != nil {
		s.logger.Error().Err(err).
			Str("attachment_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to get attachment")
		return nil, fmt.Errorf("get attachment: %w", err)
	}
	return att, nil
}

// Content returns the stored file. Rows from before real uploads have none.
func (s *AttachmentService) Content(ctx context.Context, id, tenantID uuid.UUID) (*domain.Attachment, []byte, error) {
	att, content, err := s.attachmentRepo.Content(ctx, id, tenantID)
	if err != nil {
		return nil, nil, fmt.Errorf("get attachment content: %w", err)
	}
	return att, content, nil
}

// ListByReference returns all attachments for a given reference.
func (s *AttachmentService) ListByReference(
	ctx context.Context,
	tenantID uuid.UUID,
	referenceID uuid.UUID,
	referenceType string,
) ([]*domain.Attachment, error) {
	attachments, err := s.attachmentRepo.ListByReference(ctx, tenantID, referenceID, referenceType)
	if err != nil {
		s.logger.Error().Err(err).
			Str("tenant_id", tenantID.String()).
			Str("reference_id", referenceID.String()).
			Msg("failed to list attachments")
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	return attachments, nil
}

// Delete deletes an attachment by ID.
func (s *AttachmentService) Delete(
	ctx context.Context,
	id uuid.UUID,
	tenantID uuid.UUID,
) error {
	if err := s.attachmentRepo.Delete(ctx, id, tenantID); err != nil {
		s.logger.Error().Err(err).
			Str("attachment_id", id.String()).
			Str("tenant_id", tenantID.String()).
			Msg("failed to delete attachment")
		return fmt.Errorf("delete attachment: %w", err)
	}

	s.logger.Info().
		Str("attachment_id", id.String()).
		Str("tenant_id", tenantID.String()).
		Msg("attachment deleted")

	return nil
}

// cleanFileName keeps the last path element and drops control characters.
func cleanFileName(name string) string {
	if index := strings.LastIndexAny(name, `/\`); index >= 0 {
		name = name[index+1:]
	}
	return cleanText(name)
}

// cleanText drops invalid, control and invisible characters.
func cleanText(text string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(text, "")))
}
