package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const (
	maxLogo    = 4 << 20
	maxDevices = 1_000
)

var errDetailsUnavailable = apperrors.New("DETAILS_UNAVAILABLE", "Logo, Kunden- oder Projektdaten konnten nicht geladen werden. Bitte später erneut versuchen.", http.StatusServiceUnavailable)

// Details liest Angaben für Belege aus Anmeldung, Projekten, Lager und Kundenkartei.
// Alle Aufrufe laufen mit der Anmeldung des Benutzers und sehen nur dessen Firma.
type Details struct {
	auth, project, inventory, customer string
	client                             *http.Client
}

// NewDetails erzeugt den Zugriff.
func NewDetails(auth, project, inventory, customer string) *Details {
	return &Details{auth: auth, project: project, inventory: inventory, customer: customer, client: &http.Client{Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// fetch liefert nil für 204 und 404, einen Fehler für alles andere außer 200.
func (d *Details) fetch(ctx context.Context, authorization, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create details request: %w", err)
	}
	req.Header.Set("Authorization", authorization)
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, errDetailsUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent, http.StatusNotFound:
		return nil, nil
	default:
		return nil, errDetailsUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errDetailsUnavailable
	}
	return raw, nil
}

func read[T any](ctx context.Context, d *Details, authorization, url string) (*T, error) {
	raw, err := d.fetch(ctx, authorization, url, 8<<20)
	if err != nil || raw == nil {
		return nil, err
	}
	envelope := struct {
		Data *T `json:"data"`
	}{}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Data == nil {
		return nil, errDetailsUnavailable
	}
	return envelope.Data, nil
}

// Logo liefert das Firmenlogo oder nil.
func (d *Details) Logo(ctx context.Context, authorization string) ([]byte, error) {
	return d.fetch(ctx, authorization, d.auth+"/api/v1/tenants/current/logo", maxLogo)
}

// Me liefert Name und Kontaktdaten des angemeldeten Benutzers.
func (d *Details) Me(ctx context.Context, authorization string) (*domain.Contact, error) {
	user, err := read[struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Phone     string `json:"phone"`
		Email     string `json:"email"`
	}](ctx, d, authorization, d.auth+"/api/v1/auth/me")
	if err != nil || user == nil {
		return nil, err
	}
	return &domain.Contact{Name: strings.TrimSpace(user.FirstName + " " + user.LastName), Phone: user.Phone, Email: user.Email}, nil
}

