// Package testutil provides shared test helpers for all CrateDesk services.
package testutil

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// NewJSONRequest creates a new HTTP request with JSON content-type.
// body can be nil, a map, a struct, or an io.Reader.
func NewJSONRequest(method, path string, body any) *http.Request {
	var reader io.Reader
	switch v := body.(type) {
	case nil:
		reader = nil
	case io.Reader:
		reader = v
	default:
		data, err := json.Marshal(v)
		if err != nil {
			panic("testutil: failed to marshal request body: " + err.Error())
		}
		reader = bytes.NewReader(data)
	}

	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

// AssertStatus checks that the response recorder has the expected status code.
func AssertStatus(t *testing.T, w *httptest.ResponseRecorder, expected int) {
	t.Helper()
	if w.Code != expected {
		t.Errorf("status: got %d, want %d\nBody: %s", w.Code, expected, w.Body.String())
	}
}

// AssertBodyContains checks that the response body contains the given substring.
func AssertBodyContains(t *testing.T, w *httptest.ResponseRecorder, substring string) {
	t.Helper()
	if !bytes.Contains(w.Body.Bytes(), []byte(substring)) {
		t.Errorf("body should contain %q, got: %s", substring, w.Body.String())
	}
}

// AssertBodyNotContains checks that the response body does NOT contain the given substring.
func AssertBodyNotContains(t *testing.T, w *httptest.ResponseRecorder, substring string) {
	t.Helper()
	if bytes.Contains(w.Body.Bytes(), []byte(substring)) {
		t.Errorf("body should NOT contain %q, got: %s", substring, w.Body.String())
	}
}

// ParseEnvelope decodes the standard API response envelope and returns the data field.
func ParseEnvelope(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("failed to parse envelope: %v\nBody: %s", err, w.Body.String())
	}
	if env.Error != nil {
		return map[string]any{"_error_code": env.Error.Code, "_error_message": env.Error.Message}
	}
	var data map[string]any
	if err := json.Unmarshal(env.Data, &data); err != nil {
		// Might be an array — try that
		var arr []any
		if err2 := json.Unmarshal(env.Data, &arr); err2 != nil {
			t.Fatalf("failed to parse data: %v\nRaw: %s", err, string(env.Data))
		}
		return map[string]any{"_array": arr}
	}
	return data
}

// ParseEnvelopeArray decodes the standard API response envelope and returns data as array.
func ParseEnvelopeArray(t *testing.T, w *httptest.ResponseRecorder) []any {
	t.Helper()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("failed to parse envelope: %v\nBody: %s", err, w.Body.String())
	}
	var arr []any
	if err := json.Unmarshal(env.Data, &arr); err != nil {
		t.Fatalf("data is not an array: %v\nRaw: %s", err, string(env.Data))
	}
	return arr
}
