package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	app "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
)

type SMTPRepo struct {
	pool  *pgxpool.Pool
	codec *maildelivery.Codec
}

func NewSMTPRepo(pool *pgxpool.Pool, codec *maildelivery.Codec) *SMTPRepo {
	return &SMTPRepo{pool: pool, codec: codec}
}
func defaultSMTP() maildelivery.Config { return maildelivery.Config{Port: 587, TLSMode: "starttls"} }
func (r *SMTPRepo) ConfigForTenant(ctx context.Context, tenant uuid.UUID) (maildelivery.Config, int64, error) {
	var raw, cipher []byte
	var revision int64
	c := defaultSMTP()
	err := r.testQueryRow(ctx, `SELECT config,password_ciphertext,revision FROM tenant_smtp_config WHERE tenant_id=$1`, tenant).Scan(&raw, &cipher, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, 0, nil
	}
	if err != nil {
		return c, 0, err
	}
	if err = json.Unmarshal(raw, &c); err != nil {
		return c, 0, err
	}
	secret, err := r.codec.Open(tenant, "smtp-password:v1", cipher)
	if err != nil {
		return c, 0, err
	}
	c.Password = string(secret)
	return c, revision, nil
}
func (r *SMTPRepo) Save(ctx context.Context, tenant uuid.UUID, cmd maildelivery.SaveConfig) (maildelivery.PublicConfig, error) {
	c := maildelivery.Config{Host: cmd.Host, Port: cmd.Port, Username: cmd.Username, SenderName: cmd.SenderName, SenderEmail: cmd.SenderEmail, BCCEmail: cmd.BCCEmail, TLSMode: cmd.TLSMode}
	if cmd.ExpectedRevision < 0 || maildelivery.ValidateConfig(c) != nil {
		return maildelivery.PublicConfig{}, app.Wrap(app.ErrBadRequest, "Bitte SMTP-Server, Port, Verschlüsselung und Absender prüfen.")
	}
	if cmd.PasswordAction != "keep" && cmd.PasswordAction != "replace" && cmd.PasswordAction != "clear" || cmd.PasswordAction != "replace" && cmd.Password != "" || cmd.PasswordAction == "replace" && (cmd.Password == "" || len(cmd.Password) > 4096) {
		return maildelivery.PublicConfig{}, app.Wrap(app.ErrBadRequest, "Bitte ein gültiges SMTP-Passwort angeben oder das bisherige beibehalten.")
	}
	tx, err := r.testBegin(ctx)
	if err != nil {
		return maildelivery.PublicConfig{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, tenant.String()+":smtp-config"); err != nil {
		return maildelivery.PublicConfig{}, err
	}
	var revision int64
	var previous, previousConfig []byte
	err = tx.QueryRow(ctx, `SELECT revision,password_ciphertext,config FROM tenant_smtp_config WHERE tenant_id=$1 FOR UPDATE`, tenant).Scan(&revision, &previous, &previousConfig)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return maildelivery.PublicConfig{}, err
	}
	if revision != cmd.ExpectedRevision {
		return maildelivery.PublicConfig{}, app.Wrap(app.ErrConflict, "Die SMTP-Einstellungen wurden zwischenzeitlich geändert. Bitte neu laden.")
	}
	if cmd.PasswordAction == "keep" && len(previous) > 0 {
		var old maildelivery.Config
		if e := json.Unmarshal(previousConfig, &old); e != nil {
			return maildelivery.PublicConfig{}, e
		}
		// The stored password belongs to the old server and must not be sent to another one.
		if !strings.EqualFold(old.Host, c.Host) {
			return maildelivery.PublicConfig{}, app.Wrap(app.ErrBadRequest, "Der SMTP-Server wurde geändert. Bitte das Passwort dafür neu eingeben.")
		}
		p, e := r.codec.Open(tenant, "smtp-password:v1", previous)
		if e != nil {
			return maildelivery.PublicConfig{}, e
		}
		c.Password = string(p)
	} else if cmd.PasswordAction == "replace" {
		c.Password = cmd.Password
	}
	secret, err := r.codec.Seal(tenant, "smtp-password:v1", []byte(c.Password))
	if err != nil {
		return maildelivery.PublicConfig{}, err
	}
	public := c
	c.Password = ""
	raw, _ := json.Marshal(c)
	_, err = tx.Exec(ctx, `INSERT INTO tenant_smtp_config(tenant_id,revision,config,password_ciphertext) VALUES($1,$2,$3,$4) ON CONFLICT(tenant_id) DO UPDATE SET revision=EXCLUDED.revision,config=EXCLUDED.config,password_ciphertext=EXCLUDED.password_ciphertext,updated_at=now()`, tenant, revision+1, raw, secret)
	if err != nil {
		return maildelivery.PublicConfig{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return maildelivery.PublicConfig{}, err
	}
	return public.Public(revision + 1), nil
}
func (r *SMTPRepo) ClaimTest(ctx context.Context, tenant, actor uuid.UUID, cmd maildelivery.TestCommand) (maildelivery.TestResult, bool, error) {
	var result maildelivery.TestResult
	if cmd.OperationID == uuid.Nil || cmd.ExpectedRevision < 1 || !maildelivery.ValidAddress(cmd.To) {
		return result, false, app.ErrBadRequest
	}
	raw, _ := json.Marshal(cmd)
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	tx, err := r.testBegin(ctx)
	if err != nil {
		return result, false, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, tenant.String()+":smtp-test:"+cmd.OperationID.String())
	if err != nil {
		return result, false, err
	}
	var savedActor uuid.UUID
	var savedHash string
	var saved []byte
	var finished bool
	err = tx.QueryRow(ctx, `SELECT actor_id,command_hash,result,finished FROM smtp_test_operations WHERE tenant_id=$1 AND operation_id=$2`, tenant, cmd.OperationID).Scan(&savedActor, &savedHash, &saved, &finished)
	if err == nil {
		if savedActor != actor || savedHash != hash {
			return result, false, app.ErrConflict
		}
		err = json.Unmarshal(saved, &result)
		if err != nil {
			return result, false, err
		}
		// The caller owns the send-session lock, so an unfinished previous claim
		// belongs to a terminated process. Freeze unknown without another send.
		if !finished {
			result.Code = "interrupted_attempt_final"
			if _, err = tx.Exec(ctx, `UPDATE smtp_test_operations SET finished=true,result=jsonb_set(result,'{code}','"interrupted_attempt_final"'::jsonb) WHERE tenant_id=$1 AND operation_id=$2`, tenant, cmd.OperationID); err != nil {
				return result, false, err
			}
		}
		return result, false, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return result, false, err
	}
	var revision int64
	err = tx.QueryRow(ctx, `SELECT revision FROM tenant_smtp_config WHERE tenant_id=$1`, tenant).Scan(&revision)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return result, false, err
	}
	stale := revision != cmd.ExpectedRevision
	result = maildelivery.TestResult{OperationID: cmd.OperationID, TenantID: tenant, ActorID: actor, Revision: cmd.ExpectedRevision, To: cmd.To, Status: "unknown", Code: "interrupted_attempt", AttemptedAt: time.Now().UTC().Truncate(time.Microsecond)}
	if stale {
		result.Status = "failure"
		result.Code = "configuration_changed"
	}
	saved, _ = json.Marshal(result)
	_, err = tx.Exec(ctx, `INSERT INTO smtp_test_operations(tenant_id,operation_id,actor_id,command_hash,result,finished) VALUES($1,$2,$3,$4,$5,$6)`, tenant, cmd.OperationID, actor, hash, saved, stale)
	if err != nil {
		return result, false, err
	}
	err = tx.Commit(ctx)
	return result, err == nil && !stale, err
}
func (r *SMTPRepo) FinishTest(ctx context.Context, tenant, operation uuid.UUID, out maildelivery.Outcome) (maildelivery.TestResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result maildelivery.TestResult
	var raw []byte
	err := r.testQueryRow(ctx, `UPDATE smtp_test_operations SET result=jsonb_set(jsonb_set(result,'{status}',to_jsonb($3::text)),'{code}',to_jsonb($4::text)),finished=true WHERE tenant_id=$1 AND operation_id=$2 AND NOT finished RETURNING result`, tenant, operation, out.Status, out.Code).Scan(&raw)
	if err != nil {
		return result, err
	}
	err = json.Unmarshal(raw, &result)
	return result, err
}
