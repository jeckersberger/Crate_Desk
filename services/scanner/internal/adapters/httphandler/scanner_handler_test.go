package httphandler_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/application"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// ---------------------------------------------------------------------------
// testHarness
// ---------------------------------------------------------------------------

type testHarness struct {
	router      *chi.Mux
	eventRepo   *mockScanEventRepo
	sessionRepo *mockScanSessionRepo
	deviceRepo  *mockScannerDeviceRepo
	tenantID    uuid.UUID
	userID      uuid.UUID
}

func newTestHarness(gateways ...application.RentalGateway) *testHarness {
	logger := zerolog.New(os.Stderr).Level(zerolog.Disabled)

	eventRepo := newMockScanEventRepo()
	sessionRepo := newMockScanSessionRepo()
	deviceRepo := newMockScannerDeviceRepo()

	var gateway application.RentalGateway = &handlerRental{}
	if len(gateways) > 0 {
		gateway = gateways[0]
	}
	scanService := application.NewScanService(eventRepo, deviceRepo, "", logger, gateway)
	sessionService := application.NewSessionService(sessionRepo, logger, "")
	deviceService := application.NewDeviceService(deviceRepo, logger)

	scanHandler := httphandler.NewScanHandler(scanService, logger)
	sessionHandler := httphandler.NewSessionHandler(sessionService, logger)
	deviceHandler := httphandler.NewDeviceHandler(deviceService, logger)

	healthHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`{"status":"ok"}`))
	})

	noopMiddleware := func(next http.Handler) http.Handler { return next }

	router := httphandler.NewRouter(
		scanHandler,
		deviceHandler,
		sessionHandler,
		healthHandler,
		healthHandler,
		testutil.TestJWTMiddleware(),
		noopMiddleware, // CORS
		noopMiddleware, // Recovery
		noopMiddleware, // RequestID
	)

	tenantID := uuid.New()
	userID := uuid.New()

	return &testHarness{
		router:      router,
		eventRepo:   eventRepo,
		sessionRepo: sessionRepo,
		deviceRepo:  deviceRepo,
		tenantID:    tenantID,
		userID:      userID,
	}
}

func (h *testHarness) token(role string) string {
	return testutil.MakeTestToken(h.userID, h.tenantID, "test@test.de", role)
}

func (h *testHarness) do(req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// =========================================================================
// Health
// =========================================================================

func TestHealth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/health", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 200)
}

// =========================================================================
// Scan
// =========================================================================

func TestScan_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/scan", map[string]any{
		"device_id": "DEV-001",
		"barcode":   "EQ-12345",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "EQ-12345")
}

