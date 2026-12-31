package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type details struct {
	logo    []byte
	devices []application.Device
}

func (d *details) Logo(context.Context, string) ([]byte, error) { return d.logo, nil }

func (d *details) Me(context.Context, string) (*domain.Contact, error) {
	return &domain.Contact{Name: "Lena Beispiel"}, nil
}

func (d *details) Customer(context.Context, string, uuid.UUID) (*application.CustomerDetails, error) {
	return &application.CustomerDetails{Name: "Kunde GmbH", BillingAddress: "Weg 1\n12345 Ort"}, nil
}

func (d *details) Project(context.Context, string, uuid.UUID) (*application.ProjectDetails, error) {
	customer := uuid.New()
	return &application.ProjectDetails{Name: "Fest", CustomerID: &customer}, nil
}

func (d *details) Loads(_ context.Context, _ string, ids []uuid.UUID) (map[uuid.UUID]application.Load, error) {
	return map[uuid.UUID]application.Load{ids[0]: {Grams: 12500, CubicMM: 90_000_000}}, nil
}

func (d *details) Devices(context.Context, string, uuid.UUID, *uuid.UUID) ([]application.Device, error) {
	return d.devices, nil
}

func picture(t *testing.T, width int) []byte {
	var out bytes.Buffer
	must(t, png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, width, 20))))
	return out.Bytes()
}

func TestLayoutRevisionAndTenant(t *testing.T) {
	ctx, store, tenant, user := context.Background(), NewStore(migrated(t)), uuid.New(), uuid.New()
	service := application.NewLayoutService(store, &company{"Testfirma"}, application.NewDesigner(store, &details{}, zerolog.Nop()))
	view, err := service.Get(ctx, tenant)
	must(t, err)
	zero, one := int64(0), int64(1)
	view.Settings.Style.AccentColor = "#123456"
	saved, err := service.Save(ctx, tenant, user, application.SaveLayoutRequest{Revision: &zero, Settings: &view.Settings})
	must(t, err)
	if saved.Revision != 1 || saved.Settings.Style.AccentColor != "#123456" {
		t.Fatalf("gespeichert: %+v", saved.Settings.Style)
	}
	_, err = service.Save(ctx, tenant, user, application.SaveLayoutRequest{Revision: &zero, Settings: &view.Settings})
	if !isConflict(err) {
		t.Fatalf("zweites erstes Speichern: %v", err)
	}

	// Zwei gleichzeitige Änderungen am selben Stand: genau eine gewinnt.
	raw, err := json.Marshal(view.Settings)
	must(t, err)
	var wait sync.WaitGroup
	results := make([]error, 4)
	for i := range results {
		wait.Go(func() { _, results[i] = store.Repos().Layouts.Save(ctx, tenant, user, one, raw) })
	}
	wait.Wait()
	won := 0
	for _, err := range results {
		if err == nil {
			won++
		} else if !isConflict(err) {
			t.Fatal(err)
		}
	}
	if won != 1 {
		t.Fatalf("%d Änderungen gespeichert", won)
	}
	other, err := service.Get(ctx, uuid.New())
	must(t, err)
	if other.Revision != 0 || other.Settings.Style.AccentColor == "#123456" {
		t.Fatal("fremde Gestaltung sichtbar")
	}
}

func TestFrozenLayoutIsImmutable(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	source := &details{logo: picture(t, 40)}
	design := application.NewDesigner(store, source, zerolog.Nop())
	service := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop()).WithDesign(design)
	var pdfs [][]byte
	var ids []uuid.UUID
	for range 2 { // zwei Rechnungen teilen sich ein gespeichertes Logo
		draft, err := service.Create(ctx, tenant, draftRequest(line(10000, 1900)))
		must(t, err)
		service.RecordAuthor(ctx, tenant, draft.ID, "")
		_, err = service.Finalize(ctx, draft.ID, tenant, "")
		must(t, err)
		_, raw, err := service.RenderPDF(ctx, draft.ID, tenant, "")
		must(t, err)
		pdfs, ids = append(pdfs, raw), append(ids, draft.ID)
	}
	var logos int
	must(t, store.pool.QueryRow(ctx, `SELECT COUNT(*) FROM document_logos WHERE tenant_id=$1`, tenant).Scan(&logos))
	if logos != 1 {
		t.Fatalf("%d Logos", logos)
	}
	source.logo = picture(t, 80)
	view, err := application.NewLayoutService(store, &company{"Testfirma"}, design).Get(ctx, tenant)
	must(t, err)
	zero := int64(0)
	view.Settings.Style.Window = "A"
	_, err = application.NewLayoutService(store, &company{"Testfirma"}, design).Save(ctx, tenant, uuid.New(), application.SaveLayoutRequest{Revision: &zero, Settings: &view.Settings})
	must(t, err)
	_, raw, err := service.RenderPDF(ctx, ids[0], tenant, "")
	must(t, err)
	if !bytes.Equal(raw, pdfs[0]) {
		t.Fatal("abgeschlossene Rechnung sieht anders aus")
	}
	snapshot, err := store.Repos().Layouts.Frozen(ctx, tenant, ids[0])
	must(t, err)
	if snapshot.Context.Author == nil || snapshot.Context.Author.Name != "Lena Beispiel" {
		t.Fatalf("Ansprechpartner fehlt: %+v", snapshot.Context)
	}
	if foreign, err := store.Repos().Layouts.Frozen(ctx, uuid.New(), ids[0]); err != nil || foreign != nil {
		t.Fatal("fremde Firma sieht die Gestaltung")
	}
	for _, sql := range []string{
		`UPDATE document_snapshots SET layout='{}' WHERE document_id=$1`, `DELETE FROM document_snapshots WHERE document_id=$1`,
		`UPDATE document_logos SET image='x' WHERE tenant_id=(SELECT tenant_id FROM document_snapshots WHERE document_id=$1)`,
		`DELETE FROM document_logos WHERE tenant_id=(SELECT tenant_id FROM document_snapshots WHERE document_id=$1)`,
	} {
		_, err := store.pool.Exec(ctx, sql, ids[0])
		mustFail(t, sql, err)
	}

	// Alte Rechnungen ohne Gestaltung bekommen auch nachträglich keine.
	plain := application.NewInvoiceService(store, &company{"Testfirma"}, mailer{}, zerolog.Nop())
	old, err := plain.Create(ctx, tenant, draftRequest(line(10000, 1900)))
	must(t, err)
	_, err = plain.Finalize(ctx, old.ID, tenant, "")
	must(t, err)
	mustFail(t, "nachträgliche Gestaltung", store.Repos().Layouts.Freeze(ctx, tenant, old.ID, "invoice", snapshot))

	reversal, err := service.CreateReversal(ctx, ids[1], tenant, "Test", "")
	must(t, err)
	if frozen, err := store.Repos().Layouts.Frozen(ctx, tenant, reversal.ID); err != nil || frozen == nil || frozen.Type != domain.LayoutCreditNote || frozen.Revision != 1 {
		t.Fatalf("Storno ohne Gestaltung: %+v %v", frozen, err)
	}
}