func address(street, zip, city string) string {
	lines := []string{}
	for _, line := range []string{strings.TrimSpace(street), strings.TrimSpace(zip + " " + city)} {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// Customer liefert Angaben aus der Kundenkartei.
func (d *Details) Customer(ctx context.Context, authorization string, id uuid.UUID) (*application.CustomerDetails, error) {
	c, err := read[struct {
		Name           string `json:"company_name"`
		Number         string `json:"customer_number"`
		BillingStreet  string `json:"billing_address_street"`
		BillingZip     string `json:"billing_address_zip"`
		BillingCity    string `json:"billing_address_city"`
		ShippingStreet string `json:"shipping_address_street"`
		ShippingZip    string `json:"shipping_address_zip"`
		ShippingCity   string `json:"shipping_address_city"`
		Language       string `json:"document_language"`
	}](ctx, d, authorization, d.customer+"/api/v1/customers/"+id.String())
	if err != nil || c == nil {
		return nil, err
	}
	return &application.CustomerDetails{Name: c.Name, Number: c.Number, BillingAddress: address(c.BillingStreet, c.BillingZip, c.BillingCity),
		DeliveryAddress: address(c.ShippingStreet, c.ShippingZip, c.ShippingCity), Language: c.Language}, nil
}

// Project liefert Name, Zeitraum und Ort eines Projekts.
func (d *Details) Project(ctx context.Context, authorization string, id uuid.UUID) (*application.ProjectDetails, error) {
	p, err := read[struct {
		Name         string     `json:"name"`
		Number       string     `json:"project_number"`
		CustomerID   *uuid.UUID `json:"customer_id"`
		VenueName    string     `json:"venue_name"`
		VenueAddress string     `json:"venue_address"`
		Start        *time.Time `json:"start_date"`
		End          *time.Time `json:"end_date"`
		StartAt      *time.Time `json:"start_at"`
		EndAt        *time.Time `json:"end_at"`
	}](ctx, d, authorization, d.project+"/api/v1/projects/"+id.String())
	if err != nil || p == nil {
		return nil, err
	}
	venue := strings.TrimSpace(strings.TrimSpace(p.VenueName) + "\n" + strings.TrimSpace(p.VenueAddress))
	return &application.ProjectDetails{Name: p.Name, Number: p.Number, CustomerID: p.CustomerID, Venue: venue, Start: rentalMoment(p.StartAt, p.Start), End: rentalMoment(p.EndAt, p.End)}, nil
}

// Loads liest Gewicht und Maße der Geräte.
func (d *Details) Loads(ctx context.Context, authorization string, ids []uuid.UUID) (map[uuid.UUID]application.Load, error) {
	found := make([]application.Load, len(ids))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(6)
	for i, id := range ids {
		group.Go(func() error {
			item, err := read[struct {
				Grams  int64 `json:"weight_grams"`
				Width  int64 `json:"width_mm"`
				Height int64 `json:"height_mm"`
				Depth  int64 `json:"depth_mm"`
			}](groupCtx, d, authorization, d.inventory+"/api/v1/equipment/"+id.String())
			if err == nil && item != nil {
				found[i] = application.Load{Grams: item.Grams, CubicMM: item.Width * item.Height * item.Depth}
			}
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	loads := make(map[uuid.UUID]application.Load, len(ids))
	for i, id := range ids {
		loads[id] = found[i]
	}
	return loads, nil
}

// Devices liefert Geräte mit Mengen, Namen und Seriennummern.
func (d *Details) Devices(ctx context.Context, authorization string, projectID uuid.UUID, packlistID *uuid.UUID) ([]application.Device, error) {
	devices, err := d.movements(ctx, authorization, projectID, packlistID)
	if err != nil {
		return nil, err
	}
	if len(devices) > maxDevices {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, fmt.Sprintf("Ein Beleg kann höchstens %d Positionen haben.", maxDevices))
	}
	names := make([]*struct {
		Name   string `json:"name"`
		Serial string `json:"serial_number"`
	}, len(devices))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(6)
	for i := range devices {
		group.Go(func() (err error) {
			names[i], err = read[struct {
				Name   string `json:"name"`
				Serial string `json:"serial_number"`
			}](groupCtx, d, authorization, d.inventory+"/api/v1/equipment/"+devices[i].EquipmentID.String())
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	for i, found := range names {
		if found == nil {
			return nil, apperrors.Wrap(apperrors.ErrConflict, "Ein Gerät dieses Projekts gibt es nicht mehr. Bitte Material und Packliste prüfen.")
		}
		devices[i].Name, devices[i].Serial = found.Name, found.Serial
	}
	sort.SliceStable(devices, func(i, j int) bool {
		a, b := devices[i], devices[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Serial < b.Serial
	})
	return devices, nil
}

func (d *Details) movements(ctx context.Context, authorization string, projectID uuid.UUID, packlistID *uuid.UUID) ([]application.Device, error) {
	if packlistID == nil {
		rows, err := read[[]rental.Allocation](ctx, d, authorization, d.inventory+"/api/v1/rental/projects/"+projectID.String()+"/equipment")
		if err != nil || rows == nil {
			return nil, err
		}
		devices := make([]application.Device, 0, len(*rows))
		for _, row := range *rows {
			if row.Status != "released" {
				devices = append(devices, application.Device{EquipmentID: row.EquipmentID, Note: row.Notes, Planned: int64(row.Quantity), Issued: int64(row.CheckedOut),
					Intact: int64(row.Returned), Damaged: int64(row.ReturnedDamaged), Open: int64(row.Outstanding)})
			}
		}
		return devices, nil
	}
	base := d.project + "/api/v1/packlists/" + packlistID.String()
	head, err := read[struct {
		ProjectID uuid.UUID `json:"project_id"`
	}](ctx, d, authorization, base)
	if err != nil {
		return nil, err
	}
	if head == nil || head.ProjectID != projectID {
		return nil, apperrors.Wrap(apperrors.ErrNotFound, "Die Packliste gehört nicht zu diesem Projekt.")
	}
	rows, err := read[[]struct {
		EquipmentID uuid.UUID `json:"equipment_id"`
		Notes       string    `json:"notes"`
		Planned     int64     `json:"quantity_planned"`
		Packed      int64     `json:"quantity_packed"`
		Issued      int64     `json:"quantity_checked_out"`
		Returned    int64     `json:"quantity_returned"`
		Damaged     int64     `json:"quantity_damaged"`
		Open        int64     `json:"outstanding"`
		Unclear     bool      `json:"reconciliation_required"`
	}](ctx, d, authorization, base+"/items")
	if err != nil || rows == nil {
		return nil, err
	}
	devices := make([]application.Device, 0, len(*rows))
	for _, row := range *rows {
		if row.Unclear {
			return nil, apperrors.Wrap(apperrors.ErrConflict, "Die Packliste enthält Einträge, die noch keinem Gerät zugeordnet sind. Bitte zuerst dort klären.")
		}
		devices = append(devices, application.Device{EquipmentID: row.EquipmentID, Note: row.Notes, Planned: row.Planned, Packed: row.Packed, Issued: row.Issued,
			Intact: row.Returned, Damaged: row.Damaged, Open: row.Open})
	}
	return devices, nil
}

// rentalMoment liefert die Uhrzeit nur, wenn im Projekt eine eingetragen ist.
func rentalMoment(at, day *time.Time) string {
	if at == nil {
		return calendarDay(day)
	}
	return at.In(rental.Berlin).Format("2006-01-02T15:04")
}

func calendarDay(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format("2006-01-02")
}
