package application

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/expense/internal/domain"
)

type CreateCategoryRequest struct {
	Name        string `json:"name"`
	Code        string `json:"code"`
	Description string `json:"description"`
}

type UpdateCategoryRequest struct {
	Name        *string `json:"name"`
	Code        *string `json:"code"`
	Description *string `json:"description"`
	IsActive    *bool   `json:"is_active"`
}

// defaultCategories sind Vorschläge mit üblichen SKR03-Konten.
var defaultCategories = []CreateCategoryRequest{
	{Name: "Miete", Code: "4210"},
	{Name: "Versicherung", Code: "4360"},
	{Name: "Fahrzeug", Code: "4500"},
	{Name: "Material", Code: "4980"},
	{Name: "Freelancer und Fremdleistungen", Code: "3100"},
	{Name: "Büro", Code: "4930"},
	{Name: "Reisekosten", Code: "4670"},
	{Name: "Bewirtung", Code: "4650"},
	{Name: "Sonstiges", Code: "4900"},
}

type CategoryService struct {
	repo   domain.ExpenseCategoryRepository
	logger zerolog.Logger
}

func NewCategoryService(repo domain.ExpenseCategoryRepository, logger zerolog.Logger) *CategoryService {
	return &CategoryService{repo, logger.With().Str("service", "expense-category").Logger()}
}

func (s *CategoryService) Create(ctx context.Context, tenantID uuid.UUID, req CreateCategoryRequest) (*domain.ExpenseCategory, error) {
	category := &domain.ExpenseCategory{
		ID: uuid.New(), TenantID: tenantID, Name: req.Name, Code: req.Code, Description: req.Description, IsActive: true,
	}
	if err := s.check(ctx, category); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, category); err != nil {
		return nil, err
	}
	return category, nil
}

// CreateDefaults legt fehlende Standardkategorien an und liefert alle Kategorien.
func (s *CategoryService) CreateDefaults(ctx context.Context, tenantID uuid.UUID) ([]*domain.ExpenseCategory, error) {
	existing, err := s.repo.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	for _, request := range defaultCategories {
		if nameTaken(existing, request.Name, uuid.Nil) {
			continue
		}
		if _, err := s.Create(ctx, tenantID, request); err != nil {
			return nil, err
		}
	}
	return s.repo.List(ctx, tenantID)
}

func (s *CategoryService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.ExpenseCategory, error) {
	return s.repo.GetByID(ctx, id, tenantID)
}

func (s *CategoryService) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.ExpenseCategory, error) {
	return s.repo.List(ctx, tenantID)
}

func (s *CategoryService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateCategoryRequest) (*domain.ExpenseCategory, error) {
	category, err := s.repo.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	set(&category.Name, req.Name)
	set(&category.Code, req.Code)
	set(&category.Description, req.Description)
	set(&category.IsActive, req.IsActive)
	if err := s.check(ctx, category); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, category); err != nil {
		return nil, err
	}
	return category, nil
}

func (s *CategoryService) check(ctx context.Context, category *domain.ExpenseCategory) error {
	category.Name, category.Code = strings.TrimSpace(category.Name), strings.TrimSpace(category.Code)
	if category.Name == "" {
		return domain.Invalid("Bitte einen Namen für die Kategorie angeben.")
	}
	if err := domain.CheckText("Name", category.Name, 255); err != nil {
		return err
	}
	if err := domain.CheckText("Konto", category.Code, 20); err != nil {
		return err
	}
	if err := domain.CheckText("Beschreibung", category.Description, 2000); err != nil {
		return err
	}
	existing, err := s.repo.List(ctx, category.TenantID)
	if err != nil {
		return err
	}
	if nameTaken(existing, category.Name, category.ID) {
		return domain.Conflict("Eine Kategorie mit diesem Namen gibt es bereits.")
	}
	return nil
}

func nameTaken(existing []*domain.ExpenseCategory, name string, except uuid.UUID) bool {
	for _, category := range existing {
		if category.ID != except && strings.EqualFold(category.Name, name) {
			return true
		}
	}
	return false
}
