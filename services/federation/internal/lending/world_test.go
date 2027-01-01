package lending

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	common "github.com/jeckersberger/EquipFlow/pkg/common/peer"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

// gear is a device in the stock of a fake installation, booking its place in a project.
type gear struct {
	ID, Type, Category uuid.UUID
	Name, Barcode      string
	Quantity           int
	DayRate            int64
}

type booking struct {
	ID, Project            uuid.UUID
	Gear                   *gear
	Quantity               int
	Out, Returned, Damaged int
	From, Until            time.Time
	Cancelled              bool
}

// backend stands in for all other services of an installation. It keeps the same
// promises: half-open periods, one quote per order and one project per quote.
type backend struct {
	mu       sync.Mutex
	gear     []*gear
	bookings []*booking
	projects map[uuid.UUID]uuid.UUID // by quote
	quotes   map[uuid.UUID]*fakeQuote
	synced   map[uuid.UUID]syncRequest
	kept     bool   // the borrower has not scanned the devices back in yet
	during   func() // happens while the stock is being brought in line
	modules  *[]string
	customer uuid.UUID
	tenant   uuid.UUID
	down     atomic.Bool

	people      map[uuid.UUID]string // own crew: id and name
	assignments map[uuid.UUID]*fakeAssignment
	tasks       map[uuid.UUID]map[string]any
	broken      string // a path that fails
}

type fakeAssignment struct {
	ID      uuid.UUID `json:"id"`
	Member  uuid.UUID `json:"-"`
	Project uuid.UUID `json:"project_id"`
	Role    string    `json:"role"`
	From    time.Time `json:"starts_at"`
	Until   time.Time `json:"ends_at"`
	Place   string    `json:"place"`
	Status  string    `json:"status"`
}

func (b *backend) busy(member uuid.UUID, from, until time.Time, except uuid.UUID) string {
	for _, a := range b.assignments {
		if a.Member == member && a.ID != except && a.Project != except && a.Status != "cancelled" && a.From.Before(until) && from.Before(a.Until) {
			return "assigned"
		}
	}
	return ""
}

// crew stands in for the crew-service and the tasks.
func (b *backend) crew(handle func(method, path string, work func(r *http.Request) (any, error)), id func(*http.Request) uuid.UUID) {
	one := func(r *http.Request) *fakeAssignment {
		return b.assignments[uuid.MustParse(chi.URLParam(r, "assignment"))]
	}
	handle("GET", "/api/v1/crew/free", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		from, _ := time.Parse(time.RFC3339, q.Get("from"))
		until, _ := time.Parse(time.RFC3339, q.Get("until"))
		except, _ := uuid.Parse(q.Get("except_project"))
		list := []person{}
		for member, name := range b.people {
			account := member // the same id is good enough here
			list = append(list, person{ID: member, UserID: &account, Name: name, Busy: b.busy(member, from, until, except)})
		}
		return list, nil
	})
	handle("GET", "/api/v1/crew-assignments", func(r *http.Request) (any, error) {
		list := []*fakeAssignment{}
		for _, a := range b.assignments {
			if a.Project.String() == r.URL.Query().Get("project_id") {
				list = append(list, a)
			}
		}
		return list, nil
	})
	handle("POST", "/api/v1/crew/{id}/assignments", func(r *http.Request) (any, error) {
		a := decode[*fakeAssignment](r)
		if a.Member, a.Status = id(r), "planned"; b.busy(a.Member, a.From, a.Until, a.ID) != "" {
			return nil, errors.New("MEMBER_BUSY", "Schon eingeteilt.", 409)
		}
		b.assignments[a.ID] = a
		return a, nil
	})
	handle("PUT", "/api/v1/crew/{id}/assignments/{assignment}/times", func(r *http.Request) (any, error) {
		a, next := one(r), decode[fakeAssignment](r)
		a.From, a.Until, a.Place, a.Status = next.From, next.Until, next.Place, "planned"
		return a, nil
	})
	handle("PUT", "/api/v1/crew/{id}/assignments/{assignment}/status", func(r *http.Request) (any, error) {
		if one(r).Status == "cancelled" {
			return nil, errors.ErrConflict
		}
		one(r).Status = decode[fakeAssignment](r).Status
		return one(r), nil
	})
	handle("POST", "/api/v1/tasks", func(r *http.Request) (any, error) {
		task := decode[map[string]any](r)
		b.tasks[uuid.MustParse(task["id"].(string))] = task
		return task, nil
	})
	handle("DELETE", "/api/v1/tasks/{id}", func(r *http.Request) (any, error) {
		if b.tasks[id(r)] == nil {
			return nil, errors.ErrNotFound
		}
		delete(b.tasks, id(r))
		return map[string]any{}, nil
	})
}

