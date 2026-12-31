package httphandler_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
)

// ---------------------------------------------------------------------------
// ScanResolve — Resolve by barcode
// ---------------------------------------------------------------------------

func TestScanResolve_ByBarcode(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	eq := h.seedEquipment(id, "Scannable Item")

	req := testutil.NewJSONRequest("GET", "/api/v1/scan/resolve/"+eq.Barcode, nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "Scannable Item")
}

// ---------------------------------------------------------------------------
// ScanResolve — Resolve by RFID tag
// ---------------------------------------------------------------------------

func TestScanResolve_ByRFID(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	eq := h.seedEquipment(id, "RFID Scan Item")
	eq.RFIDTag = "RFID-SCAN-001"

	req := testutil.NewJSONRequest("GET", "/api/v1/scan/resolve/RFID-SCAN-001", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "RFID Scan Item")
}

// ---------------------------------------------------------------------------
// ScanResolve — Resolve by serial number
// ---------------------------------------------------------------------------

func TestScanResolve_BySerialNumber(t *testing.T) {
	h := newTestHarness()
	id := uuid.New()
	eq := h.seedEquipment(id, "SN Scan Item")

	req := testutil.NewJSONRequest("GET", "/api/v1/scan/resolve/"+eq.SerialNumber, nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "SN Scan Item")
}

// ---------------------------------------------------------------------------
// ScanResolve — Not found
// ---------------------------------------------------------------------------

func TestScanResolve_NotFound(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/scan/resolve/UNKNOWN-IDENTIFIER", nil)
	req.Header.Set("Authorization", "Bearer "+h.adminToken())
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// ---------------------------------------------------------------------------
// ScanResolve — No auth
// ---------------------------------------------------------------------------

func TestScanResolve_NoAuth(t *testing.T) {
	h := newTestHarness()

	req := testutil.NewJSONRequest("GET", "/api/v1/scan/resolve/some-code", nil)
	w := h.do(req)

	testutil.AssertStatus(t, w, 401)
}
