package application

import (
	"context"
	stderrors "errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

const (
	maxChecklistItems = 200
	maxChecklistText  = 300
)

type ProjectChecklistService struct {
	repo domain.ProjectChecklistRepository
}

func NewProjectChecklistService(repo domain.ProjectChecklistRepository) *ProjectChecklistService {
	return &ProjectChecklistService{repo: repo}
}

type SaveChecklistRequest struct {
	ExpectedRevision int64                  `json:"expected_revision"`
	Items            []domain.ChecklistItem `json:"items"`
}

func (s *ProjectChecklistService) Get(ctx context.Context, tenant, project uuid.UUID) (*domain.ProjectChecklist, error) {
	return checklistResult(s.repo.GetChecklist(ctx, tenant, project))
}

func (s *ProjectChecklistService) Save(ctx context.Context, tenant, user, project uuid.UUID, req SaveChecklistRequest) (*domain.ProjectChecklist, error) {
	if req.ExpectedRevision < 0 || len(req.Items) > maxChecklistItems {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Die Checkliste darf höchstens 200 Punkte haben")
	}
	items := make([]domain.ChecklistItem, 0, len(req.Items))
	for _, item := range req.Items {
		item.Text = strings.TrimSpace(item.Text)
		if item.Text == "" || utf8.RuneCountInString(item.Text) > maxChecklistText {
			return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Jeder Punkt der Checkliste braucht einen Text mit höchstens 300 Zeichen")
		}
		items = append(items, item)
	}
	return checklistResult(s.repo.SaveChecklist(ctx, tenant, user, project, req.ExpectedRevision, items))
}

func checklistResult(list *domain.ProjectChecklist, err error) (*domain.ProjectChecklist, error) {
	switch {
	case stderrors.Is(err, domain.ErrProjectNotFound):
		return nil, apperrors.ErrNotFound
	case stderrors.Is(err, domain.ErrChecklistChanged):
		return nil, apperrors.New("CHECKLIST_CHANGED", "Die Checkliste wurde inzwischen geändert. Bitte neu laden.", http.StatusConflict)
	}
	return list, err
}
