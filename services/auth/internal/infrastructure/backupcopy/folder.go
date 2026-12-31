package backupcopy

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// marker entsteht beim Einrichten. Fehlt er später, ist das NAS nicht eingebunden und der
// leere Ordner darunter läge auf dem Server selbst.
const marker = ".cratedesk-sicherungen"

type folder struct{ path string }

func (f folder) Check(ctx context.Context) error {
	if info, err := os.Stat(f.path); err != nil || !info.IsDir() {
		return application.CopyNotMounted
	}
	if err := os.WriteFile(filepath.Join(f.path, marker), []byte("CrateDesk backup folder, do not delete\n"), 0o600); err != nil {
		return folderError(err)
	}
	return nil
}

func (f folder) mounted() error {
	if _, err := os.Stat(filepath.Join(f.path, marker)); err != nil {
		return application.CopyNotMounted
	}
	return nil
}

func (f folder) List(context.Context) ([]application.BackupTargetFile, error) {
	if err := f.mounted(); err != nil {
		return nil, err
	}
	items, err := os.ReadDir(f.path)
	if err != nil {
		return nil, folderError(err)
	}
	files := []application.BackupTargetFile{}
	for _, item := range items {
		if info, err := item.Info(); err == nil && info.Mode().IsRegular() {
			files = append(files, application.BackupTargetFile{Name: item.Name(), Size: info.Size()})
		}
	}
	return files, nil
}

func (f folder) Write(ctx context.Context, name string, size int64, content io.Reader) error {
	if err := f.mounted(); err != nil {
		return err
	}
	final := filepath.Join(f.path, filepath.Base(name))
	partial := final + ".partial"
	file, err := os.OpenFile(partial, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return folderError(err)
	}
	written, err := io.Copy(file, contextReader{ctx, content})
	err = errors.Join(err, file.Sync(), file.Close())
	if err == nil && written != size {
		err = application.CopyIncomplete
	}
	if err == nil {
		err = os.Rename(partial, final)
	}
	if err != nil {
		_ = os.Remove(partial)
		return folderError(err)
	}
	return nil
}

func (f folder) Read(_ context.Context, name string) (io.ReadCloser, error) {
	if err := f.mounted(); err != nil {
		return nil, err
	}
	file, err := os.Open(filepath.Join(f.path, filepath.Base(name)))
	if err != nil {
		return nil, folderError(err)
	}
	return file, nil
}

func (f folder) Delete(_ context.Context, name string) error {
	return folderError(os.Remove(filepath.Join(f.path, filepath.Base(name))))
}

func folderError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return errors.Join(application.CopyMissing, err)
	case errors.Is(err, fs.ErrPermission), readOnly(err):
		return errors.Join(application.CopyNotWritable, err)
	case diskFull(err):
		return errors.Join(application.CopyFull, err)
	}
	return err
}

// contextReader bricht eine lange Kopie ab, sobald der Dienst endet.
type contextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}
