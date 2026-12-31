package systembackup

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

const (
	// Uploads begrenzt schon der Router; zurückgeholte Kopien dürfen größer sein.
	maxImportSize = int64(256 << 30)
	minBackupSize = int64(1024)

	manualPrefix    = "cratedesk_"
	automaticPrefix = "cratedesk_auto_"
	importPrefix    = "cratedesk_import_"
)

var (
	ErrInvalidFilename = errors.New("invalid backup filename")
	ErrInvalidBackup   = errors.New("invalid PostgreSQL cluster backup")
	backupName         = regexp.MustCompile(`^cratedesk_(?:import_|auto_)?\d{8}_\d{9}\.sql\.gz$`)
)

type Config struct {
	Directory     string
	Host          string
	Port          string
	User          string
	Password      string
	RetentionDays int
}

type Manager struct {
	config Config
	mu     sync.Mutex
	now    func() time.Time
}

func New(config Config) (*Manager, error) {
	if config.Directory == "" || config.Host == "" || config.Port == "" || config.User == "" {
		return nil, errors.New("backup configuration is incomplete")
	}
	if config.RetentionDays <= 0 {
		config.RetentionDays = 7
	}
	if err := os.MkdirAll(config.Directory, 0o700); err != nil {
		return nil, fmt.Errorf("create backup directory: %w", err)
	}
	return &Manager{config: config, now: time.Now}, nil
}

func (m *Manager) Create(ctx context.Context) (application.BackupEntry, error) {
	return m.create(ctx, manualPrefix)
}

func (m *Manager) create(ctx context.Context, prefix string) (application.BackupEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name := prefix + backupTimestamp(m.now()) + ".sql.gz"
	finalPath := filepath.Join(m.config.Directory, name)
	temporaryPath := finalPath + ".partial"
	file, err := os.OpenFile(temporaryPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return application.BackupEntry{}, fmt.Errorf("create backup file: %w", err)
	}
	keep := false
	defer func() {
		_ = file.Close()
		if !keep {
			_ = os.Remove(temporaryPath)
		}
	}()

	zipper := gzip.NewWriter(file)
	command := exec.CommandContext(ctx, "pg_dumpall", "--host", m.config.Host, "--port", m.config.Port, "--username", m.config.User, "--clean", "--if-exists")
	command.Env = append(os.Environ(), "PGPASSWORD="+m.config.Password)
	command.Stdout = zipper
	var stderr strings.Builder
	command.Stderr = &limitedWriter{writer: &stderr, remaining: 32 << 10}
	if err := command.Run(); err != nil {
		_ = zipper.Close()
		return application.BackupEntry{}, fmt.Errorf("pg_dumpall failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := zipper.Close(); err != nil {
		return application.BackupEntry{}, fmt.Errorf("finish compressed backup: %w", err)
	}
	if err := file.Sync(); err != nil {
		return application.BackupEntry{}, fmt.Errorf("sync backup: %w", err)
	}
	if err := file.Close(); err != nil {
		return application.BackupEntry{}, fmt.Errorf("close backup: %w", err)
	}
	info, err := os.Stat(temporaryPath)
	if err != nil || info.Size() < minBackupSize {
		return application.BackupEntry{}, ErrInvalidBackup
	}
	if err := validateArchive(temporaryPath); err != nil {
		return application.BackupEntry{}, err
	}
	if err := os.Rename(temporaryPath, finalPath); err != nil {
		return application.BackupEntry{}, fmt.Errorf("publish backup: %w", err)
	}
	keep = true
	m.removeExpiredLocked(prefix)
	return entry(name, info.Size(), info.ModTime(), kindOf(name)), nil
}

func (m *Manager) List(context.Context) ([]application.BackupEntry, error) {
	items, err := os.ReadDir(m.config.Directory)
	if err != nil {
		return nil, fmt.Errorf("list backups: %w", err)
	}
	result := make([]application.BackupEntry, 0, len(items))
	for _, item := range items {
		if item.Type().IsRegular() && backupName.MatchString(item.Name()) {
			info, err := item.Info()
			if err != nil {
				return nil, fmt.Errorf("read backup metadata: %w", err)
			}
			result = append(result, entry(item.Name(), info.Size(), info.ModTime(), kindOf(item.Name())))
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].CreatedAt.After(result[j].CreatedAt) })
	return result, nil
}

