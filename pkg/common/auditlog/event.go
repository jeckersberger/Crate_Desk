// Package auditlog reports completed changes to the audit service.
//
// Events are derived from method, path and a few harmless response fields.
// Request bodies are never read, so passwords and personal data stay out.
package auditlog

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	ActionCreate  = "create"
	ActionUpdate  = "update"
	ActionDelete  = "delete"
	ActionExecute = "execute"
	ActionLogin   = "login"
)

// Event is one entry as accepted by the audit service.
type Event struct {
	ID         uuid.UUID         `json:"id"`
	Action     string            `json:"action"`
	EntityType string            `json:"entity_type"`
	EntityID   *uuid.UUID        `json:"entity_id,omitempty"`
	Step       string            `json:"step,omitempty"`
	Details    map[string]string `json:"details,omitempty"`
	OccurredAt time.Time         `json:"occurred_at"`
}

const apiPrefix = "/api/v1/"

// Resources without business relevance or with their own history.
var ignoredResources = map[string]bool{
	"notifications": true, "notification-preferences": true, "dashboard-widgets": true,
	"ai": true, "ai-predictions": true, "ai-suggestions": true, "ai-training-data": true,
}

// Last path segments of requests that send a body but change nothing worth recording.
var ignoredSteps = map[string]bool{
	"preview": true, "search": true, "quote": true, "availability-check": true, "batch-availability": true, "calculate-price": true,
	"calculate": true, "capacity-check": true, "ring-ack": true,
	"match-skills": true, "render": true, "read": true, "refresh": true, "heartbeat": true, "presence": true,
	"qr-generate": true, "qr-token": true, "sync": true, "test": true, "drafts": true, "logout": true,
	"two-factor/setup": true,
}

// Names of people are not copied into the log.
var personalResources = map[string]bool{"customers": true, "contacts": true, "crew": true, "users": true, "crew-booking-requests": true}

// describe derives the event of a request; ok is false for requests that are not recorded.
func describe(r *http.Request) (event Event, resource string, ok bool) {
	rest, found := strings.CutPrefix(r.URL.Path, apiPrefix)
	if !found {
		return Event{}, "", false
	}
	segments := strings.Split(strings.Trim(rest, "/"), "/")
	resource = segments[0]
	if resource == "" || ignoredResources[resource] {
		return Event{}, "", false
	}
	var steps []string
	for _, segment := range segments[1:] {
		id, err := uuid.Parse(segment)
		if err != nil {
			steps = append(steps, segment)
		} else if event.EntityID == nil {
			event.EntityID = &id
		}
	}
	if len(steps) > 0 && (ignoredSteps[steps[len(steps)-1]] || ignoredSteps[strings.Join(steps, "/")]) {
		return Event{}, "", false
	}
	switch r.Method {
	case http.MethodPost:
		event.Action = ActionCreate
		if len(steps) > 0 || event.EntityID != nil {
			event.Action = ActionExecute
		}
	case http.MethodPut, http.MethodPatch:
		event.Action = ActionUpdate
	case http.MethodDelete:
		event.Action = ActionDelete
	default:
		return Event{}, "", false
	}
	event.ID = uuid.New()
	event.EntityType = singular(resource)
	event.Step = truncate(strings.Join(steps, "/"), 100)
	event.OccurredAt = time.Now().UTC()
	return event, resource, true
}

func singular(resource string) string {
	switch {
	case strings.HasSuffix(resource, "ies"):
		return strings.TrimSuffix(resource, "ies") + "y"
	case strings.HasSuffix(resource, "ches"):
		return strings.TrimSuffix(resource, "es")
	default:
		return strings.TrimSuffix(resource, "s")
	}
}

// addResult completes the event with the created ID and a readable label.
func (e *Event) addResult(resource string, body []byte) {
	var envelope struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return
	}
	field := func(name string) string {
		var value string
		if json.Unmarshal(envelope.Data[name], &value) != nil {
			return ""
		}
		return truncate(strings.TrimSpace(value), 200)
	}
	if id, err := uuid.Parse(field("id")); err == nil && e.EntityID == nil && e.Action == ActionCreate {
		e.EntityID = &id
	}
	details := map[string]string{}
	if !personalResources[resource] {
		for _, name := range []string{"invoice_number", "quote_number", "number", "name", "title"} {
			if label := field(name); label != "" {
				details["label"] = label
				break
			}
		}
	}
	if status := field("status"); status != "" {
		details["status"] = status
	}
	if len(details) > 0 {
		e.Details = details
	}
}

func truncate(text string, limit int) string {
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit])
	}
	return text
}
