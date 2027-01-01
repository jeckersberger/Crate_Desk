package postgres

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

// stockDouble behaves like the inventory authority: idempotent commands, open
// demand without stock and a capacity check on confirmation.
type stockDouble struct {
	mu           sync.Mutex
	capacity     map[uuid.UUID]int
	types        map[uuid.UUID][]uuid.UUID
	requirements map[uuid.UUID]rental.Requirement
	manual       []rental.Allocation
	packing      map[uuid.UUID]rental.PackingLine
	accepted     map[uuid.UUID]*rental.RequirementResult
	commands     int
	outageAfter  int
}

func newStockDouble() *stockDouble {
	return &stockDouble{capacity: map[uuid.UUID]int{}, types: map[uuid.UUID][]uuid.UUID{}, requirements: map[uuid.UUID]rental.Requirement{},
		packing: map[uuid.UUID]rental.PackingLine{}, accepted: map[uuid.UUID]*rental.RequirementResult{}, outageAfter: -1}
}

func (s *stockDouble) free(equipment uuid.UUID, from, to time.Time) int {
	free := s.capacity[equipment]
	for _, r := range s.requirements {
		if r.EquipmentID == equipment && r.Status == rental.RequirementConfirmed && r.StartsAt.Before(to) && from.Before(r.EndsAt) {
			free -= r.Quantity
		}
	}
	return free
}

func (s *stockDouble) ExecuteRequirement(_ context.Context, _ string, c rental.RequirementCommand) (*rental.RequirementResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if done := s.accepted[c.OperationID]; done != nil {
		return done, nil
	}
	if s.outageAfter >= 0 && s.commands >= s.outageAfter {
		return nil, apperrors.New("RENTAL_UNAVAILABLE", "offline", http.StatusServiceUnavailable)
	}
	if _, known := s.capacity[c.EquipmentID]; !known {
		return nil, apperrors.ErrNotFound
	}
	current := s.requirements[c.RequirementID]
	if current.Revision != c.ExpectedRevision {
		return nil, apperrors.ErrConflict
	}
	next := rental.Requirement{ID: c.RequirementID, ProjectID: c.ProjectID, EquipmentID: c.EquipmentID, Kind: c.Kind,
		Quantity: c.Quantity, StartsAt: c.StartsAt, EndsAt: c.EndsAt, Status: c.Status, Revision: c.ExpectedRevision + 1}
	if c.Status == rental.RequirementConfirmed {
		if s.free(c.EquipmentID, c.StartsAt, c.EndsAt) < c.Quantity {
			return nil, apperrors.Wrap(apperrors.ErrConflict, "Bestand reicht nicht")
		}
		allocation := uuid.NewSHA1(c.RequirementID, []byte("allocation"))
		next.AllocationID = &allocation
	}
	s.commands++
	s.requirements[c.RequirementID] = next
	s.accepted[c.OperationID] = &rental.RequirementResult{OperationID: c.OperationID, Requirement: next, AcceptedAt: time.Now()}
	return s.accepted[c.OperationID], nil
}

func (s *stockDouble) ListRequirements(_ context.Context, _ string, project, equipment *uuid.UUID) ([]rental.Requirement, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []rental.Requirement{}
	for _, r := range s.requirements {
		if (project == nil || r.ProjectID == *project) && (equipment == nil || r.EquipmentID == *equipment) {
			list = append(list, r)
		}
	}
	return list, nil
}

func (s *stockDouble) ListProject(_ context.Context, _ string, project uuid.UUID) ([]rental.Allocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []rental.Allocation{}
	for _, a := range s.manual {
		if a.ProjectID == project {
			list = append(list, a)
		}
	}
	for _, r := range s.requirements {
		if r.ProjectID == project && r.AllocationID != nil {
			id := r.ID
			list = append(list, rental.Allocation{ID: *r.AllocationID, ProjectID: project, EquipmentID: r.EquipmentID, RequirementID: &id,
				SourceKind: r.Kind, Quantity: r.Quantity, StartsAt: &r.StartsAt, EndsAt: &r.EndsAt, Status: "planned"})
		}
	}
	return list, nil
}

