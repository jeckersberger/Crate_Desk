// Package clients enthält die Aufrufe zu anderen Diensten von CrateDesk.
package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

// Auswertungen großer Bestände sind mehrere Megabyte groß.
const maxResponse = 32 << 20

// URLs sind die Adressen der Dienste, aus denen die Kennzahlen stammen.
type URLs struct {
	Project, Inventory, Customer, Invoice, Maintenance string
}

// Metrics fragt die Kennzahlen mit dem Token des Benutzers ab. So gelten dort
// dieselbe Firma und dieselben Rechte wie beim direkten Aufruf.
type Metrics struct {
	urls   URLs
	client *http.Client
}

func NewMetrics(urls URLs) *Metrics {
	return &Metrics{urls: urls, client: &http.Client{Timeout: 8 * time.Second}}
}

// Collect liest alle Kennzahlen. Fehlt eine Quelle, gibt es einen Fehler statt
// unvollständiger Zahlen.
func (m *Metrics) Collect(ctx context.Context, authorization, from, to string) (*domain.Metrics, error) {
	result := &domain.Metrics{EquipmentStatus: map[string]int{}, ProjectStatus: map[string]int{}}
	var mu sync.Mutex
	jobs := []func() error{
		func() error {
			total, err := m.total(ctx, authorization, m.urls.Customer+"/api/v1/customers", "")
			result.CustomerCount = total
			return err
		},
		func() error {
			query := url.Values{"from": {from}, "to": {to}}
			_, err := m.get(ctx, authorization, m.urls.Invoice+"/api/v1/invoices/stats?"+query.Encode(), &result.Invoices)
			return err
		},
	}
	count := func(target map[string]int, address string, statuses []string) {
		for _, status := range statuses {
			jobs = append(jobs, func() error {
				total, err := m.total(ctx, authorization, address, status)
				mu.Lock()
				defer mu.Unlock()
				target[status] = total
				return err
			})
		}
	}
	count(result.EquipmentStatus, m.urls.Inventory+"/api/v1/equipment", domain.EquipmentStatuses)
	count(result.ProjectStatus, m.urls.Project+"/api/v1/projects", domain.ProjectStatuses)

	errs := make(chan error, len(jobs))
	slots := make(chan struct{}, 6)
	for _, job := range jobs {
		go func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			errs <- job()
		}()
	}
	var failed error
	for range jobs {
		if err := <-errs; err != nil && failed == nil {
			failed = err
		}
	}
	if failed != nil {
		return nil, failed
	}
	return result, nil
}

func (m *Metrics) total(ctx context.Context, authorization, address, status string) (int, error) {
	query := url.Values{"page": {"1"}, "per_page": {"1"}}
	if status != "" {
		query.Set("status", status)
	}
	return m.get(ctx, authorization, address+"?"+query.Encode(), nil)
}

var errSource = apperrors.New("SOURCE_UNAVAILABLE", "Die Kennzahlen konnten nicht vollständig berechnet werden. Bitte später erneut versuchen.", http.StatusServiceUnavailable)

// get liest eine Antwort und liefert die Gesamtzahl aus den Metadaten (fehlt sie, ist sie null).
func (m *Metrics) get(ctx context.Context, authorization, address string, target any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, fmt.Errorf("create metrics request: %w", err)
	}
	req.Header.Set("Authorization", authorization)
	resp, err := m.client.Do(req)
	if err != nil {
		return 0, errSource
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, errSource
	}
	envelope := struct {
		Data any `json:"data"`
		Meta *struct {
			Total int `json:"total"`
		} `json:"meta"`
	}{Data: target}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&envelope); err != nil {
		return 0, errSource
	}
	if target != nil {
		return 0, nil
	}
	if envelope.Meta == nil {
		return 0, errSource
	}
	return envelope.Meta.Total, nil
}
