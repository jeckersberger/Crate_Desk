package systembackup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

// automaticStateFile does not match backupName and is therefore never listed,
// downloaded, deleted or expired like a backup.
const automaticStateFile = "automatic-backup-state.json"

// CreateAutomatic creates a scheduled backup. It only expires older automatic
// backups; manual and imported files are never removed by the schedule.
func (m *Manager) CreateAutomatic(ctx context.Context) (application.BackupEntry, error) {
	return m.create(ctx, automaticPrefix)
}

// LoadAutomaticState reads the result of the last scheduled run.
func (m *Manager) LoadAutomaticState() (application.AutomaticBackupState, error) {
	var state application.AutomaticBackupState
	content, err := os.ReadFile(filepath.Join(m.config.Directory, automaticStateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, fmt.Errorf("read automatic backup state: %w", err)
	}
	if err := json.Unmarshal(content, &state); err != nil {
		return application.AutomaticBackupState{}, fmt.Errorf("parse automatic backup state: %w", err)
	}
	return state, nil
}

// SaveAutomaticState replaces the stored result atomically.
func (m *Manager) SaveAutomaticState(state application.AutomaticBackupState) error {
	content, err := json.Marshal(state)
	if err != nil {
		return err
	}
	target := filepath.Join(m.config.Directory, automaticStateFile)
	if err := os.WriteFile(target+".partial", content, 0o600); err != nil {
		return fmt.Errorf("write automatic backup state: %w", err)
	}
	if err := os.Rename(target+".partial", target); err != nil {
		return fmt.Errorf("publish automatic backup state: %w", err)
	}
	return nil
}
