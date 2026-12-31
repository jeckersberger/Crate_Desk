package application

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

func text(value string) *string { return &value }

func badRequest(err error) bool {
	var app *apperrors.AppError
	return errors.As(err, &app) && app.HTTPStatus == http.StatusBadRequest
}

func TestCreateProjectRejectsInvalidInput(t *testing.T) {
	service := NewProjectService(&mockProjectRepo{createFn: func(context.Context, *domain.Project) error {
		t.Fatal("invalid project reached the database")
		return nil
	}}, &mockEquipmentRepo{}, &mockPacklistRepo{}, zerolog.Nop())
	for name, req := range map[string]CreateProjectRequest{
		"blank name":       {Name: "  "},
		"long name":        {Name: strings.Repeat("ü", 256)},
		"long number":      {Name: "A", ProjectNumber: strings.Repeat("1", 51)},
		"negative budget":  {Name: "A", Budget: -50000},
		"excessive budget": {Name: "A", Budget: 99999999999999},
		"unknown date":     {Name: "A", StartDate: text("morgen")},
		"impossible date":  {Name: "A", StartDate: text("31.02.2026")},
		"reversed period":  {Name: "A", StartDate: text("2026-04-10"), EndDate: text("2026-04-09")},
	} {
		if _, err := service.Create(context.Background(), uuid.New(), req); !badRequest(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCreateProjectAcceptsGermanDatesAndUmlautLimit(t *testing.T) {
	service := NewProjectService(&mockProjectRepo{}, &mockEquipmentRepo{}, &mockPacklistRepo{}, zerolog.Nop())
	p, err := service.Create(context.Background(), uuid.New(), CreateProjectRequest{Name: strings.Repeat("ü", 255), StartDate: text("10.04.2026"), EndDate: text("2026-04-11"), SetupDate: text("")})
	if err != nil {
		t.Fatal(err)
	}
	if p.StartDate.Format("2006-01-02") != "2026-04-10" || p.EndDate.Format("2006-01-02") != "2026-04-11" || p.SetupDate != nil {
		t.Fatalf("dates: %v %v %v", p.StartDate, p.EndDate, p.SetupDate)
	}
}

func TestUpdateProjectRejectsInvalidInput(t *testing.T) {
	service := NewProjectService(&mockProjectRepo{updateFn: func(context.Context, *domain.Project) error {
		t.Fatal("invalid project reached the database")
		return nil
	}}, &mockEquipmentRepo{}, &mockPacklistRepo{}, zerolog.Nop())
	negative, excessive := int64(-1), int64(99999999999999)
	for name, req := range map[string]UpdateProjectRequest{
		"blank name":       {Name: text("")},
		"long name":        {Name: text(strings.Repeat("a", 2000))},
		"negative budget":  {Budget: &negative},
		"excessive budget": {Budget: &excessive},
		"reversed period":  {StartDate: text("2026-04-10"), EndDate: text("2026-04-09")},
	} {
		if _, err := service.Update(context.Background(), uuid.New(), uuid.New(), req); !badRequest(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