func TestScan_MissingIdentifier(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/scan", map[string]any{
		"device_id": "DEV-001",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestScan_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/scan", map[string]any{
		"device_id": "DEV-001",
		"barcode":   "EQ-12345",
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

// =========================================================================
// Checkout
// =========================================================================

func TestCheckout_Success(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()
	projID := uuid.New()

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkout", map[string]any{
		"operation_id": uuid.NewString(),
		"device_id":    "DEV-001",
		"project_id":   projID.String(),
		"items": []map[string]any{
			{"equipment_id": eqID.String(), "barcode": "BC-001"},
		},
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

func TestCheckout_MissingProjectID(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkout", map[string]any{
		"device_id": "DEV-001",
		"items":     []map[string]any{},
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// =========================================================================
// Checkin
// =========================================================================

func TestCheckin_Success(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/checkin", map[string]any{
		"operation_id": uuid.NewString(),
		"device_id":    "DEV-001",
		"items": []map[string]any{
			{
				"equipment_id":     eqID.String(),
				"barcode":          "BC-002",
				"condition_rating": 4,
			},
		},
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
}

// =========================================================================
// BulkSync + Dedup
// =========================================================================

func TestBulkSync_Success(t *testing.T) {
	h := newTestHarness()
	ts := time.Now()

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/bulk", map[string]any{
		"events": []map[string]any{
			{
				"event_id":  uuid.New().String(),
				"device_id": "DEV-001",
				"barcode":   "BC-100",
				"action":    "scan",
				"timestamp": ts.Format(time.RFC3339),
			},
			{
				"event_id":     uuid.New().String(),
				"device_id":    "DEV-001",
				"barcode":      "BC-101",
				"equipment_id": uuid.NewString(),
				"action":       "checkin",
				"timestamp":    ts.Add(time.Second).Format(time.RFC3339),
			},
		},
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, `"inserted":2`)
	testutil.AssertBodyContains(t, w, `"skipped":0`)
}

func TestBulkSync_DedupByEventID(t *testing.T) {
	h := newTestHarness()
	eventID := uuid.New().String()
	ts := time.Now()

	// First sync: should insert.
	req1 := testutil.NewJSONRequest("POST", "/api/v1/scanner/bulk", map[string]any{
		"events": []map[string]any{
			{
				"event_id":  eventID,
				"device_id": "DEV-001",
				"barcode":   "BC-DEDUP",
				"action":    "scan",
				"timestamp": ts.Format(time.RFC3339),
			},
		},
	})
	req1.Header.Set("Authorization", "Bearer "+h.token("user"))
	w1 := h.do(req1)

	testutil.AssertStatus(t, w1, 200)
	testutil.AssertBodyContains(t, w1, `"inserted":1`)
	testutil.AssertBodyContains(t, w1, `"skipped":0`)

	// Second sync with same event_id: should be skipped.
	req2 := testutil.NewJSONRequest("POST", "/api/v1/scanner/bulk", map[string]any{
		"events": []map[string]any{
			{
				"event_id":  eventID,
				"device_id": "DEV-001",
				"barcode":   "BC-DEDUP",
				"action":    "scan",
				"timestamp": ts.Format(time.RFC3339),
			},
		},
	})
	req2.Header.Set("Authorization", "Bearer "+h.token("user"))
	w2 := h.do(req2)

	testutil.AssertStatus(t, w2, 200)
	testutil.AssertBodyContains(t, w2, `"inserted":0`)
	testutil.AssertBodyContains(t, w2, `"skipped":1`)
}

func TestBulkSync_InvalidAction(t *testing.T) {
	h := newTestHarness()
	ts := time.Now()

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/bulk", map[string]any{
		"events": []map[string]any{
			{
				"device_id": "DEV-001",
				"barcode":   "BC-X",
				"action":    "invalid_action",
				"timestamp": ts.Format(time.RFC3339),
			},
		},
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
	testutil.AssertBodyContains(t, w, `"code":"BAD_REQUEST"`)
}

func TestBulkSync_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/bulk", map[string]any{
		"events": []map[string]any{},
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

// =========================================================================
// Adhoc Booking
// =========================================================================

func TestAdhocBooking_Success(t *testing.T) {
	h := newTestHarness()
	eqID := uuid.New()

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/adhoc-booking", map[string]any{
		"operation_id": uuid.NewString(), "project_id": uuid.NewString(),
		"device_id":    "DEV-001",
		"barcode":      "BC-ADHOC",
		"equipment_id": eqID.String(),
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "adhoc_booking")
}

func TestAdhocBooking_MissingIdentifier(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/adhoc-booking", map[string]any{
		"device_id": "DEV-001",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// =========================================================================
// List Events
// =========================================================================

func TestListEvents_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/events", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

func TestListEvents_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/events", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

// =========================================================================
// RFID Gate
// =========================================================================

func TestRFIDGate_EmptyTags(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/rfid-gate", map[string]any{
		"gate_id":       "GATE-1",
		"direction":     "in",
		"detected_tags": []map[string]any{},
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
}

// =========================================================================
// Sessions
// =========================================================================

func TestCreateSession_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/sessions", map[string]any{
		"session_type": "checkout",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "checkout")
}

