package application

import (
	"context"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	CopyFolder = "folder"
	CopyWebDAV = "webdav"

	copyTick       = time.Minute
	copyRetryAfter = time.Hour
	// Eine große Sicherung braucht über einen gewöhnlichen DSL-Anschluss Stunden.
	copyRunLimit   = 12 * time.Hour
	copyCheckLimit = 30 * time.Second

	minPassphrase = 12
	maxKeepDays   = 3650
	// EncryptedSuffix kennzeichnet verschlüsselte Kopien.
	EncryptedSuffix = ".enc"
)

// Automatische und manuelle Sicherungen; importierte Dateien werden nicht erneut kopiert.
var copyName = regexp.MustCompile(`^cratedesk_(?:auto_)?(\d{8}_\d{6})\d{3}\.sql\.gz(?:\.enc)?$`)

// BackupCopySettings beschreibt den zweiten Speicherort; ein leeres Kind schaltet ihn ab.
type BackupCopySettings struct {
	Kind        string
	URL         string
	Username    string
	Password    string
	Fingerprint string // SHA-256 eines Zertifikats, dem ausdrücklich vertraut wird
	Passphrase  string // leer: Kopien bleiben unverschlüsselt
	KeepDays    int    // 0: alle Kopien behalten
}

// BackupCopyResult übersteht einen Neustart des Dienstes. LastError ist ein Code.
type BackupCopyResult struct {
	LastSuccessAt *time.Time
	LastFile      string
	LastFailureAt *time.Time
	LastError     string
}

type BackupCopyRepository interface {
	Load(context.Context) (BackupCopySettings, BackupCopyResult, error)
	// SaveSettings beginnt mit einem leeren Ergebnis; ein leeres Kind löscht die Einstellung.
	SaveSettings(context.Context, BackupCopySettings) error
	SaveResult(context.Context, BackupCopyResult) error
}

type BackupTargetFile struct {
	Name string `json:"filename"`
	Size int64  `json:"size"`
}

// BackupTarget ist ein geöffneter Speicherort.
type BackupTarget interface {
	// Check legt den Ordner bei Bedarf an und probiert Schreiben, Lesen und Löschen.
	Check(context.Context) error
	List(context.Context) ([]BackupTargetFile, error)
	Write(ctx context.Context, name string, size int64, content io.Reader) error
	Read(ctx context.Context, name string) (io.ReadCloser, error)
	Delete(ctx context.Context, name string) error
}

// BackupVault öffnet Speicherorte und verschlüsselt Kopien.
type BackupVault interface {
	Open(BackupCopySettings) (BackupTarget, error)
	Encrypt(passphrase string, size int64, source io.Reader) (content io.ReadCloser, encryptedSize int64, err error)
	Decrypt(passphrase string, source io.Reader) (io.Reader, error)
	// Folder meldet, ob ein Ordner eingebunden ist und ob er auf demselben Laufwerk liegt.
	Folder() (available, sameDrive bool)
}

// BackupCopier hält am zweiten Speicherort stets die neueste Sicherung bereit.
type BackupCopier struct {
	local  BackupManager
	repo   BackupCopyRepository
	vault  BackupVault
	logger zerolog.Logger
	now    func() time.Time

	work sync.Mutex // Kopieren und Ändern der Einstellungen schließen sich aus

	mu      sync.Mutex
	running bool
	next    time.Time
	stop    context.CancelFunc
}

func NewBackupCopier(local BackupManager, repo BackupCopyRepository, vault BackupVault, logger zerolog.Logger) *BackupCopier {
	return &BackupCopier{local: local, repo: repo, vault: vault, logger: logger.With().Str("service", "backup-copy").Logger(), now: time.Now}
}

type BackupCopyStatus struct {
	Settings        BackupCopySettings
	Result          BackupCopyResult
	Running         bool
	FolderAvailable bool
	SameDrive       bool
}

func (c *BackupCopier) Status(ctx context.Context) (BackupCopyStatus, error) {
	settings, result, err := c.repo.Load(ctx)
	if err != nil {
		return BackupCopyStatus{}, err
	}
	status := BackupCopyStatus{Settings: settings, Result: result}
	status.FolderAvailable, status.SameDrive = c.vault.Folder()
	c.mu.Lock()
	defer c.mu.Unlock()
	status.Running = c.running
	return status, nil
}