type fakeQuote struct {
	quoteRecord
	Items []struct {
		Article   Ref   `json:"article"`
		Quantity  int   `json:"quantity"`
		UnitPrice int64 `json:"unit_price"`
	} `json:"items"`
	Key     uuid.UUID `json:"shop_order_id"`
	Project uuid.UUID `json:"-"`
}

func (b *backend) free(g *gear, from, until time.Time) int {
	free := g.Quantity
	for _, k := range b.bookings {
		if !k.Cancelled && k.Gear == g && k.From.Before(until) && from.Before(k.Until) {
			free -= k.Quantity - k.Returned
		}
	}
	return max(free, 0)
}

func (b *backend) visible(g *gear, rules []shareRule) bool {
	shown := false
	for _, r := range rules {
		if r.RefID == g.ID || r.RefID == g.Type || r.RefID == g.Category {
			if r.Excluded {
				return false
			}
			shown = true
		}
	}
	return shown
}

func (b *backend) offer(req offerRequest) offer {
	from, _ := time.Parse(time.RFC3339, req.Start)
	until, _ := time.Parse(time.RFC3339, req.End)
	answer := offer{Days: max(1, int(until.Sub(from).Hours()+23.99)/24), Lines: []offered{}}
	describe := func(ref Ref, quantity int) offered {
		line := offered{Ref: ref, Quantity: quantity, Unit: "Stück", Priced: true}
		for _, g := range b.gear {
			if (ref.ID != g.ID || ref.Kind != "device") && (ref.ID != g.Type || ref.Kind != "type") || !b.visible(g, req.Shares) {
				continue
			}
			line.Found, line.Name = true, g.Name
			take := min(b.free(g, from, until), quantity-line.Available)
			line.TotalNet = int64(quantity) * g.DayRate * int64(answer.Days)
			if take > 0 {
				line.Available += take
				line.Allocations = append(line.Allocations, struct {
					EquipmentID uuid.UUID `json:"equipment_id"`
					Name        string    `json:"name"`
					Quantity    int       `json:"quantity"`
				}{g.ID, g.Name, take})
			}
		}
		return line
	}
	for _, line := range req.Lines {
		answer.Lines = append(answer.Lines, describe(line.Ref, line.Quantity))
	}
	seen := map[uuid.UUID]bool{}
	for _, g := range b.gear {
		if len(req.Lines) == 0 && !seen[g.Type] && b.visible(g, req.Shares) && strings.Contains(strings.ToLower(g.Name), strings.ToLower(req.Search)) {
			seen[g.Type] = true
			answer.Lines = append(answer.Lines, describe(Ref{"type", g.Type}, req.Quantity))
			answer.Total++
		}
	}
	return answer
}