func (s *stockDouble) ExecutePacking(ctx context.Context, auth string, c rental.PackingCommand) (*rental.PackingResult, error) {
	allocations, _ := s.ListProject(ctx, auth, c.ProjectID)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range allocations {
		if a.ID == c.AllocationID {
			line := rental.PackingLine{ID: c.ItemID, PacklistID: c.PacklistID, ProjectID: c.ProjectID, EquipmentID: a.EquipmentID,
				AllocationID: a.ID, Revision: 1, Status: "active", Allocation: a}
			s.packing[c.ItemID] = line
			return &rental.PackingResult{OperationID: c.OperationID, Action: c.Action, Packing: line, AcceptedAt: time.Now()}, nil
		}
	}
	return nil, apperrors.ErrNotFound
}

func (s *stockDouble) ListPacking(_ context.Context, _ string, project, packlist uuid.UUID) ([]rental.PackingLine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []rental.PackingLine{}
	for _, line := range s.packing {
		if line.ProjectID == project && line.PacklistID == packlist {
			list = append(list, line)
		}
	}
	return list, nil
}

func (s *stockDouble) ExecutePackingLifecycle(context.Context, string, rental.PackingLifecycleCommand) (*rental.PackingLifecycleResult, error) {
	return nil, errors.New("unexpected lifecycle command")
}

func (s *stockDouble) Execute(context.Context, string, rental.Command) (*rental.Result, error) {
	return nil, errors.New("unexpected movement")
}

func (s *stockDouble) Forecast(_ context.Context, _ string, equipment uuid.UUID, start, end time.Time, _ int) (*domain.StockForecast, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := s.capacity[equipment]; !known {
		return nil, apperrors.ErrNotFound
	}
	return &domain.StockForecast{EquipmentName: "Box", Available: int64(s.free(equipment, start, end.AddDate(0, 0, 1)))}, nil
}

// Allocate proposes the first free items of a type, like the inventory does.
func (s *stockDouble) Allocate(_ context.Context, _, from, until string, lines []domain.ArticleLine) ([]domain.ArticleAnswer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start, end, err := rental.ParseBounds(from, until)
	if err != nil {
		return nil, err
	}
	answers, used := []domain.ArticleAnswer{}, map[uuid.UUID]int{}
	for _, line := range lines {
		answer := domain.ArticleAnswer{ArticleRef: line.ArticleRef, Found: true}
		members, needed := s.types[line.ID], line.Quantity
		if line.Kind == domain.ArticleDevice {
			members = []uuid.UUID{line.ID}
		} else if answer.Found = members != nil; !answer.Found {
			needed = 0
		}
		for _, id := range members {
			if take := min(needed, s.free(id, start, end)-used[id]); take > 0 {
				used[id], needed = used[id]+take, needed-take
				answer.Allocations = append(answer.Allocations, domain.ArticleAllocation{EquipmentID: id, Quantity: take})
			}
		}
		if needed > 0 {
			answer.Missing = []domain.ArticleMissing{{Name: "Movinghead", Unit: "Stück", Quantity: needed}}
		}
		answers = append(answers, answer)
	}
	return answers, nil
}

type creationFixture struct {
	stock     *stockDouble
	projects  *ProjectRepo
	service   *application.ProjectCreationService
	reserve   *application.ReservationService
	packlists *application.PacklistService
	caller    application.Caller
	source    *domain.Project
}

func day(raw string) *time.Time {
	value, err := time.Parse("2006-01-02", raw)
	if err != nil {
		panic(err)
	}
	return &value
}

