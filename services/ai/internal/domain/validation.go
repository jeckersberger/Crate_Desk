package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Valid prediction types.
var validPredictionTypes = map[string]bool{
	"demand_forecast":        true,
	"maintenance_prediction": true,
	"pricing_suggestion":     true,
	"utilization_forecast":   true,
}

// ---------------------------------------------------------------------------
// AIPrediction
// ---------------------------------------------------------------------------

func validatePrediction(p *AIPrediction) error {
	if p.TenantID == uuid.Nil {
		return errors.New("tenant_id is required")
	}
	if p.Type == "" {
		return errors.New("type is required")
	}
	if !validPredictionTypes[p.Type] {
		return fmt.Errorf("invalid prediction type: %s", p.Type)
	}
	if p.Confidence < 0 || p.Confidence > 1 {
		return fmt.Errorf("confidence must be between 0 and 1, got %f", p.Confidence)
	}
	return nil
}

// ---------------------------------------------------------------------------
// AISuggestion
// ---------------------------------------------------------------------------

func validateSuggestion(s *AISuggestion) error {
	if s.Type == "" {
		return ErrTypeRequired
	}
	if s.Title == "" {
		return ErrTitleRequired
	}
	return nil
}

// transitionSuggestionStatus moves a suggestion from its current status to
// the target status, enforcing the state machine:
//
//	pending -> accepted  (requires accepter)
//	pending -> dismissed
//
// All other transitions are invalid.
func transitionSuggestionStatus(s *AISuggestion, target string, accepter *uuid.UUID) error {
	if s.Status != "pending" {
		return fmt.Errorf("cannot transition from %q to %q: only pending suggestions can be changed", s.Status, target)
	}
	switch target {
	case "accepted":
		if accepter == nil {
			return errors.New("accepter is required when accepting a suggestion")
		}
		now := time.Now()
		s.Status = "accepted"
		s.AcceptedBy = accepter
		s.AcceptedAt = &now
	case "dismissed":
		s.Status = "dismissed"
	default:
		return fmt.Errorf("invalid target status: %s", target)
	}
	return nil
}

// ---------------------------------------------------------------------------
// AITrainingData
// ---------------------------------------------------------------------------

func validateTrainingData(td *AITrainingData) error {
	if td.Type == "" {
		return errors.New("type is required")
	}
	if len(td.InputData) == 0 {
		return errors.New("input_data is required")
	}
	if len(td.OutputData) == 0 {
		return errors.New("output_data is required")
	}
	if !json.Valid(td.InputData) {
		return errors.New("input_data is not valid JSON")
	}
	if !json.Valid(td.OutputData) {
		return errors.New("output_data is not valid JSON")
	}
	return nil
}

// ---------------------------------------------------------------------------
// PacklistSuggestRequest
// ---------------------------------------------------------------------------

func validatePacklistRequest(req *PacklistSuggestRequest) error {
	if req.Project.ProjectID == "" {
		return ErrProjectIDRequired
	}
	if len(req.Candidates) == 0 {
		return ErrNoCandidates
	}
	return nil
}

func validatePacklistSuggestion(s *PacklistSuggestion) error {
	if s.Quantity < 1 {
		return fmt.Errorf("quantity must be >= 1, got %d", s.Quantity)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Filter defaults
// ---------------------------------------------------------------------------

func applyPredictionFilterDefaults(f PredictionFilter) PredictionFilter {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 20
	}
	return f
}

func applySuggestionFilterDefaults(f SuggestionFilter) SuggestionFilter {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 20
	}
	return f
}
