package postgres

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

func personalDataPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx, schema := context.Background(), "crew_"+strings.ReplaceAll(uuid.NewString(), "-", "")
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestAnonymizeLinkedCrewMember(t *testing.T) {
	pool, ctx := personalDataPool(t), context.Background()
	store, tenant, user, member, other := NewPersonalDataRepo(pool), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []struct {
		id   uuid.UUID
		user *uuid.UUID
	}{{member, &user}, {other, nil}} {
		exec(`INSERT INTO crew_members(id,tenant_id,first_name,last_name,email,phone,notes,skills,hourly_rate,user_id) VALUES($1,$2,'Jo','Technik','jo@example.test','0123','Allergie','{Licht}',4500,$3)`, m.id, tenant, m.user)
		exec(`INSERT INTO crew_qualifications(crew_member_id,tenant_id,name) VALUES($1,$2,'Rigger')`, m.id, tenant)
		exec(`INSERT INTO crew_availability(crew_member_id,tenant_id,date,note) VALUES($1,$2,'2026-01-01','Arzt')`, m.id, tenant)
		exec(`INSERT INTO crew_availability_blocks(crew_member_id,tenant_id,block_type,start_date,end_date,notes) VALUES($1,$2,'vacation','2026-01-01','2026-01-02','Arzt')`, m.id, tenant)
	}
	assignment := uuid.New()
	exec(`INSERT INTO crew_assignments(id,crew_member_id,project_id,tenant_id,start_date,end_date,status,notes,response_message,project_name) VALUES($1,$2,$3,$4,CURRENT_DATE+5,CURRENT_DATE+6,'confirmed','Notiz','Komme später','Messe')`, assignment, member, uuid.New(), tenant)
	exec(`INSERT INTO time_entries(tenant_id,crew_member_id,check_in_time,status) VALUES($1,$2,NOW(),'active')`, tenant, member)
	exec(`INSERT INTO crew_booking_requests(id,assignment_id,crew_member_id,project_id,tenant_id,crew_member_name,crew_member_email,project_name,message,token_hash,expires_at)
		VALUES($1,$2,$3,$4,$5,'Jo Technik','jo@example.test','Messe','Hallo Jo','\x01fe02fd03fc',NOW()+interval '1 day')`, uuid.New(), assignment, member, uuid.New(), tenant)

	subject := personaldata.Subject{UserID: &user}
	preview, err := store.Preview(ctx, tenant, subject)
	if err != nil || len(preview.Open) != 3 {
		t.Fatalf("Vorschau: %+v %v", preview, err)
	}
	if err := store.Anonymize(ctx, tenant, subject); !errors.Is(err, personaldata.ErrOpenItems) {
		t.Fatalf("offene Vorgänge übergangen: %v", err)
	}
	exec(`UPDATE time_entries SET status='completed', check_out_time=NOW(), duration_minutes=60`)
	exec(`UPDATE crew_booking_requests SET status='accepted'`)
	exec(`UPDATE crew_assignments SET status='completed'`)
	// Fremde Firma und Benutzer ohne Crew-Eintrag: nichts zu tun, kein Fehler.
	if err := store.Anonymize(ctx, uuid.New(), subject); err != nil {
		t.Fatal(err)
	}
	stranger := uuid.New()
	if preview, err := store.Preview(ctx, tenant, personaldata.Subject{UserID: &stranger}); err != nil || len(preview.Removes) != 0 {
		t.Fatalf("Unbekannter: %+v %v", preview, err)
	}
	everything := func(id uuid.UUID) (all string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT concat((SELECT jsonb_agg(m) FROM crew_members m WHERE id=$1),(SELECT jsonb_agg(q) FROM crew_qualifications q WHERE crew_member_id=$1),
			(SELECT jsonb_agg(a) FROM crew_availability a WHERE crew_member_id=$1),(SELECT jsonb_agg(b) FROM crew_availability_blocks b WHERE crew_member_id=$1),
			(SELECT jsonb_agg(a) FROM crew_assignments a WHERE crew_member_id=$1),(SELECT jsonb_agg(r) FROM crew_booking_requests r WHERE crew_member_id=$1))`, id).Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	if !strings.Contains(everything(member), "Technik") {
		t.Fatal("fremde Firma hat Daten entfernt")
	}
	for range 2 {
		if err := store.Anonymize(ctx, tenant, subject); err != nil {
			t.Fatal(err)
		}
	}
	for _, trace := range []string{"Jo", "jo@", "0123", "Allergie", "Licht", "4500", "Rigger", "Arzt", "Notiz", "Komme", "Hallo", `\\x01fe02fd03fc`} {
		if strings.Contains(everything(member), trace) {
			t.Errorf("%q ist noch gespeichert: %s", trace, everything(member))
		}
	}
	if !strings.Contains(everything(other), "Technik") || !strings.Contains(everything(other), "Rigger") {
		t.Fatal("ein anderes Crew-Mitglied wurde verändert")
	}
	var entries int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM time_entries WHERE crew_member_id=$1`, member).Scan(&entries); err != nil || entries != 1 {
		t.Fatalf("Zeitnachweis: %d %v", entries, err)
	}
}