// BackupCopyInput sind die Angaben aus der Oberfläche. nil lässt ein Kennwort unverändert.
type BackupCopyInput struct {
	Kind        string  `json:"kind"`
	URL         string  `json:"url"`
	Username    string  `json:"username"`
	Password    *string `json:"password"`
	Fingerprint string  `json:"fingerprint"`
	Passphrase  *string `json:"passphrase"`
	KeepDays    int     `json:"keep_days"`
}

// Save prüft den Speicherort wirklich, bevor er übernommen wird, und kopiert danach sofort.
func (c *BackupCopier) Save(ctx context.Context, input BackupCopyInput) error {
	old, _, err := c.repo.Load(ctx)
	if err != nil {
		return err
	}
	settings, err := input.settings(old)
	if err != nil {
		return err
	}
	if settings.Kind != "" {
		target, err := c.vault.Open(settings)
		if err != nil {
			return err
		}
		checkCtx, cancel := context.WithTimeout(ctx, copyCheckLimit)
		defer cancel()
		if err := target.Check(checkCtx); err != nil {
			return err
		}
	}
	// Eine laufende Übertragung zum alten Ort ist überholt.
	c.mu.Lock()
	if c.stop != nil {
		c.stop()
	}
	c.mu.Unlock()
	c.work.Lock()
	defer c.work.Unlock()
	if err := c.repo.SaveSettings(ctx, settings); err != nil {
		return err
	}
	c.Trigger()
	return nil
}

func (in BackupCopyInput) settings(old BackupCopySettings) (BackupCopySettings, error) {
	s := BackupCopySettings{Kind: in.Kind, KeepDays: in.KeepDays}
	if in.Kind == "" {
		return BackupCopySettings{}, nil
	}
	if in.Kind != CopyFolder && in.Kind != CopyWebDAV || in.KeepDays < 0 || in.KeepDays > maxKeepDays {
		return s, CopyInvalid
	}
	s.Passphrase = old.Passphrase
	if in.Passphrase != nil {
		s.Passphrase = *in.Passphrase
	}
	if s.Passphrase != "" && len([]rune(s.Passphrase)) < minPassphrase {
		return s, CopyWeakPassphrase
	}
	if in.Kind == CopyFolder {
		return s, nil
	}
	s.URL, s.Username, s.Fingerprint = strings.TrimSpace(in.URL), strings.TrimSpace(in.Username), strings.ToLower(in.Fingerprint)
	switch {
	case in.Password != nil:
		s.Password = *in.Password
	case s.URL == old.URL && s.Username == old.Username && s.Fingerprint == old.Fingerprint:
		s.Password = old.Password
	default:
		// Das gespeicherte Kennwort darf nicht an eine andere Adresse gehen.
		return s, CopyPasswordNeeded
	}
	return s, nil
}

// Trigger kopiert beim nächsten Takt, auch wenn nach einem Fehler noch gewartet würde.
func (c *BackupCopier) Trigger() {
	c.mu.Lock()
	c.next = time.Time{}
	c.mu.Unlock()
}

// Run sieht jede Minute nach, ob die neueste Sicherung schon kopiert ist.
func (c *BackupCopier) Run(ctx context.Context) {
	ticker := time.NewTicker(copyTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.tick(ctx)
		}
	}
}

func (c *BackupCopier) tick(ctx context.Context) {
	c.mu.Lock()
	due := !c.now().Before(c.next)
	c.mu.Unlock()
	if !due {
		return
	}
	c.work.Lock()
	defer c.work.Unlock()
	settings, result, err := c.repo.Load(ctx)
	if err != nil {
		c.logger.Error().Err(err).Msg("backup copy settings are unreadable")
		c.postpone()
		return
	}
	if settings.Kind == "" {
		return
	}
	entry, found, err := c.newest(ctx)
	if err != nil || !found || entry.Filename == result.LastFile {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, copyRunLimit)
	defer cancel()
	c.setRunning(true, cancel)
	err = c.copy(runCtx, settings, entry)
	c.setRunning(false, nil)
	if err != nil && runCtx.Err() == context.Canceled {
		return // Dienst endet oder Speicherort wurde geändert
	}
	finished := c.now().UTC()
	if err != nil {
		result.LastFailureAt, result.LastError = &finished, string(CopyCode(err))
		c.logger.Error().Err(err).Str("file", entry.Filename).Msg("backup copy failed")
		c.postpone()
	} else {
		result = BackupCopyResult{LastSuccessAt: &finished, LastFile: entry.Filename, LastFailureAt: result.LastFailureAt, LastError: result.LastError}
		c.logger.Info().Str("file", entry.Filename).Msg("backup copied")
	}
	if err := c.repo.SaveResult(ctx, result); err != nil {
		c.logger.Error().Err(err).Msg("backup copy result not saved")
		c.postpone()
	}
}