func (b *backend) routes() http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if b.down.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			b.mu.Lock()
			defer b.mu.Unlock()
			if b.broken != "" && strings.Contains(r.URL.Path, b.broken) {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	handle := func(method, path string, work func(r *http.Request) (any, error)) {
		r.MethodFunc(method, path, func(w http.ResponseWriter, r *http.Request) {
			if data, err := work(r); err != nil {
				errors.HandleError(w, err)
			} else {
				response.Success(w, data)
			}
		})
	}
	id := func(r *http.Request) uuid.UUID { return uuid.MustParse(chi.URLParam(r, "id")) }
	b.crew(handle, id)
	handle("POST", "/internal/v1/loans/offer", func(r *http.Request) (any, error) { return b.offer(decode[offerRequest](r)), nil })
	handle("POST", "/internal/v1/loans/sync", func(r *http.Request) (any, error) {
		req, result := decode[syncRequest](r), []syncedDevice{}
		b.synced[req.LoanID] = req
		if during := b.during; during != nil {
			b.during = nil
			during()
		}
		for _, d := range req.Devices {
			device := syncedDevice{Name: d.Name, Active: !d.Back}
			if d.Back && b.kept {
				device.Note = "Der Partner hat die Rückgabe gebucht, bei Ihnen ist es noch ausgegeben."
			}
			result = append(result, device)
		}
		return result, nil
	})
	handle("GET", "/internal/v1/loans/lent", func(r *http.Request) (any, error) {
		devices := []lentDevice{}
		for _, k := range b.bookings {
			if k.Project.String() == r.URL.Query().Get("project_id") && !k.Cancelled {
				devices = append(devices, lentDevice{EquipmentID: k.Gear.ID, TypeID: &k.Gear.Type, Name: k.Gear.Name, Unit: "Stück", Barcode: k.Gear.Barcode, Quantity: k.Quantity,
					CheckedOut: k.Out, Returned: k.Returned, Damaged: k.Damaged})
			}
		}
		return devices, nil
	})
	handle("GET", "/internal/v1/companies/{id}/modules", func(*http.Request) (any, error) { return map[string]any{"modules": b.modules}, nil })
	handle("GET", "/api/v1/config/finance.kleinunternehmer", func(*http.Request) (any, error) { return nil, errors.ErrNotFound })
	handle("GET", "/api/v1/customers/{id}", func(r *http.Request) (any, error) {
		if id(r) != b.customer {
			return nil, errors.ErrNotFound
		}
		return map[string]any{"id": b.customer, "tenant_id": b.tenant, "company_name": "Partner als Kunde"}, nil
	})
	handle("POST", "/api/v1/quotes", func(r *http.Request) (any, error) {
		quote := decode[*fakeQuote](r)
		for _, known := range b.quotes {
			if known.Key == quote.Key {
				return known, nil
			}
		}
		quote.ID, quote.Number, quote.Status = uuid.New(), "AN-1", "draft"
		b.quotes[quote.ID] = quote
		return quote, nil
	})
	handle("GET", "/api/v1/quotes/{id}", func(r *http.Request) (any, error) { return b.quotes[id(r)], nil })
	handle("PATCH", "/api/v1/quotes/{id}/status", func(r *http.Request) (any, error) {
		b.quotes[id(r)].Status = decode[quoteRecord](r).Status
		return b.quotes[id(r)], nil
	})
	handle("PATCH", "/api/v1/quotes/{id}/project", func(r *http.Request) (any, error) { return b.quotes[id(r)], nil })
	handle("POST", "/api/v1/projects/from-quote", func(r *http.Request) (any, error) {
		in := decode[struct {
			QuoteID   uuid.UUID `json:"quote_id"`
			Name      string    `json:"name"`
			Start     time.Time `json:"start_at"`
			End       time.Time `json:"end_at"`
			Positions []struct {
				EquipmentID uuid.UUID `json:"equipment_id"`
				Quantity    int       `json:"quantity"`
			} `json:"positions"`
		}](r)
		project, known := b.projects[in.QuoteID]
		if !known {
			project = uuid.New()
			b.projects[in.QuoteID] = project
			for _, p := range in.Positions {
				g := b.gear[slices.IndexFunc(b.gear, func(g *gear) bool { return g.ID == p.EquipmentID })]
				if b.free(g, in.Start, in.End) >= p.Quantity {
					b.bookings = append(b.bookings, &booking{ID: uuid.New(), Project: project, Gear: g, Quantity: p.Quantity, From: in.Start, Until: in.End})
				}
			}
		}
		return map[string]any{"project": map[string]any{"id": project, "name": in.Name}}, nil
	})
	handle("PUT", "/api/v1/projects/{id}", func(r *http.Request) (any, error) {
		in := decode[struct {
			Start time.Time `json:"start_at"`
			End   time.Time `json:"end_at"`
		}](r)
		for _, k := range b.of(id(r)) {
			k.Cancelled = true
			free := b.free(k.Gear, in.Start, in.End)
			k.Cancelled = false
			if free < k.Quantity {
				return nil, errors.Wrap(errors.ErrConflict, k.Gear.Name+" ist dann schon vergeben.")
			}
		}
		for _, k := range b.of(id(r)) {
			k.From, k.Until = in.Start, in.End
		}
		return map[string]any{}, nil
	})
	handle("PATCH", "/api/v1/projects/{id}/status", func(*http.Request) (any, error) { return map[string]any{}, nil })
	handle("GET", "/api/v1/reservations", func(r *http.Request) (any, error) {
		list := []map[string]any{}
		for _, k := range b.of(uuid.MustParse(r.URL.Query().Get("project_id"))) {
			list = append(list, map[string]any{"id": k.ID, "status": "confirmed"})
		}
		return list, nil
	})
	handle("PATCH", "/api/v1/reservations/{id}/status", func(r *http.Request) (any, error) {
		for _, k := range b.bookings {
			k.Cancelled = k.Cancelled || k.ID == id(r)
		}
		return map[string]any{}, nil
	})
	return r
}

