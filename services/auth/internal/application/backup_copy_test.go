package application

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

type copyWorld struct {
	settings BackupCopySettings
	result   BackupCopyResult
	local    []BackupEntry
	remote   map[string]string
	imported string
	fail     error
	opened   []BackupCopySettings
}

func (w *copyWorld) Load(context.Context) (BackupCopySettings, BackupCopyResult, error) {
	return w.settings, w.result, nil
}
func (w *copyWorld) SaveSettings(_ context.Context, s BackupCopySettings) error {
	w.settings, w.result = s, BackupCopyResult{}
	return nil
}
func (w *copyWorld) SaveResult(_ context.Context, r BackupCopyResult) error { w.result = r; return nil }

func (w *copyWorld) Open(s BackupCopySettings) (BackupTarget, error) {
	w.opened = append(w.opened, s)
	return copyTarget{w}, nil
}
func (*copyWorld) Encrypt(passphrase string, _ int64, source io.Reader) (io.ReadCloser, int64, error) {
	content, err := io.ReadAll(source)
	return io.NopCloser(strings.NewReader(passphrase + string(content))), int64(len(passphrase) + len(content)), err
}
func (*copyWorld) Decrypt(passphrase string, source io.Reader) (io.Reader, error) {
	content, _ := io.ReadAll(source)
	plain, ok := strings.CutPrefix(string(content), passphrase)
	if !ok {
		return nil, CopyWrongPassphrase
	}
	return strings.NewReader(plain), nil
}
func (*copyWorld) Folder() (bool, bool) { return true, false }

type copyTarget struct{ w *copyWorld }

func (t copyTarget) Check(context.Context) error { return t.w.fail }
func (t copyTarget) List(context.Context) ([]BackupTargetFile, error) {
	files := []BackupTargetFile{}
	for name, content := range t.w.remote {
		files = append(files, BackupTargetFile{name, int64(len(content))})
	}
	return files, t.w.fail
}
func (t copyTarget) Write(_ context.Context, name string, size int64, content io.Reader) error {
	data, err := io.ReadAll(content)
	if t.w.fail != nil {
		return t.w.fail
	}
	if int64(len(data)) != size {
		return CopyIncomplete
	}
	t.w.remote[name] = string(data)
	return err
}
func (t copyTarget) Read(_ context.Context, name string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(t.w.remote[name])), t.w.fail
}
func (t copyTarget) Delete(_ context.Context, name string) error {
	delete(t.w.remote, name)
	return nil
}

type copyManager struct{ w *copyWorld }

func (copyManager) Create(context.Context) (BackupEntry, error)   { return BackupEntry{}, nil }
func (m copyManager) List(context.Context) ([]BackupEntry, error) { return m.w.local, nil }
func (copyManager) Delete(context.Context, string) error          { return nil }
func (m copyManager) Open(_ context.Context, name string) (BackupFile, error) {
	return BackupFile{Entry: BackupEntry{Filename: name, Size: 4}, Reader: io.NopCloser(bytes.NewReader([]byte("dump")))}, nil
}
func (m copyManager) Import(_ context.Context, source io.Reader) (BackupEntry, error) {
	content, err := io.ReadAll(source)
	m.w.imported = string(content)
	return BackupEntry{Filename: "cratedesk_import_20261230_120000000.sql.gz"}, err
}

const (
	newestBackup = "cratedesk_auto_20261230_013000000.sql.gz"
	oldBackup    = "cratedesk_auto_20261101_013000000.sql.gz"
)

func newCopier(w *copyWorld) (*BackupCopier, *time.Time) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	copier := NewBackupCopier(copyManager{w}, w, w, zerolog.Nop())
	copier.now = func() time.Time { return now }
	return copier, &now
}

func copyWorldWith(settings BackupCopySettings) *copyWorld {
	return &copyWorld{settings: settings, remote: map[string]string{}, local: []BackupEntry{
		{Filename: "cratedesk_import_20261230_110000000.sql.gz"}, {Filename: newestBackup}, {Filename: oldBackup}}}
}

func TestCopiesOnlyTheNewestBackupOnce(t *testing.T) {
	w := copyWorldWith(BackupCopySettings{Kind: CopyFolder, KeepDays: 30})
	w.remote = map[string]string{oldBackup: "alt", oldBackup + EncryptedSuffix: "alt", "Urlaub 2025.zip": "fremd", "cratedesk_auto_20261215_013000000.sql.gz": "jung"}
	copier, _ := newCopier(w)
	copier.tick(context.Background())
	names := []string{}
	for name := range w.remote {
		names = append(names, name)
	}
	slices.Sort(names)
	if want := []string{"Urlaub 2025.zip", "cratedesk_auto_20261215_013000000.sql.gz", newestBackup}; !slices.Equal(names, want) {
		t.Fatalf("remote files %v", names)
	}
	if w.remote[newestBackup] != "dump" || w.result.LastFile != newestBackup || w.result.LastSuccessAt == nil {
		t.Fatalf("result %+v", w.result)
	}
	opened := len(w.opened)
	copier.tick(context.Background())
	if len(w.opened) != opened {
		t.Fatal("an existing copy was sent again")
	}
}

