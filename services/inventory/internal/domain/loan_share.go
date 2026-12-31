package domain

import (
	"slices"

	"github.com/google/uuid"
)

// ShareCategory releases everything in a category; the other kinds are those of
// ShopRef: single devices, types and sets.
const ShareCategory = "category"

const maxLoanShares = 2000

// LoanShare is one rule of what a partner company may see. Exclusions win.
type LoanShare struct {
	Kind     string    `json:"kind"`
	RefID    uuid.UUID `json:"ref_id"`
	Excluded bool      `json:"excluded"`
}

// LoanShares are all rules that apply to one partner.
type LoanShares []LoanShare

func (s LoanShares) Valid() bool {
	return len(s) <= maxLoanShares && !slices.ContainsFunc(s, func(share LoanShare) bool {
		return share.Kind != ShareCategory && !(ShopRef{Kind: share.Kind, ID: share.RefID}).Valid() || share.RefID == uuid.Nil
	})
}

// IDs lists what the rules name directly.
func (s LoanShares) IDs(kind string, excluded bool) []uuid.UUID {
	ids := []uuid.UUID{}
	for _, share := range s {
		if share.Kind == kind && share.Excluded == excluded {
			ids = append(ids, share.RefID)
		}
	}
	return ids
}
