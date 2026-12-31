package peer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

// side is a complete installation: own database schema, own server, own key.
type side struct {
	t      *testing.T
	link   *Link
	pool   *pgxpool.Pool
	server *httptest.Server
	tenant uuid.UUID
	cfg    Config
	// wrap may tamper with requests and answers like somebody on the line.
	wrap atomic.Pointer[func(http.Handler) http.Handler]
}

var testKey = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))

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
	schema := pgx.Identifier{"peer_" + uuid.New().String()[:8]}.Sanitize()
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
	if err := database.RunMigrations(ctx, pool, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE effects (seq SERIAL, partner UUID, note TEXT)`); err != nil {
		t.Fatal(err)
	}
	return pool
}

func newSide(t *testing.T, name string, reachable bool) *side {
	t.Helper()
	s := &side{t: t, pool: testPool(t), tenant: uuid.New()}
	var router http.Handler
	s.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wrap := s.wrap.Load(); wrap != nil {
			(*wrap)(router).ServeHTTP(w, r)
			return
		}
		router.ServeHTTP(w, r)
	}))
	// Shorter than the hold of a poll, as in production.
	s.server.Config.ReadTimeout, s.server.Config.WriteTimeout = time.Second, time.Second
	s.cfg = Config{EncryptionKey: testKey, PublicURL: "http://" + s.server.Listener.Addr().String(), AllowPrivate: true}
	s.link = s.newLink()
	mux := chi.NewRouter()
	s.link.Routes(mux)
	router = mux
	s.server.Start()
	t.Cleanup(s.server.Close)
	mode := addressDefault
	if !reachable {
		mode = addressNone
	}
	if _, err := s.link.SaveProfile(t.Context(), s.tenant, ProfileInput{Name: name, AddressMode: mode}); err != nil {
		t.Fatal(err)
	}
	return s
}

// newLink creates one process of this installation.
func (s *side) newLink() *Link {
	link, err := New(s.pool, s.cfg, zerolog.Nop())
	if err != nil {
		s.t.Fatal(err)
	}
	link.backoff = func(int) time.Duration { return 200 * time.Millisecond }
	link.hold = 2500 * time.Millisecond
	link.Handle("test.note", func(ctx context.Context, tx pgx.Tx, partner Partner, payload json.RawMessage) (any, error) {
		var note string
		if json.Unmarshal(payload, &note) != nil {
			return nil, Reject("unlesbar")
		}
		if note == "nein" {
			return nil, Reject("Das wollen wir nicht.")
		}
		_, err := tx.Exec(ctx, `INSERT INTO effects (partner, note) VALUES ($1, $2)`, partner.ID, note)
		return "erhalten: " + note, err
	})
	return link
}

func (s *side) run(links ...*Link) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, len(links)+1)
	for _, link := range append(links, s.link) {
		go func() { link.Run(ctx); done <- struct{}{} }()
	}
	s.t.Cleanup(func() {
		cancel()
		for range len(links) + 1 {
			<-done
		}
	})
}

func (s *side) tamper(wrap func(http.Handler) http.Handler) {
	if wrap == nil {
		s.wrap.Store(nil)
		return
	}
	s.wrap.Store(&wrap)
}

// offline drops every connection like a server that lost its network.
func offline(http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
}

func (s *side) invite(partner *uuid.UUID) string {
	s.t.Helper()
	created, err := s.link.Invite(s.t.Context(), s.tenant, uuid.New(), partner)
	if err != nil {
		s.t.Fatal(err)
	}
	return created.Code
}

func (s *side) addPartner(name string) uuid.UUID {
	s.t.Helper()
	var id uuid.UUID
	s.must(s.pool.QueryRow(s.t.Context(), `INSERT INTO federation_partners (tenant_id, partner_name) VALUES ($1, $2) RETURNING id`, s.tenant, name).Scan(&id))
	return id
}

func (s *side) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *side) exec(sql string, args ...any) {
	s.t.Helper()
	_, err := s.pool.Exec(s.t.Context(), sql, args...)
	s.must(err)
}

func (s *side) count(sql string, args ...any) (n int) {
	s.t.Helper()
	s.must(s.pool.QueryRow(s.t.Context(), `SELECT COUNT(*) FROM `+sql, args...).Scan(&n))
	return n
}

func (s *side) send(partner uuid.UUID, notes ...string) {
	s.t.Helper()
	for _, note := range notes {
		s.must(database.WithTx(s.t.Context(), s.pool, func(tx pgx.Tx) error {
			_, err := s.link.Send(s.t.Context(), tx, Partner{TenantID: s.tenant, ID: partner}, "test.note", note)
			return err
		}))
	}
}

func (s *side) effects() string {
	s.t.Helper()
	var notes string
	s.must(s.pool.QueryRow(s.t.Context(), `SELECT COALESCE(string_agg(note, ',' ORDER BY seq), '') FROM effects`).Scan(&notes))
	return notes
}

func (s *side) view(partner uuid.UUID) *View {
	s.t.Helper()
	items, _, err := s.link.Connections(s.t.Context(), s.tenant, 100, 0)
	s.must(err)
	for _, item := range items {
		if item.ID == partner {
			return item
		}
	}
	return &View{}
}

func (s *side) call(partner uuid.UUID, note string) (string, error) {
	var answer string
	err := s.link.Call(s.t.Context(), Partner{TenantID: s.tenant, ID: partner}, "test.note", note, &answer)
	return answer, err
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("not reached: %s", what)
}

// pair returns two connected sides; atA and atB are the partner ids there.
func pair(t *testing.T, bReachable bool) (a, b *side, atA, atB uuid.UUID) {
	t.Helper()
	a, b = newSide(t, "Licht Süd", true), newSide(t, "Ton Nord", bReachable)
	atB, err := b.link.Connect(t.Context(), b.tenant, a.invite(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	a.must(a.pool.QueryRow(t.Context(), `SELECT partner_id FROM federation_connections`).Scan(&atA))
	for _, s := range []*side{a, b} { // no pause after connecting
		s.exec(`UPDATE federation_connections SET retry_at = NOW()`)
	}
	return a, b, atA, atB
}
