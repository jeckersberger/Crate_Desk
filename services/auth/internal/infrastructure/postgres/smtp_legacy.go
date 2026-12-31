package postgres

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/google/uuid"
)

// MigrateLegacy runs before the HTTP listener. Original values are preserved only
// encrypted; even malformed legacy values are removed from public config storage.
func (r *SMTPRepo) MigrateLegacy(ctx context.Context) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `LOCK TABLE tenant_config IN SHARE ROW EXCLUSIVE MODE`)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT tenant_id,value FROM tenant_config WHERE key='email.smtp' FOR UPDATE`)
	if err != nil {
		return err
	}
	type legacy struct {
		tenant uuid.UUID
		raw    []byte
	}
	all := []legacy{}
	for rows.Next() {
		var l legacy
		if err = rows.Scan(&l.tenant, &l.raw); err != nil {
			rows.Close()
			return err
		}
		all = append(all, l)
	}
	rows.Close()
	if rows.Err() != nil {
		return rows.Err()
	}
	for _, l := range all {
		c := defaultSMTP()
		var values map[string]json.RawMessage
		_ = json.Unmarshal(l.raw, &values)
		read := func(key string) string { var s string; _ = json.Unmarshal(values[key], &s); return s }
		c.Host = read("host")
		c.Username = read("username")
		c.Password = read("password")
		c.SenderName = read("sender_name")
		c.SenderEmail = read("sender_email")
		c.BCCEmail = read("bcc_email")
		if p, err := strconv.Atoi(read("port")); err == nil {
			c.Port = p
		} else {
			_ = json.Unmarshal(values["port"], &c.Port)
		}
		if read("tls_mode") == "implicit" || read("tls_mode") == "" && c.Port == 465 {
			c.TLSMode = "implicit"
		}
		original, err := r.codec.Seal(l.tenant, "smtp-legacy:v1", l.raw)
		if err != nil {
			return err
		}
		secret, err := r.codec.Seal(l.tenant, "smtp-password:v1", []byte(c.Password))
		if err != nil {
			return err
		}
		c.Password = ""
		raw, _ := json.Marshal(c)
		_, err = tx.Exec(ctx, `INSERT INTO tenant_smtp_config(tenant_id,revision,config,password_ciphertext,legacy_ciphertext) VALUES($1,1,$2,$3,$4) ON CONFLICT(tenant_id) DO UPDATE SET legacy_ciphertext=COALESCE(tenant_smtp_config.legacy_ciphertext,EXCLUDED.legacy_ciphertext)`, l.tenant, raw, secret, original)
		if err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM tenant_config WHERE key='email.smtp'`); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