func (b *backend) of(project uuid.UUID) (list []*booking) {
	for _, k := range b.bookings {
		if k.Project == project && !k.Cancelled {
			list = append(list, k)
		}
	}
	return
}

func decode[T any](r *http.Request) (value T) {
	_ = json.NewDecoder(r.Body).Decode(&value)
	return
}

type allProjects struct{}

func (allProjects) ProjectName(context.Context, string, uuid.UUID, uuid.UUID) (string, error) {
	return "Geheimes Projekt", nil
}

type noticeBox struct {
	mu   sync.Mutex
	sent map[uuid.UUID]notify.Message
}

func (n *noticeBox) Send(_ context.Context, m notify.Message) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent[m.ID] = m
	return nil
}

// firm is a complete installation with its own database, key and server.
type firm struct {
	*backend
	t       *testing.T
	pool    *pgxpool.Pool
	link    *peer.Link
	loans   *Service
	caller  Caller
	partner uuid.UUID // the other firm as known here
	notices *noticeBox
	other   *firm
	offline atomic.Bool
	stop    func()
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"lending_" + uuid.New().String()[:8]}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return pool
}

func newFirm(t *testing.T, name string) *firm {
	t.Helper()
	f := &firm{t: t, pool: testPool(t), notices: &noticeBox{sent: map[uuid.UUID]notify.Message{}},
		backend: &backend{projects: map[uuid.UUID]uuid.UUID{}, quotes: map[uuid.UUID]*fakeQuote{}, synced: map[uuid.UUID]syncRequest{},
			people: map[uuid.UUID]string{}, assignments: map[uuid.UUID]*fakeAssignment{}, tasks: map[uuid.UUID]map[string]any{}, customer: uuid.New(), tenant: uuid.New()}}
	f.must(database.RunMigrations(t.Context(), f.pool, filepath.Join("..", "..", "migrations")))
	f.caller = Caller{TenantID: f.tenant, UserID: uuid.New(), Name: "chef@example.test", Authorization: "Bearer test"}

	services := httptest.NewServer(f.routes())
	t.Cleanup(services.Close)
	client := common.New(services.URL, "Der Dienst").WithCredential("test")

	mux := chi.NewRouter()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.offline.Load() {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = conn.Close()
			}
			return
		}
		mux.ServeHTTP(w, r)
	}))
	var err error
	f.link, err = peer.New(f.pool, peer.Config{EncryptionKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))),
		PublicURL: "http://" + server.Listener.Addr().String(), AllowPrivate: true}, zerolog.Nop())
	f.must(err)
	f.link.Routes(mux)
	f.loans = New(f.pool, f.link, Services{client, client, client, client, client, client}, allProjects{}, f.notices, zerolog.Nop())
	f.loans.pause, f.loans.poll = 50*time.Millisecond, 100*time.Millisecond
	server.Start()
	t.Cleanup(server.Close)
	_, err = f.link.SaveProfile(t.Context(), f.tenant, peer.ProfileInput{Name: name, AddressMode: "default"})
	f.must(err)
	return f
}

// run starts the background work until the test ends or stop is called.
func (f *firm) run() {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() { f.link.Run(ctx) })
	wg.Go(func() { f.loans.Run(ctx) })
	f.stop = func() { cancel(); wg.Wait() }
	f.t.Cleanup(f.stop)
}

func (f *firm) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *firm) exec(sql string, args ...any) {
	f.t.Helper()
	_, err := f.pool.Exec(context.Background(), sql, args...)
	f.must(err)
}

// connect makes both firms partners.
func connect(lender, borrower *firm) {
	lender.t.Helper()
	lender.other, borrower.other = borrower, lender
	invitation, err := lender.link.Invite(lender.t.Context(), lender.tenant, uuid.New(), nil)
	lender.must(err)
	borrower.partner, err = borrower.link.Connect(borrower.t.Context(), borrower.tenant, invitation.Code, nil)
	borrower.must(err)
	lender.must(lender.pool.QueryRow(lender.t.Context(), `SELECT partner_id FROM federation_connections WHERE disconnected_at IS NULL ORDER BY connected_at DESC LIMIT 1`).Scan(&lender.partner))
}

