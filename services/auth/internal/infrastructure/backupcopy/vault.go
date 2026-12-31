// Package backupcopy legt Sicherungen an einem zweiten Speicherort ab: in einem
// eingebundenen Ordner oder über WebDAV, auf Wunsch verschlüsselt.
package backupcopy

import (
	"io"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// Vault öffnet Speicherorte. FolderPath ist leer, wenn kein Ordner eingebunden wurde.
type Vault struct {
	FolderPath string
	LocalPath  string
}

func (v Vault) Open(settings application.BackupCopySettings) (application.BackupTarget, error) {
	switch settings.Kind {
	case application.CopyFolder:
		if v.FolderPath == "" {
			return nil, application.CopyNotMounted
		}
		return folder{v.FolderPath}, nil
	case application.CopyWebDAV:
		return newWebDAV(settings)
	}
	return nil, application.CopyInvalid
}

func (v Vault) Folder() (available, sameDrive bool) {
	return v.FolderPath != "", v.FolderPath != "" && sameDevice(v.FolderPath, v.LocalPath)
}

func (Vault) Encrypt(passphrase string, size int64, source io.Reader) (io.ReadCloser, int64, error) {
	return encrypt(passphrase, size, source)
}

func (Vault) Decrypt(passphrase string, source io.Reader) (io.Reader, error) {
	return decrypt(passphrase, source)
}
