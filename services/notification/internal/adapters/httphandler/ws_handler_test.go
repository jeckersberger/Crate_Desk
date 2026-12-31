package httphandler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/notification/internal/application"
)

// Browsers cannot send an Authorization header with a WebSocket request.
func TestWebSocketAcceptsTokenAsSubprotocolAndReceivesNotifications(t *testing.T) {
	h := newNotifHarness()
	server := httptest.NewServer(h.router)
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/notifications/ws"
	token := testutil.MakeTestToken(h.userID, h.tenantID, "a@example.test", "user")

	for _, protocols := range [][]string{nil, {"cratedesk.notifications.v1"}, {"cratedesk.notifications.v1", "bearer.falsch"}} {
		_, res, err := (&websocket.Dialer{Subprotocols: protocols}).Dial(url, nil)
		if err == nil || res == nil || res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("connection without valid token accepted: %v", protocols)
		}
	}
	conn, _, err := (&websocket.Dialer{Subprotocols: []string{"cratedesk.notifications.v1", "bearer." + token}}).Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if conn.Subprotocol() != "cratedesk.notifications.v1" {
		t.Fatalf("token echoed as protocol: %q", conn.Subprotocol())
	}
	received := make(chan string, 1)
	go func() {
		_, data, readErr := conn.ReadMessage()
		if readErr == nil {
			received <- string(data)
		}
	}()
	deadline := time.After(5 * time.Second)
	for {
		// Registration with the hub is asynchronous; a foreign user must never receive anything.
		for _, user := range []uuid.UUID{uuid.New(), h.userID} {
			title := "eigene"
			if user != h.userID {
				title = "fremde"
			}
			if _, err = h.service.Create(t.Context(), h.tenantID, application.CreateNotificationRequest{UserID: user, Type: "info", Title: title}); err != nil {
				t.Fatal(err)
			}
		}
		select {
		case data := <-received:
			if !strings.Contains(data, `"title":"eigene"`) {
				t.Fatalf("received %s", data)
			}
			return
		case <-deadline:
			t.Fatal("no notification received")
		case <-time.After(20 * time.Millisecond):
		}
	}
}