func TestBusinessDocumentNumbersAndProtection(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	design := application.NewDesigner(store, &details{devices: []application.Device{{Name: "Mischpult", Serial: "SN-1", Planned: 1, Issued: 1, Open: 1}}}, zerolog.Nop())
	service := application.NewDocumentService(store, &company{"Testfirma"}, nil, design, zerolog.Nop())
	project, request := uuid.New(), uuid.New()
	create := func(kind string, id uuid.UUID) (*domain.BusinessDocument, error) {
		return service.Create(ctx, tenant, uuid.New(), application.CreateDocumentRequest{Kind: kind, ProjectID: &project, RequestID: id}, "")
	}
	var wait sync.WaitGroup
	numbers := make([]string, 4)
	for i := range numbers { // Doppelklick: vier gleiche Anfragen, ein Beleg
		wait.Go(func() {
			if document, err := create("delivery_note", request); err != nil {
				t.Error(err)
			} else {
				numbers[i] = document.Number
			}
		})
	}
	wait.Wait()
	for _, number := range numbers {
		if number != numbers[0] || number == "" {
			t.Fatalf("Nummern: %v", numbers)
		}
	}
	second, err := create("delivery_note", uuid.New())
	must(t, err)
	returned, err := create("return_note", uuid.New())
	must(t, err)
	if second.Number[len(second.Number)-5:] != "00002" || returned.Number[:3] != "RS-" || returned.Number[len(returned.Number)-5:] != "00001" {
		t.Fatalf("Nummernkreise: %s %s", second.Number, returned.Number)
	}
	list, err := service.List(ctx, tenant, domain.DocumentFilter{ProjectID: &project})
	must(t, err)
	if len(list) != 3 {
		t.Fatalf("%d Belege", len(list))
	}
	stored, err := service.PDF(ctx, second.ID, tenant)
	must(t, err)
	if !bytes.HasPrefix(stored.PDF, []byte("%PDF-")) {
		t.Fatal("PDF fehlt")
	}
	_, err = service.PDF(ctx, second.ID, uuid.New())
	mustFail(t, "Beleg einer fremden Firma", err)
	for _, sql := range []string{`UPDATE business_documents SET number='x' WHERE id=$1`, `DELETE FROM business_documents WHERE id=$1`} {
		_, err := store.pool.Exec(ctx, sql, second.ID)
		mustFail(t, sql, err)
	}
}

func TestQuoteLayoutAndLetters(t *testing.T) {
	ctx, store, tenant := context.Background(), NewStore(migrated(t)), uuid.New()
	layouts := store.Repos().Layouts
	id := uuid.New()
	must(t, layouts.Freeze(ctx, tenant, id, "quote", &domain.LayoutSnapshot{Renderer: 1}))
	mustFail(t, "zweites Festschreiben", layouts.Freeze(ctx, tenant, id, "quote", &domain.LayoutSnapshot{Renderer: 1}))
	must(t, layouts.Unfreeze(ctx, uuid.New(), id))
	if found, err := layouts.Frozen(ctx, tenant, id); err != nil || found == nil {
		t.Fatal("fremde Firma konnte freigeben")
	}
	must(t, layouts.Unfreeze(ctx, tenant, id))
	if found, err := layouts.Frozen(ctx, tenant, id); err != nil || found != nil {
		t.Fatal("Angebot nicht freigegeben")
	}
	if letter, err := layouts.Letter(ctx, tenant, id); err != nil || letter != nil {
		t.Fatal("Schreiben erfunden")
	}
	mustFail(t, "Schreiben ohne Mahnung", layouts.SaveLetter(ctx, tenant, id, []byte("x")))
}

func isConflict(err error) bool {
	var appErr *apperrors.AppError
	return errors.As(err, &appErr) && appErr.HTTPStatus == http.StatusConflict
}