func (m *Manager) Open(_ context.Context, name string) (application.BackupFile, error) {
	path, err := m.path(name)
	if err != nil {
		return application.BackupFile{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return application.BackupFile{}, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return application.BackupFile{}, os.ErrNotExist
	}
	return application.BackupFile{Entry: entry(name, info.Size(), info.ModTime(), kindOf(name)), Reader: file}, nil
}

func (m *Manager) Delete(_ context.Context, name string) error {
	path, err := m.path(name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

func (m *Manager) Import(_ context.Context, source io.Reader) (application.BackupEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	name := importPrefix + backupTimestamp(m.now()) + ".sql.gz"
	finalPath := filepath.Join(m.config.Directory, name)
	temporaryPath := finalPath + ".partial"
	file, err := os.OpenFile(temporaryPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return application.BackupEntry{}, fmt.Errorf("create imported backup: %w", err)
	}
	keep := false
	defer func() {
		_ = file.Close()
		if !keep {
			_ = os.Remove(temporaryPath)
		}
	}()
	written, err := io.Copy(file, io.LimitReader(source, maxImportSize+1))
	if err != nil {
		return application.BackupEntry{}, fmt.Errorf("store imported backup: %w", err)
	}
	if written > maxImportSize || written < minBackupSize {
		return application.BackupEntry{}, ErrInvalidBackup
	}
	if err := file.Sync(); err != nil {
		return application.BackupEntry{}, err
	}
	if err := file.Close(); err != nil {
		return application.BackupEntry{}, err
	}
	if err := validateArchive(temporaryPath); err != nil {
		return application.BackupEntry{}, err
	}
	if err := os.Rename(temporaryPath, finalPath); err != nil {
		return application.BackupEntry{}, err
	}
	keep = true
	info, err := os.Stat(finalPath)
	if err != nil {
		return application.BackupEntry{}, err
	}
	return entry(name, info.Size(), info.ModTime(), "Importiert"), nil
}

func (m *Manager) path(name string) (string, error) {
	if !backupName.MatchString(name) || filepath.Base(name) != name {
		return "", ErrInvalidFilename
	}
	return filepath.Join(m.config.Directory, name), nil
}

func kindOf(name string) string {
	switch {
	case strings.HasPrefix(name, importPrefix):
		return "Importiert"
	case strings.HasPrefix(name, automaticPrefix):
		return "Automatisch"
	default:
		return "Manuell"
	}
}

// removeExpiredLocked deletes old files whose name starts with prefix. A manual
// backup (shortest prefix) keeps cleaning up all kinds as before.
func (m *Manager) removeExpiredLocked(prefix string) {
	cutoff := m.now().AddDate(0, 0, -m.config.RetentionDays)
	items, err := os.ReadDir(m.config.Directory)
	if err != nil {
		return
	}
	for _, item := range items {
		if info, err := item.Info(); err == nil && item.Type().IsRegular() && backupName.MatchString(item.Name()) &&
			strings.HasPrefix(item.Name(), prefix) && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(m.config.Directory, item.Name()))
		}
	}
}

func validateArchive(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return ErrInvalidBackup
	}
	defer reader.Close()
	probe, err := io.ReadAll(io.LimitReader(reader, 64<<10))
	if err != nil || !strings.Contains(string(probe), "PostgreSQL database cluster dump") {
		return ErrInvalidBackup
	}
	return nil
}

func entry(name string, size int64, created time.Time, kind string) application.BackupEntry {
	return application.BackupEntry{Filename: name, Size: size, SizeHuman: humanSize(size), CreatedAt: created.UTC(), Type: kind, Status: "Erfolgreich"}
}

func humanSize(size int64) string {
	const unit = int64(1024)
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	value, suffix := float64(size)/float64(unit), "KiB"
	if size >= unit*unit {
		value, suffix = float64(size)/float64(unit*unit), "MiB"
	}
	if size >= unit*unit*unit {
		value, suffix = float64(size)/float64(unit*unit*unit), "GiB"
	}
	return fmt.Sprintf("%.1f %s", value, suffix)
}

func backupTimestamp(value time.Time) string {
	utc := value.UTC()
	return fmt.Sprintf("%s%03d", utc.Format("20060102_150405"), utc.Nanosecond()/int(time.Millisecond))
}

type limitedWriter struct {
	writer    io.Writer
	remaining int64
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	length := len(p)
	if w.remaining > 0 {
		part := p
		if int64(len(part)) > w.remaining {
			part = part[:w.remaining]
		}
		_, _ = w.writer.Write(part)
		w.remaining -= int64(len(part))
	}
	return length, nil
}