func TestCreateSession_InvalidType(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/sessions", map[string]any{
		"session_type": "invalid_type",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestCreateSession_DefaultType(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/sessions", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "checkout") // defaults to checkout
}

func TestEndSession_Success(t *testing.T) {
	h := newTestHarness()
	sID := uuid.New()
	h.sessionRepo.seedSession(&domain.ScanSession{
		ID:          sID,
		TenantID:    h.tenantID,
		SessionType: domain.SessionTypeCheckout,
		StartedBy:   h.userID,
		StartedAt:   time.Now(),
		Status:      domain.SessionStatusActive,
	})

	req := testutil.NewJSONRequest("PUT", "/api/v1/scanner/sessions/"+sID.String()+"/end", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "completed")
}

func TestEndSession_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("PUT", "/api/v1/scanner/sessions/"+uuid.New().String()+"/end", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestEndSession_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("PUT", "/api/v1/scanner/sessions/"+uuid.New().String()+"/end", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestGetProtocol_Success(t *testing.T) {
	h := newTestHarness()
	sID := uuid.New()
	h.sessionRepo.seedSession(&domain.ScanSession{
		ID:          sID,
		TenantID:    h.tenantID,
		SessionType: domain.SessionTypeCheckout,
		StartedBy:   h.userID,
		StartedAt:   time.Now(),
		Status:      domain.SessionStatusActive,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/sessions/"+sID.String()+"/protocol", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "session")
}

func TestGetProtocol_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/sessions/"+uuid.New().String()+"/protocol", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

func TestSaveSignature_Success(t *testing.T) {
	h := newTestHarness()
	sID := uuid.New()
	h.sessionRepo.seedSession(&domain.ScanSession{
		ID:          sID,
		TenantID:    h.tenantID,
		SessionType: domain.SessionTypeCheckout,
		StartedBy:   h.userID,
		StartedAt:   time.Now(),
		Status:      domain.SessionStatusActive,
	})

	var signature bytes.Buffer
	if err := png.Encode(&signature, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/sessions/"+sID.String()+"/signature", map[string]any{
		"signature_data": base64.StdEncoding.EncodeToString(signature.Bytes()),
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestSaveSignature_Empty(t *testing.T) {
	h := newTestHarness()
	sID := uuid.New()
	h.sessionRepo.seedSession(&domain.ScanSession{
		ID:          sID,
		TenantID:    h.tenantID,
		SessionType: domain.SessionTypeCheckout,
		StartedBy:   h.userID,
		StartedAt:   time.Now(),
		Status:      domain.SessionStatusActive,
	})

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/sessions/"+sID.String()+"/signature", map[string]any{
		"signature_data": "",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

// =========================================================================
// Devices
// =========================================================================

func TestRegisterDevice_Success(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/devices/register", map[string]any{
		"device_id":   "UROVO-DT50S-001",
		"device_name": "Scanner Lager",
		"device_type": "dt50s",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 201)
	testutil.AssertBodyContains(t, w, "UROVO-DT50S-001")
}

func TestRegisterDevice_MissingID(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/devices/register", map[string]any{
		"device_name": "No ID",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
	testutil.AssertBodyContains(t, w, "device_id ist erforderlich")
}

func TestRegisterDevice_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/devices/register", map[string]any{
		"device_id": "X",
	})
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestListDevices_Success(t *testing.T) {
	h := newTestHarness()
	now := time.Now()
	h.deviceRepo.seedDevice(&domain.ScannerDevice{
		ID:         uuid.New(),
		TenantID:   h.tenantID,
		DeviceID:   "DEV-SEED",
		DeviceName: "Test Device",
		DeviceType: "dt50s",
		LastSeen:   &now,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/devices", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "DEV-SEED")
}

func TestListDevices_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/devices", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestCheckRing_Success(t *testing.T) {
	h := newTestHarness()
	now := time.Now()
	h.deviceRepo.seedDevice(&domain.ScannerDevice{
		ID:            uuid.New(),
		TenantID:      h.tenantID,
		DeviceID:      "RING-DEV",
		DeviceName:    "Ring Device",
		DeviceType:    "dt50s",
		RingRequested: true,
		LastSeen:      &now,
	})

	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/devices/ring?device_id=RING-DEV", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 200)
	testutil.AssertBodyContains(t, w, "true")
}

func TestCheckRing_MissingDeviceID(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/devices/ring", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
}

func TestAckRing_Success(t *testing.T) {
	h := newTestHarness()
	devID := uuid.New()
	now := time.Now()
	h.deviceRepo.seedDevice(&domain.ScannerDevice{
		ID:            devID,
		TenantID:      h.tenantID,
		DeviceID:      "ACK-DEV",
		DeviceName:    "Ack Device",
		DeviceType:    "dt50s",
		RingRequested: true,
		LastSeen:      &now,
	})

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/devices/ring-ack", map[string]any{
		"device_id": "ACK-DEV",
	})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestAckRing_MissingDeviceID(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/devices/ring-ack", map[string]any{})
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 400)
	testutil.AssertBodyContains(t, w, "device_id ist erforderlich")
}

func TestTriggerRing_Success(t *testing.T) {
	h := newTestHarness()
	devID := uuid.New()
	now := time.Now()
	h.deviceRepo.seedDevice(&domain.ScannerDevice{
		ID:         devID,
		TenantID:   h.tenantID,
		DeviceID:   "TRIG-DEV",
		DeviceName: "Trigger Device",
		DeviceType: "dt50s",
		LastSeen:   &now,
	})

	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/devices/"+devID.String()+"/ring", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 204)
}

func TestTriggerRing_NotFound(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("POST", "/api/v1/scanner/devices/"+uuid.New().String()+"/ring", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 404)
}

// =========================================================================
// Resolve
// =========================================================================

func TestResolve_UnavailableIsNotUnknown(t *testing.T) {
	h := newTestHarness()
	// Missing configuration cannot prove that a tag is unassigned.
	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/resolve/EQ-UNKNOWN", nil)
	req.Header.Set("Authorization", "Bearer "+h.token("user"))
	w := h.do(req)

	testutil.AssertStatus(t, w, 503)
	testutil.AssertBodyContains(t, w, "INVENTORY_UNAVAILABLE")
}

func TestResolve_NoAuth(t *testing.T) {
	h := newTestHarness()
	req := testutil.NewJSONRequest("GET", "/api/v1/scanner/resolve/EQ-001", nil)
	w := h.do(req)
	testutil.AssertStatus(t, w, 401)
}

func TestResolveRejectsAmbiguousKindParameter(t *testing.T) {
	for _, query := range []string{"?kind=", "?kind=rfid&kind=barcode", "?kind=unknown"} {
		h := newTestHarness()
		req := testutil.NewJSONRequest("GET", "/api/v1/scanner/resolve/E200ABCD"+query, nil)
		req.Header.Set("Authorization", "Bearer "+h.token("user"))
		testutil.AssertStatus(t, h.do(req), 400)
	}
}
