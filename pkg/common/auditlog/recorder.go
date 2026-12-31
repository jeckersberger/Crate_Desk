package auditlog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

const (
	queueSize    = 1000
	maxCaptured  = 64 << 10
	maxAttempts  = 6
	firstBackoff = 500 * time.Millisecond
	eventsPath   = "/internal/v1/audit-events"
)

type delivery struct {
	event Event
	token string
}

// Recorder delivers events in the background; a slow or missing audit service
// never delays or fails the recorded request.
type Recorder struct {
	endpoint string
	client   *http.Client
	queue    chan delivery
	backoff  time.Duration
}

// NewRecorder starts a recorder for the audit service at baseURL.
func NewRecorder(baseURL string) *Recorder {
	r := &Recorder{
		endpoint: strings.TrimSuffix(baseURL, "/") + eventsPath,
		client:   &http.Client{Timeout: 5 * time.Second},
		queue:    make(chan delivery, queueSize),
		backoff:  firstBackoff,
	}
	go r.run()
	return r
}

var defaultRecorder = sync.OnceValue(func() *Recorder {
	url := os.Getenv("AUDIT_SERVICE_URL")
	if url == "" {
		return nil
	}
	return NewRecorder(url)
})

// Default returns the recorder configured by AUDIT_SERVICE_URL, or nil when recording is off.
func Default() *Recorder { return defaultRecorder() }

// Record queues an event of the user the access token belongs to. It is safe on a nil recorder.
func (r *Recorder) Record(accessToken string, event Event) {
	if r == nil || accessToken == "" {
		return
	}
	if event.ID == uuid.Nil {
		event.ID = uuid.New()
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	select {
	case r.queue <- delivery{event: event, token: accessToken}:
	default:
		log.Error().Str("action", event.Action).Str("entity_type", event.EntityType).Msg("audit event lost: queue is full")
	}
}

// RecordNow delivers an event before returning, for commands that end right after it.
func (r *Recorder) RecordNow(accessToken string, event Event) error {
	if r == nil {
		return errors.New("audit service is not configured")
	}
	if event.ID == uuid.Nil {
		event.ID = uuid.New()
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	_, err := r.send(delivery{event: event, token: accessToken})
	return err
}

// Serve runs the handler and records the request if it changed something.
func (r *Recorder) Serve(next http.Handler, w http.ResponseWriter, req *http.Request, accessToken string) {
	if r == nil {
		next.ServeHTTP(w, req)
		return
	}
	event, resource, ok := describe(req)
	if !ok {
		next.ServeHTTP(w, req)
		return
	}
	captured := &captureWriter{ResponseWriter: w, status: http.StatusOK}
	next.ServeHTTP(captured, req)
	if captured.status < 200 || captured.status > 299 {
		return
	}
	event.addResult(resource, captured.body.Bytes())
	r.Record(accessToken, event)
}

// run uses a single worker, so entries keep their order.
func (r *Recorder) run() {
	for item := range r.queue {
		wait := r.backoff
		for attempt := 1; ; attempt++ {
			retry, err := r.send(item)
			if err == nil {
				break
			}
			if !retry || attempt == maxAttempts {
				log.Error().Err(err).Str("action", item.event.Action).Str("entity_type", item.event.EntityType).Msg("audit event lost")
				break
			}
			time.Sleep(wait)
			wait *= 2
		}
	}
}

func (r *Recorder) send(item delivery) (retry bool, err error) {
	body, err := json.Marshal(item.event)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+item.token)
	resp, err := r.client.Do(req)
	if err != nil {
		return true, errors.New("audit service unreachable")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxCaptured))
	if resp.StatusCode/100 == 2 {
		return false, nil
	}
	return resp.StatusCode >= 500, fmt.Errorf("audit service answered %d", resp.StatusCode)
}

// captureWriter keeps the status and the beginning of a JSON response.
type captureWriter struct {
	http.ResponseWriter
	status  int
	written bool
	body    bytes.Buffer
}

func (w *captureWriter) WriteHeader(status int) {
	if !w.written {
		w.status, w.written = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *captureWriter) Write(data []byte) (int, error) {
	w.written = true
	if free := maxCaptured - w.body.Len(); free > 0 && strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		w.body.Write(data[:min(free, len(data))])
	}
	return w.ResponseWriter.Write(data)
}

// Unwrap keeps http.ResponseController features of the original writer available.
func (w *captureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