func TestFailedCopyKeepsOldCopiesAndIsRepeated(t *testing.T) {
	w := copyWorldWith(BackupCopySettings{Kind: CopyWebDAV, KeepDays: 7})
	w.remote[oldBackup], w.fail = "alt", CopyFull
	copier, now := newCopier(w)
	copier.tick(context.Background())
	if w.result.LastError != "FULL" || w.result.LastFailureAt == nil || w.result.LastFile != "" || w.remote[oldBackup] == "" {
		t.Fatalf("result %+v, remote %v", w.result, w.remote)
	}
	w.fail = nil
	copier.tick(context.Background())
	if len(w.opened) != 1 {
		t.Fatal("repeated too early")
	}
	*now = now.Add(copyRetryAfter)
	copier.tick(context.Background())
	if w.result.LastFile != newestBackup || w.remote[oldBackup] != "" {
		t.Fatalf("result %+v", w.result)
	}
	// Von Hand geht es ohne Wartezeit.
	w.result, w.fail = BackupCopyResult{}, CopyLogin
	copier.tick(context.Background())
	w.fail = nil
	copier.Trigger()
	copier.tick(context.Background())
	if w.result.LastFile != newestBackup {
		t.Fatal("trigger did not skip the pause")
	}
}

func TestEncryptedCopyComesBack(t *testing.T) {
	w := copyWorldWith(BackupCopySettings{Kind: CopyFolder, Passphrase: "ein langes Kennwort"})
	copier, _ := newCopier(w)
	ctx := context.Background()
	copier.tick(ctx)
	files, err := copier.Files(ctx)
	if err != nil || len(files) != 1 || files[0].Name != newestBackup+EncryptedSuffix {
		t.Fatalf("files %v, %v", files, err)
	}
	if _, err := copier.Fetch(ctx, files[0].Name); err != nil || w.imported != "dump" {
		t.Fatalf("imported %q, %v", w.imported, err)
	}
	w.settings.Passphrase = "ein anderes Kennwort"
	if _, err := copier.Fetch(ctx, files[0].Name); !errors.Is(err, CopyWrongPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if _, err := copier.Fetch(ctx, "../../etc/passwd"); !errors.Is(err, CopyInvalid) {
		t.Fatalf("foreign file: %v", err)
	}
}

func TestSaveChecksBeforeKeeping(t *testing.T) {
	w := copyWorldWith(BackupCopySettings{Kind: CopyWebDAV, URL: "https://nas/a", Username: "u", Password: "geheim", Passphrase: "ein langes Kennwort"})
	copier, _ := newCopier(w)
	ctx := context.Background()
	text := func(value string) *string { return &value }
	input := BackupCopyInput{Kind: CopyWebDAV, URL: "https://nas/a", Username: "u", KeepDays: 14}
	if err := copier.Save(ctx, input); err != nil || w.settings.Password != "geheim" || w.settings.Passphrase == "" || w.settings.KeepDays != 14 {
		t.Fatalf("kept secrets: %+v, %v", w.settings, err)
	}
	for name, test := range map[string]struct {
		change func(*BackupCopyInput)
		want   error
	}{
		"other address without password": {func(in *BackupCopyInput) { in.URL = "https://fremd/a" }, CopyPasswordNeeded},
		"short passphrase":               {func(in *BackupCopyInput) { in.Passphrase = text("kurz") }, CopyWeakPassphrase},
		"unknown kind":                   {func(in *BackupCopyInput) { in.Kind = "ftp" }, CopyInvalid},
	} {
		changed := input
		test.change(&changed)
		opened := len(w.opened)
		if err := copier.Save(ctx, changed); !errors.Is(err, test.want) || len(w.opened) != opened {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.fail = CopyLogin
	changed := input
	changed.Password = text("neu")
	if err := copier.Save(ctx, changed); !errors.Is(err, CopyLogin) || w.settings.Password != "geheim" {
		t.Fatalf("a failing location was kept: %v", err)
	}
	if err := copier.Save(ctx, BackupCopyInput{}); err != nil || w.settings.Kind != "" {
		t.Fatalf("switch off: %v", err)
	}
}

func TestEveryCopyErrorHasAText(t *testing.T) {
	if CopyCode(CopyCertificateError{}) != CopyCertificateCode || CopyCode(errors.New("x")) != CopyUnknown || CopyCode(errors.Join(CopyFull, errors.New("x"))) != CopyFull {
		t.Fatal("codes are mixed up")
	}
	if CopyError("alt").Message() != CopyUnknown.Message() {
		t.Fatal("unknown code without text")
	}
}
