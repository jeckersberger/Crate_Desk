package application

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

const (
	maxLoanSearch = 100
	maxLoanPage   = 50
)

// LoanStore keeps devices of partner companies and knows what is lent to them.
type LoanStore interface {
	SharedRefs(ctx context.Context, tenant uuid.UUID, shares domain.LoanShares, search string, limit, offset int) ([]domain.ShopRef, int64, error)
	Lent(ctx context.Context, tenant, project uuid.UUID) ([]domain.LentDevice, error)
	Sync(ctx context.Context, loan domain.LoanSync) ([]domain.LoanedDevice, error)
}

// LoanService answers the federation-service, which talks to the partner
// companies and owns the rules about what each of them may see.
type LoanService struct {
	LoanStore
	shared  func(domain.LoanShares) ShopStore
	pricing *PricingService
}

func NewLoanService(store LoanStore, shared func(domain.LoanShares) ShopStore, pricing *PricingService) *LoanService {
	return &LoanService{LoanStore: store, shared: shared, pricing: pricing}
}

// LoanOfferRequest asks for released items: with Lines for exactly these, which
// share the stock, otherwise for a page of all items that match the search.
type LoanOfferRequest struct {
	TenantID  uuid.UUID         `json:"tenant_id"`
	Shares    domain.LoanShares `json:"shares"`
	StartDate string            `json:"start_date"`
	EndDate   string            `json:"end_date"`
	Search    string            `json:"search"`
	Quantity  int               `json:"quantity"`
	Page      int               `json:"page"`
	PerPage   int               `json:"per_page"`
	Lines     []ShopLineRequest `json:"lines"`
}

type LoanOffer struct {
	ShopQuote
	Total int64 `json:"total"`
}

// Offer prices and checks released items. Nothing is reserved.
func (s *LoanService) Offer(ctx context.Context, req LoanOfferRequest) (*LoanOffer, error) {
	if req.TenantID == uuid.Nil || !req.Shares.Valid() || utf8.RuneCountInString(req.Search) > maxLoanSearch || strings.ContainsRune(req.Search, 0) || !utf8.ValidString(req.Search) {
		return nil, apperrors.ErrBadRequest
	}
	quote := ShopQuoteRequest{TenantID: req.TenantID, StartDate: req.StartDate, EndDate: req.EndDate, Lines: req.Lines, Accepted: true}
	total := int64(len(req.Lines))
	if len(req.Lines) == 0 {
		if req.Page < 1 || req.Page > 1000 || req.PerPage < 1 || req.PerPage > maxLoanPage {
			return nil, apperrors.ErrBadRequest
		}
		refs, count, err := s.SharedRefs(ctx, req.TenantID, req.Shares, req.Search, req.PerPage, (req.Page-1)*req.PerPage)
		if err != nil {
			return nil, err
		}
		if len(refs) == 0 {
			return &LoanOffer{ShopQuote: ShopQuote{Lines: []ShopQuotedLine{}}, Total: count}, nil
		}
		for _, ref := range refs {
			quote.Lines = append(quote.Lines, ShopLineRequest{ShopRef: ref, Quantity: req.Quantity})
		}
		quote.Separate, total = true, count
	}
	result, err := NewShopService(s.shared(req.Shares), s.pricing).Quote(ctx, quote)
	if err != nil {
		return nil, err
	}
	return &LoanOffer{ShopQuote: *result, Total: total}, nil
}
