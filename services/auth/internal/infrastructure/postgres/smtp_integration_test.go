package postgres

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

func smtpDB(t *testing.T) (*SMTPRepo, uuid.UUID, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	base, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	schema := "smtp_" + uuid.New().String()[:8]
	if _, e = base.Exec(ctx, `CREATE SCHEMA `+schema); e != nil {
		t.Fatal(e)
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal(e)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	// Even concurrent SMTP attempts must progress with one pool connection.
	cfg.MaxConns = 1
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { pool.Close(); _, _ = base.Exec(ctx, `DROP SCHEMA `+schema+` CASCADE`); base.Close() })
	raw, e := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "001_init.sql"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, string(raw)); e != nil {
		t.Fatal(e)
	}
	a, b := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{a, b} {
		if _, e = pool.Exec(ctx, `INSERT INTO tenants(id,name,slug) VALUES($1,'synthetic',$2)`, id, id.String()); e != nil {
			t.Fatal(e)
		}
	}
	_, e = pool.Exec(ctx, `INSERT INTO tenant_config(tenant_id,key,value) VALUES($1,'email.smtp','{"host":"smtp.example.test","port":"587","password":"legacy-sensitive","sender_email":"from@example.test","username":"legacy-user"}')`, a)
	if e != nil {
		t.Fatal(e)
	}
	_, e = pool.Exec(ctx, `INSERT INTO tenant_config(tenant_id,key,value) VALUES($1,'email.smtp','{"host":"smtp.example.test","port":"465","tls":true,"password":"second-secret","sender_email":"second@example.test"}')`, b)
	if e != nil {
		t.Fatal(e)
	}
	raw, e = os.ReadFile(filepath.Join("..", "..", "..", "migrations", "004_tenant_smtp.sql"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, string(raw)); e != nil {
		t.Fatal(e)
	}
	codec, e := maildelivery.NewCodec(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	if e != nil {
		t.Fatal(e)
	}
	return NewSMTPRepo(pool, codec), a, b
}
func smtpSave(revision int64) maildelivery.SaveConfig {
	return maildelivery.SaveConfig{ExpectedRevision: revision, Host: "smtp.example.test", Port: 587, Username: "user", SenderEmail: "from@example.test", TLSMode: "starttls", PasswordAction: "keep"}
}
func TestSMTPMigrationCASAndSecretActions(t *testing.T) {
	r, a, b := smtpDB(t)
	ctx := context.Background()
	if e := r.MigrateLegacy(ctx); e != nil {
		t.Fatal(e)
	}
	if e := r.MigrateLegacy(ctx); e != nil {
		t.Fatal(e)
	}
	c, rev, e := r.ConfigForTenant(ctx, a)
	if e != nil || rev != 1 || c.Password != "legacy-sensitive" {
		t.Fatalf("legacy conversion failed %v", e)
	}
	var count int
	if e = r.pool.QueryRow(ctx, `SELECT count(*) FROM tenant_config WHERE key='email.smtp'`).Scan(&count); e != nil || count != 0 {
		t.Fatal("plaintext remains")
	}
	var cipher, legacy []byte
	if e = r.pool.QueryRow(ctx, `SELECT password_ciphertext,legacy_ciphertext FROM tenant_smtp_config WHERE tenant_id=$1`, a).Scan(&cipher, &legacy); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(cipher, []byte(c.Password)) || bytes.Contains(legacy, []byte(c.Password)) {
		t.Fatal("plaintext stored")
	}
	if _, e = r.codec.Open(b, "smtp-password:v1", cipher); e == nil {
		t.Fatal("foreign decrypt")
	}
	if _, e = r.pool.Exec(ctx, `INSERT INTO tenant_config(tenant_id,key,value) VALUES($1,'email.smtp','{}')`, b); e == nil {
		t.Fatal("plaintext write allowed")
	}
	if second, rev, e := r.ConfigForTenant(ctx, b); e != nil || rev != 1 || second.Password != "second-secret" || second.TLSMode != "implicit" {
		t.Fatal("tenant leak")
	}
	cmd := smtpSave(1)
	public, e := r.Save(ctx, a, cmd)
	if e != nil || public.Revision != 2 || !public.PasswordSet {
		t.Fatal(e)
	}
	if _, e = r.Save(ctx, a, cmd); e == nil {
		t.Fatal("stale save accepted")
	}
	cmd.ExpectedRevision = 2
	cmd.PasswordAction = "replace"
	cmd.Password = "new-secret"
	if _, e = r.Save(ctx, a, cmd); e != nil {
		t.Fatal(e)
	}
	cmd.ExpectedRevision = 3
	cmd.PasswordAction = "keep"
	cmd.Password = ""
	host := cmd.Host
	cmd.Host = "other-server.example.invalid"
	if _, e = r.Save(ctx, a, cmd); e == nil {
		t.Fatal("stored password must not follow to another server")
	}
	cmd.Host = host
	cmd.PasswordAction = "clear"
	if _, e = r.Save(ctx, a, cmd); e != nil {
		t.Fatal(e)
	}
	c, _, e = r.ConfigForTenant(ctx, a)
	if e != nil || c.Password != "" {
		t.Fatal("password not cleared")
	}
}

type countedSMTP struct{ calls atomic.Int32 }

func (s *countedSMTP) Send(_ context.Context, _ maildelivery.Config, _ maildelivery.Message) maildelivery.Outcome {
	s.calls.Add(1)
	return maildelivery.Outcome{Status: "accepted", Code: "accepted_by_smtp"}
}
func TestSMTPTestConcurrencyReplayAndStaleFence(t *testing.T) {
	r, tenant, foreign := smtpDB(t)
	ctx := context.Background()
	if e := r.MigrateLegacy(ctx); e != nil {
		t.Fatal(e)
	}
	sender := &countedSMTP{}
	svc := application.NewSMTPService(r, sender)
	actor := uuid.New()
	cmd := maildelivery.TestCommand{OperationID: uuid.New(), ExpectedRevision: 1, To: "to@example.test"}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, e := svc.Test(ctx, tenant, actor, cmd); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	first, e := svc.Test(ctx, tenant, actor, cmd)
	if e != nil || first.Status != "accepted" || sender.calls.Load() != 1 {
		t.Fatalf("repeated send or bad result: %v calls=%d", e, sender.calls.Load())
	}
	second, e := svc.Test(ctx, tenant, actor, cmd)
	if e != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("receipt changed")
	}
	if _, e = svc.Test(ctx, tenant, uuid.New(), cmd); e == nil {
		t.Fatal("actor collision accepted")
	}
	changed := cmd
	changed.To = "other@example.test"
	if _, e = svc.Test(ctx, tenant, actor, changed); e == nil {
		t.Fatal("changed body accepted")
	}
	if _, e = r.pool.Exec(ctx, `DELETE FROM smtp_test_operations WHERE tenant_id=$1`, tenant); e == nil {
		t.Fatal("receipt deleted")
	}
	cmd.OperationID = uuid.New()
	cmd.ExpectedRevision = 2
	stale, e := svc.Test(ctx, tenant, actor, cmd)
	if e != nil || stale.Status != "failure" || stale.Code != "configuration_changed" {
		t.Fatal("stale command not terminal")
	}
	if _, e = r.Save(ctx, tenant, smtpSave(1)); e != nil {
		t.Fatal(e)
	}
	retry, e := svc.Test(ctx, tenant, actor, cmd)
	if e != nil || !reflect.DeepEqual(stale, retry) || sender.calls.Load() != 1 {
		t.Fatal("stale retry resent")
	}
	other, e := svc.Test(ctx, foreign, actor, cmd)
	if e != nil || other.TenantID != foreign {
		t.Fatal("cross tenant leak")
	}
	raw, _ := json.Marshal(first)
	if bytes.Contains(raw, []byte("legacy-sensitive")) {
		t.Fatal("receipt secret leak")
	}
}

