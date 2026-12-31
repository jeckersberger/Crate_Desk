package httphandler

import (
	"bytes"
	"encoding/json"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"io"
	"net/http"
	"unicode/utf8"
)

func readDispatchJSON(r *http.Request) (json.RawMessage, error) {
	raw, e := io.ReadAll(io.LimitReader(r.Body, 524289))
	if e != nil || len(raw) > 524288 || !utf8.Valid(raw) {
		return nil, apperrors.ErrBadRequest
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if transferJSONValue(d) != nil {
		return nil, apperrors.ErrBadRequest
	}
	if _, e = d.Token(); e != io.EOF {
		return nil, apperrors.ErrBadRequest
	}
	return raw, nil
}
func dispatchObject(raw json.RawMessage, keys []string, nullable map[string]bool, target any) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil || len(fields) != len(keys) {
		return apperrors.ErrBadRequest
	}
	for _, k := range keys {
		v, ok := fields[k]
		if !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) && !nullable[k] {
			return apperrors.ErrBadRequest
		}
	}
	if target != nil {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(target) != nil {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}
func validateDispatchJSON(action string, raw json.RawMessage) error {
	keys := []string{"operation_id", "action", "expected_revision"}
	var target any = &rental.CaseDispatchCommand{}
	switch action {
	case "create":
		keys = []string{"operation_id", "case_id", "project_id", "expected_case_revision", "expected_policy_revision", "lines", "notes"}
		target = &rental.CaseDispatchCreate{}
	case "policy":
		keys = []string{"operation_id", "expected_revision", "expected_case_revision", "case_type", "items"}
		target = &rental.CasePolicyCommand{}
	case "replace":
		keys = append(keys, "lines", "notes")
	case "prepare", "cancel":
	case "check":
		keys = append(keys, "measurements", "observations")
	case "checkout":
		keys = append(keys, "check_id", "check_sha256", "acknowledged_warning_ids", "expected_stock_revisions")
	case "return":
		keys = append(keys, "returns", "container_returned", "expected_stock_revisions")
	default:
		return apperrors.ErrBadRequest
	}
	if err := dispatchObject(raw, keys, nil, target); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	for key, value := range fields {
		var required []string
		nullable := map[string]bool{}
		switch key {
		case "lines":
			required = []string{"equipment_id", "allocation_id", "quantity", "from_location_id"}
			nullable["from_location_id"] = true
		case "items":
			required = []string{"equipment_id", "requirement_level"}
		case "measurements":
			required = []string{"equipment_id", "quantity"}
			nullable["quantity"] = true
		case "returns":
			required = []string{"equipment_id", "quantity", "disposition", "to_location_id"}
			nullable["to_location_id"] = true
		case "expected_stock_revisions":
			required = []string{"equipment_id", "expected_revision"}
		case "observations":
			var observations []map[string]json.RawMessage
			if json.Unmarshal(value, &observations) != nil {
				return apperrors.ErrBadRequest
			}
			for _, o := range observations {
				keys := []string{"kind", "value", "equipment_id"}
				if _, ok := o["rfid_revision"]; ok {
					keys = append(keys, "rfid_revision")
				}
				b, _ := json.Marshal(o)
				if dispatchObject(b, keys, map[string]bool{"equipment_id": true}, nil) != nil {
					return apperrors.ErrBadRequest
				}
			}
			continue
		default:
			continue
		}
		var rows []json.RawMessage
		if json.Unmarshal(value, &rows) != nil || rows == nil {
			return apperrors.ErrBadRequest
		}
		for _, row := range rows {
			if dispatchObject(row, required, nullable, nil) != nil {
				return apperrors.ErrBadRequest
			}
		}
	}
	_, err := postgres.ValidateCaseDispatch(action, raw)
	return err
}
