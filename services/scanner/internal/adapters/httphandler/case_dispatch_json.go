package httphandler

import (
	"bytes"
	"encoding/json"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"io"
	"net/http"
	"unicode/utf8"
)

// Validate presence before typed forwarding: absent/null quantities or stock
// revisions must never turn into zero, nor an omitted destination into null.
func caseWireObject(raw json.RawMessage, keys []string, nullable string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil || len(fields) != len(keys) {
		return nil, apperrors.ErrBadRequest
	}
	for _, key := range keys {
		value, ok := fields[key]
		if !ok || key != nullable && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, apperrors.ErrBadRequest
		}
	}
	return fields, nil
}

func validateCaseMovementJSON(raw json.RawMessage) error {
	var header struct {
		Action string `json:"action"`
	}
	if json.Unmarshal(raw, &header) != nil {
		return apperrors.ErrBadRequest
	}
	keys := []string{"operation_id", "action", "expected_revision", "expected_stock_revisions"}
	switch header.Action {
	case "checkout":
		keys = append(keys, "check_id", "check_sha256", "acknowledged_warning_ids")
	case "return":
		keys = append(keys, "returns", "container_returned")
	default:
		return apperrors.ErrBadRequest
	}
	fields, err := caseWireObject(raw, keys, "")
	if err != nil {
		return err
	}
	for _, key := range []string{"expected_stock_revisions", "returns"} {
		value, ok := fields[key]
		if !ok {
			continue
		}
		var rows []json.RawMessage
		if json.Unmarshal(value, &rows) != nil || rows == nil {
			return apperrors.ErrBadRequest
		}
		required := []string{"equipment_id", "expected_revision"}
		nullable := ""
		if key == "returns" {
			required = []string{"equipment_id", "quantity", "disposition", "to_location_id"}
			nullable = "to_location_id"
		}
		for _, row := range rows {
			if _, err = caseWireObject(row, required, nullable); err != nil {
				return err
			}
		}
	}
	return nil
}

func decodeCaseMovement(r *http.Request, command *rental.CaseDispatchCommand) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 524289))
	if err != nil || len(raw) > 524288 || !utf8.Valid(raw) {
		return apperrors.ErrBadRequest
	}
	if err = validateCaseMovementJSON(raw); err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return decodeSessionEvidence(r, command)
}