func (c *BackupCopier) postpone() {
	c.mu.Lock()
	c.next = c.now().Add(copyRetryAfter)
	c.mu.Unlock()
}

func (c *BackupCopier) setRunning(running bool, stop context.CancelFunc) {
	c.mu.Lock()
	c.running, c.stop = running, stop
	c.mu.Unlock()
}

func (c *BackupCopier) newest(ctx context.Context) (BackupEntry, bool, error) {
	entries, err := c.local.List(ctx)
	if err != nil {
		return BackupEntry{}, false, err
	}
	for _, entry := range entries {
		if copyName.MatchString(entry.Filename) {
			return entry, true, nil
		}
	}
	return BackupEntry{}, false, nil
}

func (c *BackupCopier) copy(ctx context.Context, settings BackupCopySettings, entry BackupEntry) error {
	target, err := c.vault.Open(settings)
	if err != nil {
		return err
	}
	file, err := c.local.Open(ctx, entry.Filename)
	if err != nil {
		return err
	}
	defer file.Reader.Close()
	name, size, content := entry.Filename, file.Entry.Size, file.Reader
	if settings.Passphrase != "" {
		content, size, err = c.vault.Encrypt(settings.Passphrase, size, file.Reader)
		if err != nil {
			return err
		}
		defer content.Close()
		name += EncryptedSuffix
	}
	if err := target.Write(ctx, name, size, content); err != nil {
		return err
	}
	// Erst wenn die neue Kopie sicher liegt, dürfen alte weichen.
	if err := c.expire(ctx, target, settings.KeepDays, name); err != nil {
		c.logger.Warn().Err(err).Msg("old backup copies were not removed")
	}
	return nil
}

func (c *BackupCopier) expire(ctx context.Context, target BackupTarget, keepDays int, latest string) error {
	if keepDays == 0 {
		return nil
	}
	files, err := target.List(ctx)
	if err != nil {
		return err
	}
	cutoff := c.now().UTC().AddDate(0, 0, -keepDays)
	for _, file := range files {
		match := copyName.FindStringSubmatch(file.Name)
		if match == nil || file.Name == latest {
			continue
		}
		created, err := time.Parse("20060102_150405", match[1])
		if err != nil || !created.Before(cutoff) {
			continue
		}
		if err := target.Delete(ctx, file.Name); err != nil {
			return err
		}
	}
	return nil
}

// Files listet die Kopien am zweiten Speicherort, die neueste zuerst.
func (c *BackupCopier) Files(ctx context.Context) ([]BackupTargetFile, error) {
	target, _, err := c.open(ctx)
	if err != nil {
		return nil, err
	}
	files, err := target.List(ctx)
	if err != nil {
		return nil, err
	}
	files = slices.DeleteFunc(files, func(file BackupTargetFile) bool { return !copyName.MatchString(file.Name) })
	slices.SortFunc(files, func(a, b BackupTargetFile) int {
		return strings.Compare(copyName.FindStringSubmatch(b.Name)[1], copyName.FindStringSubmatch(a.Name)[1])
	})
	return files, nil
}

// Fetch holt eine Kopie zurück und legt sie geprüft zu den Sicherungen auf dem Server.
func (c *BackupCopier) Fetch(ctx context.Context, name string) (BackupEntry, error) {
	if !copyName.MatchString(name) {
		return BackupEntry{}, CopyInvalid
	}
	target, settings, err := c.open(ctx)
	if err != nil {
		return BackupEntry{}, err
	}
	source, err := target.Read(ctx, name)
	if err != nil {
		return BackupEntry{}, err
	}
	defer source.Close()
	content := io.Reader(source)
	if strings.HasSuffix(name, EncryptedSuffix) {
		if settings.Passphrase == "" {
			return BackupEntry{}, CopyWrongPassphrase
		}
		if content, err = c.vault.Decrypt(settings.Passphrase, source); err != nil {
			return BackupEntry{}, err
		}
	}
	return c.local.Import(ctx, content)
}

func (c *BackupCopier) open(ctx context.Context) (BackupTarget, BackupCopySettings, error) {
	settings, _, err := c.repo.Load(ctx)
	if err != nil {
		return nil, settings, err
	}
	if settings.Kind == "" {
		return nil, settings, CopyInvalid
	}
	target, err := c.vault.Open(settings)
	return target, settings, err
}
