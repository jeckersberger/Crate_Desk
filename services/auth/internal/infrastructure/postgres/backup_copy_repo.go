package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/maildelivery"
	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

const backupCopyPurpose = "backup-copy:v1"

// Der zweite Speicherort gehört zur Installation und nicht zu einer Firma.
var installationScope = uuid.NewSHA1(uuid.NameSpaceURL, []byte("cratedesk:installation"))

// BackupCopyRepo implements application.BackupCopyRepository using PostgreSQL.
type BackupCopyRepo struct {
	pool  *pgxpool.Pool
	codec *maildelivery.Codec
}

func NewBackupCopyRepo(pool *pgxpool.Pool, codec *maildelivery.Codec) *BackupCopyRepo {
	return &BackupCopyRepo{pool, codec}
}

type backupCopySecret struct {
	Password   string `json:"password"`
	Passphrase string `json:"passphrase"`
}

func (r *BackupCopyRepo) Load(ctx context.Context) (application.BackupCopySettings, application.BackupCopyResult, error) {
	var settings application.BackupCopySettings
	var result application.BackupCopyResult
	var sealed []byte
	err := r.pool.QueryRow(ctx, `SELECT kind, url, username, fingerprint, keep_days, secret, last_success_at, last_file, last_failure_at, last_error FROM backup_copy`).
		Scan(&settings.Kind, &settings.URL, &settings.Username, &settings.Fingerprint, &settings.KeepDays, &sealed,
			&result.LastSuccessAt, &result.LastFile, &result.LastFailureAt, &result.LastError)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.BackupCopySettings{}, application.BackupCopyResult{}, nil
	}
	if err != nil {
		return settings, result, fmt.Errorf("load backup copy: %w", err)
	}
	var secret backupCopySecret
	plain, err := r.codec.Open(installationScope, backupCopyPurpose, sealed)
	if err == nil {
		err = json.Unmarshal(plain, &secret)
	}
	if err != nil {
		// Nach einer Wiederherstellung mit neuem Schlüssel sind die Kennwörter unlesbar. Der
		// Speicherort bleibt sichtbar und meldet eine abgelehnte Anmeldung, bis er neu eingerichtet wird.
		return settings, result, nil
	}
	settings.Password, settings.Passphrase = secret.Password, secret.Passphrase
	return settings, result, nil
}

func (r *BackupCopyRepo) SaveSettings(ctx context.Context, s application.BackupCopySettings) error {
	if s.Kind == "" {
		_, err := r.pool.Exec(ctx, `DELETE FROM backup_copy`)
		return err
	}
	plain, err := json.Marshal(backupCopySecret{s.Password, s.Passphrase})
	if err != nil {
		return err
	}
	sealed, err := r.codec.Seal(installationScope, backupCopyPurpose, plain)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO backup_copy (kind, url, username, fingerprint, keep_days, secret) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (id) DO UPDATE SET kind = EXCLUDED.kind, url = EXCLUDED.url, username = EXCLUDED.username,
			fingerprint = EXCLUDED.fingerprint, keep_days = EXCLUDED.keep_days, secret = EXCLUDED.secret,
			last_success_at = NULL, last_file = '', last_failure_at = NULL, last_error = '', updated_at = NOW()`,
		s.Kind, s.URL, s.Username, s.Fingerprint, s.KeepDays, sealed)
	return err
}

func (r *BackupCopyRepo) SaveResult(ctx context.Context, result application.BackupCopyResult) error {
	_, err := r.pool.Exec(ctx, `UPDATE backup_copy SET last_success_at = $1, last_file = $2, last_failure_at = $3, last_error = $4`,
		result.LastSuccessAt, result.LastFile, result.LastFailureAt, result.LastError)
	return err
}
