package httphandler_test

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/application"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

type memoryLayouts struct {
	records   map[uuid.UUID]*domain.LayoutRecord
	frozen    map[uuid.UUID]domain.LayoutSnapshot
	authors   map[uuid.UUID]domain.Contact
	letters   map[uuid.UUID][]byte
	documents map[uuid.UUID]domain.BusinessDocument
}

func newMemoryLayouts() memoryLayouts {
	return memoryLayouts{map[uuid.UUID]*domain.LayoutRecord{}, map[uuid.UUID]domain.LayoutSnapshot{}, map[uuid.UUID]domain.Contact{}, map[uuid.UUID][]byte{}, map[uuid.UUID]domain.BusinessDocument{}}
}

type memLayouts struct{ s *memoryStore }

func (r memLayouts) Get(_ context.Context, tenant uuid.UUID) (*domain.LayoutRecord, error) {
	return r.s.layouts.records[tenant], nil
}

func (r memLayouts) Save(_ context.Context, tenant, _ uuid.UUID, revision int64, settings json.RawMessage) (*domain.LayoutRecord, error) {
	current := int64(0)
	if record := r.s.layouts.records[tenant]; record != nil {
		current = record.Revision
	}
	if current != revision {
		return nil, apperrors.ErrConflict
	}
	r.s.layouts.records[tenant] = &domain.LayoutRecord{Revision: revision + 1, Settings: settings}
	return r.s.layouts.records[tenant], nil
}

func (r memLayouts) Freeze(_ context.Context, _, id uuid.UUID, _ string, snapshot *domain.LayoutSnapshot) error {
	if _, exists := r.s.layouts.frozen[id]; exists {
		return errors.New("frozen twice")
	}
	r.s.layouts.frozen[id] = *snapshot
	return nil
}

func (r memLayouts) Frozen(_ context.Context, _, id uuid.UUID) (*domain.LayoutSnapshot, error) {
	if snapshot, ok := r.s.layouts.frozen[id]; ok {
		return &snapshot, nil
	}
	return nil, nil
}

func (r memLayouts) Unfreeze(_ context.Context, _, id uuid.UUID) error {
	delete(r.s.layouts.frozen, id)
	return nil
}

func (r memLayouts) SaveAuthor(_ context.Context, _, id uuid.UUID, author domain.Contact) error {
	r.s.layouts.authors[id] = author
	return nil
}

func (r memLayouts) Author(_ context.Context, _, id uuid.UUID) (*domain.Contact, error) {
	if author, ok := r.s.layouts.authors[id]; ok {
		return &author, nil
	}
	return nil, nil
}

func (r memLayouts) SaveLetter(_ context.Context, _, id uuid.UUID, pdf []byte) error {
	r.s.layouts.letters[id] = pdf
	return nil
}

func (r memLayouts) Letter(_ context.Context, _, id uuid.UUID) ([]byte, error) {
	return r.s.layouts.letters[id], nil
}

type memDocuments struct{ s *memoryStore }

func (r memDocuments) Create(_ context.Context, d *domain.BusinessDocument) error {
	r.s.layouts.documents[d.ID] = *d
	return nil
}

func (r memDocuments) Get(_ context.Context, id, tenant uuid.UUID) (*domain.BusinessDocument, error) {
	return find(r.s.layouts.documents, id, func(d domain.BusinessDocument) bool { return d.TenantID == tenant })
}

func (r memDocuments) AddMail(_ context.Context, d *domain.BusinessDocument, to string, _ uuid.UUID) error {
	now := time.Now()
	d.SentAt, d.SentTo = &now, to
	r.s.layouts.documents[d.ID] = *d
	return nil
}

func (r memDocuments) ByRequest(_ context.Context, tenant, request uuid.UUID) (*domain.BusinessDocument, error) {
	for _, d := range filter(r.s.layouts.documents, func(d domain.BusinessDocument) bool { return d.TenantID == tenant && d.RequestID == request }) {
		return d, nil
	}
	return nil, nil
}

func (r memDocuments) List(_ context.Context, tenant uuid.UUID, by domain.DocumentFilter) ([]*domain.BusinessDocument, error) {
	matches := func(want, have *uuid.UUID) bool { return want == nil || have != nil && *want == *have }
	return filter(r.s.layouts.documents, func(d domain.BusinessDocument) bool {
		return d.TenantID == tenant && matches(by.QuoteID, d.QuoteID) && matches(by.ProjectID, d.ProjectID)
	}), nil
}

// fakeDetails ersetzt Anmeldung, Projekte, Lager und Kundenkartei.
type fakeDetails struct {
	fail     error
	logo     []byte
	me       *domain.Contact
	customer *application.CustomerDetails
	project  *application.ProjectDetails
	devices  []application.Device
}

func (f *fakeDetails) Logo(context.Context, string) ([]byte, error) { return f.logo, f.fail }

func (f *fakeDetails) Me(context.Context, string) (*domain.Contact, error) { return f.me, f.fail }

func (f *fakeDetails) Customer(context.Context, string, uuid.UUID) (*application.CustomerDetails, error) {
	return f.customer, f.fail
}

func (f *fakeDetails) Project(context.Context, string, uuid.UUID) (*application.ProjectDetails, error) {
	return f.project, f.fail
}

func (f *fakeDetails) Loads(context.Context, string, []uuid.UUID) (map[uuid.UUID]application.Load, error) {
	return nil, nil
}

func (f *fakeDetails) Devices(context.Context, string, uuid.UUID, *uuid.UUID) ([]application.Device, error) {
	return f.devices, f.fail
}
