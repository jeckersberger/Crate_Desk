package domain

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// AIPrediction validation
// ---------------------------------------------------------------------------

func TestAIPrediction_RequiredFields(t *testing.T) {
	tests := []struct {
		name    string
		pred    AIPrediction
		wantErr string
	}{
		{
			name:    "missing type",
			pred:    AIPrediction{ID: uuid.New(), TenantID: uuid.New(), Confidence: 0.8},
			wantErr: "type is required",
		},
		{
			name:    "missing tenant_id",
			pred:    AIPrediction{ID: uuid.New(), Type: "demand_forecast"},
			wantErr: "tenant_id is required",
		},
		{
			name: "valid prediction",
			pred: AIPrediction{
				ID:         uuid.New(),
				TenantID:   uuid.New(),
				Type:       "demand_forecast",
				Prediction: json.RawMessage(`{"value":42}`),
				Confidence: 0.85,
				CreatedAt:  time.Now(),
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePrediction(&tt.pred)
			if tt.wantErr == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Errorf("got error %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestAIPrediction_ConfidenceBounds(t *testing.T) {
	tests := []struct {
		name       string
		confidence float64
		valid      bool
	}{
		{"zero", 0.0, true},
		{"mid", 0.5, true},
		{"one", 1.0, true},
		{"negative", -0.1, false},
		{"over one", 1.1, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &AIPrediction{
				ID:         uuid.New(),
				TenantID:   uuid.New(),
				Type:       "demand_forecast",
				Prediction: json.RawMessage(`{}`),
				Confidence: tt.confidence,
			}
			err := validatePrediction(p)
			if tt.valid && err != nil {
				t.Errorf("confidence %v should be valid, got: %v", tt.confidence, err)
			}
			if !tt.valid && err == nil {
				t.Errorf("confidence %v should be invalid", tt.confidence)
			}
		})
	}
}

func TestAIPrediction_ValidTypes(t *testing.T) {
	validTypes := []string{
		"demand_forecast",
		"maintenance_prediction",
		"pricing_suggestion",
		"utilization_forecast",
	}
	for _, typ := range validTypes {
		t.Run(typ, func(t *testing.T) {
			p := &AIPrediction{
				ID:         uuid.New(),
				TenantID:   uuid.New(),
				Type:       typ,
				Prediction: json.RawMessage(`{}`),
				Confidence: 0.9,
			}
			if err := validatePrediction(p); err != nil {
				t.Errorf("type %q should be valid, got: %v", typ, err)
			}
		})
	}

	t.Run("invalid type", func(t *testing.T) {
		p := &AIPrediction{
			ID:         uuid.New(),
			TenantID:   uuid.New(),
			Type:       "invalid_type",
			Prediction: json.RawMessage(`{}`),
			Confidence: 0.5,
		}
		if err := validatePrediction(p); err == nil {
			t.Error("invalid type should return error")
		}
	})
}

// ---------------------------------------------------------------------------
// AISuggestion status transitions
// ---------------------------------------------------------------------------

func TestAISuggestion_StatusTransitions(t *testing.T) {
	userID := uuid.New()
	tests := []struct {
		name      string
		from      string
		to        string
		accepter  *uuid.UUID
		wantValid bool
	}{
		{"pending to accepted", "pending", "accepted", &userID, true},
		{"pending to dismissed", "pending", "dismissed", nil, true},
		{"accepted to dismissed", "accepted", "dismissed", nil, false},
		{"dismissed to accepted", "dismissed", "accepted", &userID, false},
		{"accepted to pending", "accepted", "pending", nil, false},
		{"dismissed to pending", "dismissed", "pending", nil, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sug := &AISuggestion{
				ID:       uuid.New(),
				TenantID: uuid.New(),
				Type:     "equipment_suggestion",
				Title:    "Add more speakers",
				Status:   tt.from,
			}
			err := transitionSuggestionStatus(sug, tt.to, tt.accepter)
			if tt.wantValid && err != nil {
				t.Errorf("transition %s->%s should be valid, got: %v", tt.from, tt.to, err)
			}
			if !tt.wantValid && err == nil {
				t.Errorf("transition %s->%s should be invalid", tt.from, tt.to)
			}
		})
	}
}

func TestAISuggestion_AcceptSetsTimestamp(t *testing.T) {
	userID := uuid.New()
	sug := &AISuggestion{
		ID:       uuid.New(),
		TenantID: uuid.New(),
		Type:     "equipment_suggestion",
		Title:    "Use LED wall instead",
		Status:   "pending",
	}

	before := time.Now()
	err := transitionSuggestionStatus(sug, "accepted", &userID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if sug.AcceptedBy == nil || *sug.AcceptedBy != userID {
		t.Error("AcceptedBy should be set to the user ID")
	}
	if sug.AcceptedAt == nil {
		t.Fatal("AcceptedAt should be set")
	}
	if sug.AcceptedAt.Before(before) {
		t.Error("AcceptedAt should be >= time before call")
	}
}

func TestAISuggestion_AcceptRequiresUser(t *testing.T) {
	sug := &AISuggestion{
		ID:       uuid.New(),
		TenantID: uuid.New(),
		Type:     "equipment_suggestion",
		Title:    "Add subwoofers",
		Status:   "pending",
	}

	err := transitionSuggestionStatus(sug, "accepted", nil)
	if err == nil {
		t.Error("accepting without a user should return error")
	}
}

func TestAISuggestion_RequiredFields(t *testing.T) {
	tests := []struct {
		name    string
		sug     AISuggestion
		wantErr string
	}{
		{
			name:    "missing type",
			sug:     AISuggestion{ID: uuid.New(), TenantID: uuid.New(), Title: "test"},
			wantErr: ErrTypeRequired.Error(),
		},
		{
			name:    "missing title",
			sug:     AISuggestion{ID: uuid.New(), TenantID: uuid.New(), Type: "equipment_suggestion"},
			wantErr: ErrTitleRequired.Error(),
		},
		{
			name: "valid suggestion",
			sug: AISuggestion{
				ID:       uuid.New(),
				TenantID: uuid.New(),
				Type:     "equipment_suggestion",
				Title:    "Replace old cables",
				Status:   "pending",
				Data:     json.RawMessage(`{}`),
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSuggestion(&tt.sug)
			if tt.wantErr == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Errorf("got error %v, want %q", err, tt.wantErr)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// AITrainingData validation
// ---------------------------------------------------------------------------

func TestAITrainingData_RequiredFields(t *testing.T) {
	tests := []struct {
		name    string
		td      AITrainingData
		wantErr string
	}{
		{
			name:    "missing type",
			td:      AITrainingData{ID: uuid.New(), TenantID: uuid.New(), InputData: json.RawMessage(`{}`)},
			wantErr: "type is required",
		},
		{
			name:    "missing input_data",
			td:      AITrainingData{ID: uuid.New(), TenantID: uuid.New(), Type: "demand"},
			wantErr: "input_data is required",
		},
		{
			name:    "missing output_data",
			td:      AITrainingData{ID: uuid.New(), TenantID: uuid.New(), Type: "demand", InputData: json.RawMessage(`{"x":1}`)},
			wantErr: "output_data is required",
		},
		{
			name: "valid training data",
			td: AITrainingData{
				ID:         uuid.New(),
				TenantID:   uuid.New(),
				Type:       "demand",
				InputData:  json.RawMessage(`{"project":"fest"}`),
				OutputData: json.RawMessage(`{"qty":10}`),
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateTrainingData(&tt.td)
			if tt.wantErr == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Errorf("got error %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestAITrainingData_InvalidJSON(t *testing.T) {
	td := &AITrainingData{
		ID:         uuid.New(),
		TenantID:   uuid.New(),
		Type:       "demand",
		InputData:  json.RawMessage(`not-json`),
		OutputData: json.RawMessage(`{"ok":true}`),
	}
	if err := validateTrainingData(td); err == nil {
		t.Error("invalid JSON in input_data should return error")
	}

	td.InputData = json.RawMessage(`{"ok":true}`)
	td.OutputData = json.RawMessage(`not-json`)
	if err := validateTrainingData(td); err == nil {
		t.Error("invalid JSON in output_data should return error")
	}
}

// ---------------------------------------------------------------------------
// PacklistSuggestRequest validation
// ---------------------------------------------------------------------------

func TestPacklistSuggestRequest_Validation(t *testing.T) {
	tests := []struct {
		name    string
		req     PacklistSuggestRequest
		wantErr string
	}{
		{
			name: "missing project_id",
			req: PacklistSuggestRequest{
				Project:    ProjectSummary{Title: "Fest"},
				Candidates: []EquipmentCandidate{{EquipmentTypeID: "1", Name: "Speaker", AvailableQty: 5}},
			},
			wantErr: ErrProjectIDRequired.Error(),
		},
		{
			name: "empty candidates",
			req: PacklistSuggestRequest{
				Project: ProjectSummary{ProjectID: "proj-1", Title: "Fest"},
			},
			wantErr: ErrNoCandidates.Error(),
		},
		{
			name: "valid request",
			req: PacklistSuggestRequest{
				Project:    ProjectSummary{ProjectID: "proj-1", Title: "Fest", DateFrom: "2026-05-01", DateTo: "2026-05-03"},
				Candidates: []EquipmentCandidate{{EquipmentTypeID: "1", Name: "Speaker", AvailableQty: 5}},
			},
			wantErr: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePacklistRequest(&tt.req)
			if tt.wantErr == "" && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr) {
				t.Errorf("got error %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestPacklistSuggestion_QuantityBounds(t *testing.T) {
	sug := PacklistSuggestion{EquipmentTypeID: "eq-1", Quantity: 0}
	if err := validatePacklistSuggestion(&sug); err == nil {
		t.Error("quantity 0 should be invalid")
	}

	sug.Quantity = -1
	if err := validatePacklistSuggestion(&sug); err == nil {
		t.Error("negative quantity should be invalid")
	}

	sug.Quantity = 3
	if err := validatePacklistSuggestion(&sug); err != nil {
		t.Errorf("quantity 3 should be valid, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// PredictionFilter defaults
// ---------------------------------------------------------------------------

func TestPredictionFilter_Defaults(t *testing.T) {
	f := PredictionFilter{}
	f = applyPredictionFilterDefaults(f)
	if f.Page != 1 {
		t.Errorf("default page = %d, want 1", f.Page)
	}
	if f.PerPage != 20 {
		t.Errorf("default per_page = %d, want 20", f.PerPage)
	}
}

func TestSuggestionFilter_Defaults(t *testing.T) {
	f := SuggestionFilter{}
	f = applySuggestionFilterDefaults(f)
	if f.Page != 1 {
		t.Errorf("default page = %d, want 1", f.Page)
	}
	if f.PerPage != 20 {
		t.Errorf("default per_page = %d, want 20", f.PerPage)
	}
}

// ---------------------------------------------------------------------------
// Domain errors
// ---------------------------------------------------------------------------

func TestDomainErrors_NotNil(t *testing.T) {
	errs := []error{
		ErrPredictionNotFound,
		ErrSuggestionNotFound,
		ErrTypeRequired,
		ErrTitleRequired,
		ErrAIDisabled,
		ErrOllamaUnavailable,
		ErrNoCandidates,
		ErrProjectIDRequired,
	}
	for _, e := range errs {
		if e == nil {
			t.Error("domain error should not be nil")
		}
		if e.Error() == "" {
			t.Error("domain error message should not be empty")
		}
	}
}