// pair are two connected firms; the first one releases a category.
func pair(t *testing.T) (a, b *firm, category uuid.UUID) {
	t.Helper()
	a, b, category = newFirm(t, "Verleih A"), newFirm(t, "Technik B"), uuid.New()
	connect(a, b)
	a.run()
	b.run()
	_, err := a.loans.SaveSettings(t.Context(), a.tenant, uuid.New(), Settings{Enabled: true})
	a.must(err)
	a.share(Share{Kind: "category", RefID: category, Label: "Licht"})
	return a, b, category
}

func (f *firm) share(share Share) *Share {
	f.t.Helper()
	saved, err := f.loans.SaveShare(f.t.Context(), f.tenant, share)
	f.must(err)
	return saved
}

func (f *firm) add(category, kind uuid.UUID, name, barcode string, quantity int) *gear {
	f.mu.Lock()
	defer f.mu.Unlock()
	g := &gear{ID: uuid.New(), Type: kind, Category: category, Name: name, Barcode: barcode, Quantity: quantity, DayRate: 1000}
	f.gear = append(f.gear, g)
	return g
}

func (f *firm) loan(id uuid.UUID) *Loan {
	f.t.Helper()
	loan, err := f.loans.Get(context.Background(), f.tenant, id)
	f.must(err)
	return loan
}

// until waits for a state and shortens the pauses after a failure.
func (f *firm) until(id uuid.UUID, what string, reached func(*Loan) bool) *Loan {
	f.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		f.exec(`UPDATE federation_connections SET retry_at=NOW()`)
		f.other.exec(`UPDATE federation_connections SET retry_at=NOW()`)
		if loan, err := load(context.Background(), f.pool, f.tenant, id, false); err == nil && reached(loan) {
			return f.loan(id)
		}
	}
	loan, err := load(context.Background(), f.pool, f.tenant, id, false)
	f.t.Fatalf("never reached: %s; loan %+v, %v", what, loan, err)
	return nil
}

func status(want string) func(*Loan) bool {
	return func(l *Loan) bool { return l.Status == want && !l.Undelivered }
}

func at(day, hour, minute int) time.Time {
	return time.Date(2099, 5, day, hour, minute, 0, 0, time.UTC)
}

// ask searches at the partner and requests what was found first.
func (f *firm) ask(search string, quantity int, from, until time.Time) *Loan {
	f.t.Helper()
	results, err := f.loans.Search(f.t.Context(), f.tenant, Query{From: from, Until: until, Search: search, Quantity: quantity}, nil)
	f.must(err)
	if len(results) != 1 || results[0].Error != "" || len(results[0].Items) != 1 {
		f.t.Fatalf("search %q: %+v", search, results)
	}
	item := results[0].Items[0]
	loan, err := f.loans.Create(f.t.Context(), f.caller, NewLoan{ID: uuid.New(), PartnerID: f.partner, ProjectID: uuid.New(), Note: "Für Samstag",
		Terms: Terms{From: from, Until: until, Lines: []Line{{Ref: item.Ref, Name: item.Name, Unit: item.Unit, Quantity: quantity, Pieces: item.Pieces, Price: item.Price}}}})
	f.must(err)
	return loan
}

func (f *firm) confirm(id uuid.UUID) (*Loan, error) {
	f.t.Helper()
	loan := f.until(id, "request", func(l *Loan) bool { return l.Wish != nil })
	return f.loans.Confirm(f.t.Context(), f.caller, id, Input{Revision: loan.Revision, Note: "Gern", CustomerID: &f.customer})
}

// agreed is a loan that both sides see as confirmed.
func agreed(a, b *firm, search string, quantity int, from, until time.Time) *Loan {
	b.t.Helper()
	id := b.ask(search, quantity, from, until).ID
	_, err := a.confirm(id)
	a.must(err)
	return b.until(id, "confirmed", func(l *Loan) bool { return l.Status == StatusConfirmed && len(l.Devices) > 0 })
}

// scan changes the bookings of a project like the scanner does.
func (f *firm) scan(loan uuid.UUID, change func(*booking)) {
	f.t.Helper()
	project := f.loan(loan).ProjectID
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range f.of(*project) {
		change(k)
	}
}

func refusedWith(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("want error with %q, got %v", text, err)
	}
}
