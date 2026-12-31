package application

import (
	"context"
	"io"
	"time"
)

// BackupEntry is the public description of one complete database-cluster backup.
type BackupEntry struct {
	Filename  string    `json:"filename"`
	Size      int64     `json:"size"`
	SizeHuman string    `json:"size_human"`
	CreatedAt time.Time `json:"created_at"`
	Type      string    `json:"type"`
	Status    string    `json:"status"`
}

// BackupFile is a validated backup opened for download.
type BackupFile struct {
	Entry  BackupEntry
	Reader io.ReadCloser
}

// BackupManager owns durable full-cluster backup files.
type BackupManager interface {
	Create(context.Context) (BackupEntry, error)
	List(context.Context) ([]BackupEntry, error)
	Open(context.Context, string) (BackupFile, error)
	Delete(context.Context, string) error
	Import(context.Context, io.Reader) (BackupEntry, error)
}
