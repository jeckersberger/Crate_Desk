package rental

import "encoding/json"

// MarshalJSON preserves required empty arrays across typed scanner proxies.
func (c CaseDispatchCommand) MarshalJSON() ([]byte, error) {
	m := map[string]any{"operation_id": c.OperationID, "action": c.Action, "expected_revision": c.ExpectedRevision}
	switch c.Action {
	case "replace":
		m["lines"] = c.Lines
		m["notes"] = c.Notes
	case "check":
		m["measurements"] = c.Measurements
		m["observations"] = c.Observations
	case "checkout":
		m["check_id"] = c.CheckID
		m["check_sha256"] = c.CheckSHA256
		m["acknowledged_warning_ids"] = c.AcknowledgedWarningIDs
		m["expected_stock_revisions"] = c.ExpectedStockRevisions
	case "return":
		m["returns"] = c.Returns
		m["container_returned"] = c.ContainerReturned
		m["expected_stock_revisions"] = c.ExpectedStockRevisions
	}
	return json.Marshal(m)
}