func TestSMTPInterruptedClaimNeverResends(t *testing.T) {
	r, tenant, _ := smtpDB(t)
	ctx := context.Background()
	if e := r.MigrateLegacy(ctx); e != nil {
		t.Fatal(e)
	}
	cmd := maildelivery.TestCommand{OperationID: uuid.New(), ExpectedRevision: 1, To: "to@example.test"}
	actor := uuid.New()
	before, claimed, e := r.ClaimTest(ctx, tenant, actor, cmd)
	if e != nil || !claimed {
		t.Fatal(e)
	}
	// Simulate process loss after its committed claim; SMTP may already have accepted.
	sender := &countedSMTP{}
	svc := application.NewSMTPService(r, sender)
	before.Code = "interrupted_attempt_final"
	for i := 0; i < 3; i++ {
		after, e := svc.Test(ctx, tenant, actor, cmd)
		if e != nil || !reflect.DeepEqual(before, after) || after.Status != "unknown" || sender.calls.Load() != 0 {
			t.Fatal("interrupted attempt was retried or changed")
		}
	}
	var finished bool
	if e := r.pool.QueryRow(ctx, `SELECT finished FROM smtp_test_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, cmd.OperationID).Scan(&finished); e != nil || !finished {
		t.Fatal("orphan not frozen terminal")
	}
}
