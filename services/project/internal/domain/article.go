package domain

import "github.com/google/uuid"

// Kinds of an ArticleRef.
const (
	ArticleDevice = "device"
	ArticleType   = "type"
	ArticleSet    = "set"
)

// ArticleRef names what a quote position rents: one device, any items of an
// equipment type, or a set.
type ArticleRef struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
}

func (a ArticleRef) Valid() bool {
	return a.ID != uuid.Nil && (a.Kind == ArticleDevice || a.Kind == ArticleType || a.Kind == ArticleSet)
}

type ArticleLine struct {
	ArticleRef
	Quantity int `json:"quantity"`
}

// ArticleAnswer is the concrete stock proposed for an article. Nothing is
// reserved by it.
type ArticleAnswer struct {
	ArticleRef
	Found       bool                `json:"found"`
	Allocations []ArticleAllocation `json:"allocations"`
	Missing     []ArticleMissing    `json:"missing"`
}

type ArticleAllocation struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	Quantity    int       `json:"quantity"`
}

type ArticleMissing struct {
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Quantity int    `json:"quantity"`
}
