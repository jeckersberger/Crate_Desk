package application

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/notification/internal/domain"
)

// MailService reads and organises stored messages. Read state, archive and
// project live only in CrateDesk; the mail server is never changed.
type MailService struct {
	repo     domain.MailMessageRepository
	projects domain.ProjectLookup
}

func NewMailService(repo domain.MailMessageRepository, projects domain.ProjectLookup) *MailService {
	return &MailService{repo: repo, projects: projects}
}

func (s *MailService) List(ctx context.Context, actor domain.Actor, filter domain.MailFilter) ([]*domain.MailMessage, int64, error) {
	filter.Search = strings.TrimSpace(filter.Search)
	if len(filter.Search) > 200 {
		return nil, 0, badRequest("Der Suchbegriff ist zu lang.")
	}
	items, total, err := s.repo.List(ctx, actor, filter)
	for _, m := range items {
		describeStatus(m)
	}
	return items, total, err
}

func (s *MailService) UnreadCounts(ctx context.Context, actor domain.Actor) (*domain.MailUnreadCounts, error) {
	return s.repo.UnreadCounts(ctx, actor)
}

func (s *MailService) Get(ctx context.Context, actor domain.Actor, id uuid.UUID) (*domain.MailMessage, error) {
	return described(s.repo.Get(ctx, actor, id))
}

func (s *MailService) Attachment(ctx context.Context, actor domain.Actor, messageID, attachmentID uuid.UUID) (*domain.MailAttachment, error) {
	return s.repo.GetAttachment(ctx, actor, messageID, attachmentID)
}

func (s *MailService) SetRead(ctx context.Context, actor domain.Actor, id uuid.UUID, read bool) (*domain.MailMessage, error) {
	if err := s.repo.SetRead(ctx, actor, id, read); err != nil {
		return nil, err
	}
	return s.Get(ctx, actor, id)
}

func (s *MailService) SetArchived(ctx context.Context, actor domain.Actor, id uuid.UUID, archived bool) (*domain.MailMessage, error) {
	if err := s.repo.SetArchived(ctx, actor, id, archived); err != nil {
		return nil, err
	}
	return s.Get(ctx, actor, id)
}

// SetProject links a message to a project the caller may see; nil removes the link.
func (s *MailService) SetProject(ctx context.Context, actor domain.Actor, authorization string, id uuid.UUID, projectID *uuid.UUID) (*domain.MailMessage, error) {
	name := ""
	if projectID != nil {
		var err error
		if name, err = s.projects.Name(ctx, authorization, actor.TenantID, *projectID); err != nil {
			return nil, err
		}
	}
	if err := s.repo.SetProject(ctx, actor, id, projectID, name); err != nil {
		return nil, err
	}
	return s.Get(ctx, actor, id)
}

func describeStatus(m *domain.MailMessage) *domain.MailMessage {
	if m != nil {
		m.StatusText = domain.MailCodeText(m.StatusCode)
	}
	return m
}

func described(m *domain.MailMessage, err error) (*domain.MailMessage, error) {
	return describeStatus(m), err
}
