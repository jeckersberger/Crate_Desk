package domain

import "github.com/google/uuid"

// OverdueReturn ist Material eines Projekts, das zurück sein sollte.
type OverdueReturn struct {
	ProjectID   uuid.UUID `json:"project_id"`
	ProjectName string    `json:"project_name"`
	Quantity    int64     `json:"quantity"`
}