func creationTest(t *testing.T) *creationFixture {
	t.Helper()
	projects, source := testProjectDB(t)
	customer := uuid.New()
	source.CustomerID, source.Budget = &customer, 9_000_000_000
	source.StartDate, source.EndDate, source.SetupDate, source.TeardownDate = day("2026-05-08"), day("2026-05-09"), day("2026-05-07"), day("2026-05-10")
	if err := projects.Update(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	// As in production the journal has its own connections, otherwise callers that
	// hold a project wait for each other on a small pool.
	journal, err := pgxpool.NewWithConfig(context.Background(), projects.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(journal.Close)
	stock := newStockDouble()
	reserve := application.NewReservationService(NewReservationRepo(projects.pool, journal), projects, zerolog.Nop(), stock)
	packlists := application.NewPacklistService(NewPacklistRepo(projects.pool, projects.pool, journal), projects, zerolog.Nop(), stock)
	return &creationFixture{stock: stock, projects: projects, reserve: reserve, packlists: packlists, source: source,
		service: application.NewProjectCreationService(projects, projects, reserve, packlists, stock, stock, zerolog.Nop()),
		caller:  application.Caller{Tenant: source.TenantID, User: uuid.New(), Auth: "Bearer test"}}
}

func (f *creationFixture) equipment(capacity int) uuid.UUID {
	id := uuid.New()
	f.stock.capacity[id] = capacity
	return id
}

func (f *creationFixture) reservation(t *testing.T, equipment uuid.UUID, quantity int, from, to string) *domain.Reservation {
	t.Helper()
	ctx := context.Background()
	r, err := f.reserve.CreateAuthoritative(ctx, f.caller.Auth, f.caller.Tenant, application.CreateReservationRequest{OperationID: uuid.New(),
		ProjectID: f.source.ID, EquipmentID: equipment, Quantity: quantity, StartDate: from, EndDate: to})
	if err != nil {
		t.Fatal(err)
	}
	r, err = f.reserve.UpdateAuthoritative(ctx, f.caller.Auth, r.ID, f.caller.Tenant, application.UpdateReservationStatusRequest{OperationID: uuid.New(), Status: "confirmed"}, "status")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (f *creationFixture) count(t *testing.T) int64 {
	t.Helper()
	_, total, err := f.projects.List(context.Background(), f.caller.Tenant, domain.ProjectFilter{Page: 1, PerPage: 10})
	if err != nil {
		t.Fatal(err)
	}
	return total
}

func TestCopyProjectMovesMaterialAndReportsShortages(t *testing.T) {
	f := creationTest(t)
	ctx := context.Background()
	enough, scarce := f.equipment(4), f.equipment(2)
	first := f.reservation(t, enough, 4, "2026-05-07", "2026-05-10")
	second := f.reservation(t, scarce, 2, "2026-05-08", "2026-05-09")
	direct := f.equipment(1)
	f.stock.manual = append(f.stock.manual, rental.Allocation{ID: uuid.New(), ProjectID: f.source.ID, EquipmentID: direct, SourceKind: "manual", Quantity: 1, Status: "returned"},
		rental.Allocation{ID: uuid.New(), ProjectID: f.source.ID, EquipmentID: direct, SourceKind: "manual", Quantity: 1, Status: "released"})
	list, err := f.packlists.CreatePackingHeader(ctx, f.caller.Tenant, f.caller.User, application.CreatePacklistRequest{OperationID: uuid.New(), ProjectID: f.source.ID, Name: "Wagen 1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*domain.Reservation{first, second} {
		if _, err := f.packlists.ChangePacking(ctx, f.caller.Auth, f.caller.Tenant, list.ID, uuid.Nil, "bind", application.PackingChange{OperationID: uuid.New(), AllocationID: *r.AllocationID}); err != nil {
			t.Fatal(err)
		}
	}
	// One unit is no longer in stock for the new date.
	f.stock.capacity[scarce] = 1
	request := application.CopyProjectRequest{OperationID: uuid.New(), Name: "Sommerfest 2027", StartDate: "2027-05-08", IncludeMaterial: true, IncludePacklist: true}
	copied, err := f.service.Copy(ctx, f.caller, f.source.ID, request)
	if err != nil {
		t.Fatal(err)
	}
	p := copied.Project
	if !copied.Created || p.Status != domain.ProjectStatusInquiry || p.ProjectNumber != "" || p.Budget != f.source.Budget || *p.CustomerID != *f.source.CustomerID {
		t.Fatalf("master data: %+v", p)
	}
	for want, got := range map[string]*time.Time{"2027-05-08": p.StartDate, "2027-05-09": p.EndDate, "2027-05-07": p.SetupDate, "2027-05-10": p.TeardownDate} {
		if got == nil || got.Format("2006-01-02") != want {
			t.Fatalf("date %s: %v", want, got)
		}
	}
	if len(copied.Reservations) != 2 || len(copied.Shortages) != 1 {
		t.Fatalf("transfer: %+v", copied.CreationResult)
	}
	for _, r := range copied.Reservations {
		if r.StartDate != "2027-05-07" || r.EndDate != "2027-05-10" {
			t.Fatalf("material date: %+v", r)
		}
	}
	short := copied.Shortages[0]
	if short.EquipmentID != scarce || short.Quantity != 2 || *short.Available != 1 || *short.Missing != 1 || short.Reason != domain.ShortageNotAvailable || short.ReservationID == nil {
		t.Fatalf("shortage: %+v", short)
	}
	if open := f.stock.requirements[*short.ReservationID]; open.Status != rental.RequirementPending || open.AllocationID != nil {
		t.Fatalf("shortage must not hold stock: %+v", open)
	}
	if len(copied.Packlists) != 1 || copied.Packlists[0].Items != 1 || copied.Packlists[0].Skipped != 1 || copied.Packlists[0].Name != "Wagen 1" {
		t.Fatalf("packlists: %+v", copied.Packlists)
	}
	commands := f.stock.commands
	again, err := f.service.Copy(ctx, f.caller, f.source.ID, request)
	if err != nil || again.Created || again.Project.ID != p.ID || len(again.Shortages) != 1 || f.stock.commands != commands || f.count(t) != 2 {
		t.Fatalf("repeated copy: %+v %v", again, err)
	}
	request.Name = "Anderer Name"
	if _, err := f.service.Copy(ctx, f.caller, f.source.ID, request); err == nil {
		t.Fatal("operation_id was reused for a different copy")
	}
	foreign := f.caller
	foreign.Tenant = uuid.New()
	request.OperationID = uuid.New()
	if _, err := f.service.Copy(ctx, foreign, f.source.ID, request); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant copied the project: %v", err)
	}
}

func TestInterruptedCopyContinuesWithTheSamePlan(t *testing.T) {
	f := creationTest(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		f.reservation(t, f.equipment(1), 1, "2026-05-08", "2026-05-09")
	}
	request := application.CopyProjectRequest{OperationID: uuid.New(), Name: "Kopie", StartDate: "2026-06-08", IncludeMaterial: true}
	// The outage hits after every single booking once.
	for i := 0; i < 5; i++ {
		f.stock.outageAfter = f.stock.commands + 1
		if _, err := f.service.Copy(ctx, f.caller, f.source.ID, request); err == nil {
			t.Fatal("outage was reported as success")
		}
	}
	f.stock.outageAfter = -1
	// Demand added in between is not part of the frozen plan.
	f.reservation(t, f.equipment(1), 1, "2026-05-08", "2026-05-09")
	copied, err := f.service.Copy(ctx, f.caller, f.source.ID, request)
	if err != nil || len(copied.Reservations) != 3 || len(copied.Shortages) != 0 || f.count(t) != 2 {
		t.Fatalf("resumed copy: %+v %v (%d projects)", copied.CreationResult, err, f.count(t))
	}
	list, _ := f.reserve.ListAuthoritative(ctx, f.caller.Auth, f.caller.Tenant, &copied.Project.ID, nil)
	if len(list) != 3 {
		t.Fatalf("material was booked twice: %d", len(list))
	}
	// Only the asked project and device are read from the database.
	device := list[0].EquipmentID
	own, err := NewReservationRepo(f.projects.pool, nil).List(ctx, f.caller.Tenant, &copied.Project.ID, &device)
	if err != nil || len(own) == 0 {
		t.Fatalf("no reservation of the device in the copy: %v", err)
	}
	for _, item := range own {
		if item.ProjectID != copied.Project.ID || item.EquipmentID != device {
			t.Fatalf("foreign reservation: %+v", item)
		}
	}
	if all, err := NewReservationRepo(f.projects.pool, nil).List(ctx, f.caller.Tenant, nil, nil); err != nil || len(all) <= 3 {
		t.Fatalf("unfiltered list: %d %v", len(all), err)
	}
}

func TestQuoteCreatesExactlyOneProject(t *testing.T) {
	f := creationTest(t)
	ctx := context.Background()
	customer, equipment, missing := uuid.New(), f.equipment(3), uuid.New()
	request := application.ProjectFromQuoteRequest{QuoteID: uuid.New(), QuoteNumber: "AN-7", CustomerID: &customer, Name: "Hochzeit", StartDate: "2026-07-01", EndDate: "2026-07-02",
		Positions: []application.QuotePosition{{Description: "Box", EquipmentID: &equipment, Quantity: "2"}, {Description: "Weg", EquipmentID: &missing, Quantity: "1"}, {Description: "Aufbau", Quantity: "4", Unit: "Std."}}}
	var wait sync.WaitGroup
	results := make([]*application.CreationResponse, 4)
	failures := make([]error, 4)
	for i := range results {
		wait.Add(1)
		go func() {
			defer wait.Done()
			results[i], failures[i] = f.service.CreateFromQuote(ctx, f.caller, request)
		}()
	}
	wait.Wait()
	created := 0
	for i, r := range results {
		if failures[i] != nil {
			t.Fatal(failures[i])
		}
		if r.Created {
			created++
		}
		if r.Project.ID != results[0].Project.ID {
			t.Fatal("one quote created several projects")
		}
	}
	if created != 1 || f.count(t) != 2 {
		t.Fatalf("created %d projects", created)
	}
	r := results[0]
	if r.Project.Status != domain.ProjectStatusConfirmed || *r.Project.QuoteID != request.QuoteID || *r.Project.CustomerID != customer ||
		r.Project.Notes != "Aus Angebot AN-7\n\nPositionen aus dem Angebot ohne Equipment-Zuordnung:\n- 4 Std. Aufbau" {
		t.Fatalf("project: %+v", r.Project)
	}
	if len(r.Reservations) != 1 || len(r.Shortages) != 1 || r.Shortages[0].Reason != domain.ShortageNotFound || len(r.Unmatched) != 1 {
		t.Fatalf("material: %+v", r.CreationResult)
	}
	request.Name = "Geändert"
	if again, err := f.service.CreateFromQuote(ctx, f.caller, request); err != nil || again.Project.ID != r.Project.ID || again.Project.Name != "Hochzeit" {
		t.Fatalf("edited quote: %+v %v", again, err)
	}
	other := f.caller
	other.Tenant = uuid.New()
	request.Positions = nil
	if foreign, err := f.service.CreateFromQuote(ctx, other, request); err != nil || foreign.Project.ID == r.Project.ID {
		t.Fatalf("quote IDs must be tenant scoped: %v", err)
	}
}

func TestProjectSearchCoversNumberContactAndLiteralWildcards(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx := context.Background()
	p.ProjectNumber, p.ContactName, p.VenueName, p.Name = "P-2026-17", "Frau Huber", "Stadthalle", "100% Musik"
	if err := repo.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int64{"2026-17": 1, "huber": 1, "stadthalle": 1, "100%": 1, "0_%": 0, "nichts": 0} {
		search := query
		if _, total, err := repo.List(ctx, p.TenantID, domain.ProjectFilter{Search: &search, Page: 1, PerPage: 5}); err != nil || total != want {
			t.Fatalf("%q: %d %v", query, total, err)
		}
		if _, total, err := repo.Search(ctx, p.TenantID, query, 1, 5); err != nil || total != want {
			t.Fatalf("search %q: %d %v", query, total, err)
		}
	}
}
