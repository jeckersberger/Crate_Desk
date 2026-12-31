package peers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/peer"
	"github.com/jeckersberger/EquipFlow/pkg/common/servicekey"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ShopCatalog implements domain.ShopCatalog and domain.ShopMailer with the
// shared credential: the public has no login the other services could check.
type ShopCatalog struct {
	auth, inventory, document, notification *peer.Client
	transport                               *peer.Client
	credential, documentURL                 string
	images                                  *http.Client
}

// ShopURLs are the addresses of the other services.
type ShopURLs struct{ Auth, Inventory, Document, Notification, Transport string }

func ShopURLsFromEnv() ShopURLs {
	env := func(name, fallback string) string {
		if value := os.Getenv(name); value != "" {
			return value
		}
		return fallback
	}
	return ShopURLs{Auth: env("AUTH_BASE_URL", "http://cratedesk-auth:8001"), Inventory: env("INVENTORY_BASE_URL", "http://cratedesk-inventory:8002"),
		Document: env("DOCUMENT_BASE_URL", "http://cratedesk-document:8007"), Notification: env("NOTIFICATION_BASE_URL", "http://cratedesk-notification:8015"),
		Transport: env("TRANSPORT_BASE_URL", "http://cratedesk-transport:8011")}
}

func NewShopCatalog(urls ShopURLs, credential string) *ShopCatalog {
	return &ShopCatalog{
		auth:         peer.New(urls.Auth, "Der Webshop").WithCredential(credential),
		inventory:    peer.New(urls.Inventory, "Der Webshop").WithCredential(credential),
		document:     peer.New(urls.Document, "Der Webshop").WithCredential(credential),
		notification: peer.New(urls.Notification, "Der Nachrichtendienst").WithCredential(credential).WithTimeout(45 * time.Second),
		transport:    peer.New(urls.Transport, "Die Routenplanung").WithCredential(credential),
		credential:   credential, documentURL: strings.TrimRight(urls.Document, "/"),
		images: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

func (c *ShopCatalog) Company(ctx context.Context) (*domain.ShopCompany, error) {
	var company domain.ShopCompany
	if _, err := c.auth.Get(ctx, "/internal/v1/shop/company", "", &company); err != nil {
		return nil, err
	}
	if company.TenantID == uuid.Nil {
		return nil, apperrors.ErrNotFound
	}
	return &company, nil
}

func (c *ShopCatalog) Categories(ctx context.Context, tenant uuid.UUID) ([]domain.ShopCategory, error) {
	categories := []domain.ShopCategory{}
	_, err := c.inventory.Get(ctx, "/internal/v1/shop/categories?tenant_id="+tenant.String(), "", &categories)
	return categories, err
}

func (c *ShopCatalog) Items(ctx context.Context, tenant uuid.UUID, q domain.ShopQuery) ([]domain.ShopItem, int64, error) {
	query := url.Values{"tenant_id": {tenant.String()}, "page": {strconv.Itoa(q.Page)}, "per_page": {strconv.Itoa(q.PerPage)}, "search": {q.Search}, "kind": {q.Kind}}
	if q.Category != nil {
		query.Set("category_id", q.Category.String())
	}
	items := []domain.ShopItem{}
	total, err := c.inventory.Get(ctx, "/internal/v1/shop/items?"+query.Encode(), "", &items)
	return items, total, err
}

func (c *ShopCatalog) Detail(ctx context.Context, tenant uuid.UUID, ref domain.ShopRef) (*domain.ShopDetail, error) {
	var detail domain.ShopDetail
	_, err := c.inventory.Get(ctx, "/internal/v1/shop/items/"+url.PathEscape(ref.Kind)+"/"+ref.ID.String()+"?tenant_id="+tenant.String(), "", &detail)
	if err != nil {
		return nil, err
	}
	return &detail, nil
}

func (c *ShopCatalog) Quote(ctx context.Context, tenant uuid.UUID, q domain.ShopQuoteQuery) (*domain.ShopQuote, error) {
	var quote domain.ShopQuote
	err := c.inventory.Post(ctx, "/internal/v1/shop/quote", "", map[string]any{"tenant_id": tenant, "start_date": q.Start, "end_date": q.End,
		"lines": q.Lines, "separate": q.Separate, "accepted": q.Accepted}, &quote)
	if err != nil {
		return nil, err
	}
	if len(quote.Lines) != len(q.Lines) {
		return nil, apperrors.New("PEER_UNAVAILABLE", "Der Webshop ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	return &quote, nil
}

func (c *ShopCatalog) Photos(ctx context.Context, tenant uuid.UUID, equipment, types []uuid.UUID) ([]domain.ShopPhoto, error) {
	photos := []domain.ShopPhoto{}
	// The document-service reads at most this many identifiers at once.
	const chunk = 100
	for len(equipment)+len(types) > 0 {
		some, kinds := equipment[:min(chunk, len(equipment))], types[:min(chunk, len(types))]
		equipment, types = equipment[len(some):], types[len(kinds):]
		var part []domain.ShopPhoto
		if _, err := c.document.Get(ctx, "/internal/v1/shop/photos?tenant_id="+tenant.String()+"&equipment="+joinIDs(some)+"&types="+joinIDs(kinds), "", &part); err != nil {
			return nil, err
		}
		photos = append(photos, part...)
	}
	return photos, nil
}

// Distance implements domain.ShopCatalog. The places travel in the body to keep
// them out of access logs.
func (c *ShopCatalog) Distance(ctx context.Context, tenant uuid.UUID, from, to string) (float64, error) {
	var route struct {
		DistanceKm float64 `json:"distance_km"`
	}
	err := c.transport.Post(ctx, "/internal/v1/shop/distance", "", map[string]any{"tenant_id": tenant, "from": from, "to": to}, &route)
	return route.DistanceKm, err
}

func joinIDs(ids []uuid.UUID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = id.String()
	}
	return strings.Join(parts, ",")
}

const maxImage = 8 << 20

func (c *ShopCatalog) Image(ctx context.Context, tenant, id uuid.UUID, size string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.documentURL+"/internal/v1/shop/photos/"+id.String()+"/"+url.PathEscape(size)+"?tenant_id="+tenant.String(), nil)
	if err != nil {
		return nil, apperrors.ErrNotFound
	}
	req.Header.Set(servicekey.Header, c.credential)
	res, err := c.images.Do(req)
	if err != nil {
		return nil, apperrors.New("PEER_UNAVAILABLE", "Das Bild ist gerade nicht erreichbar.", http.StatusServiceUnavailable)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/jpeg" {
		return nil, apperrors.ErrNotFound
	}
	content, err := io.ReadAll(io.LimitReader(res.Body, maxImage+1))
	if err != nil || len(content) > maxImage {
		return nil, apperrors.ErrNotFound
	}
	return content, nil
}

// Send implements domain.ShopMailer. After a lost connection the message may
// have gone out, so only a clear refusal may be tried again.
func (c *ShopCatalog) Send(ctx context.Context, tenant uuid.UUID, to, subject, html string) (bool, error) {
	var result struct {
		Status string `json:"status"`
		Code   string `json:"code"`
	}
	if err := c.notification.Post(ctx, "/internal/v1/email", "", map[string]any{"tenant_id": tenant, "to": to, "subject": subject, "html_body": html}, &result); err != nil {
		return false, err
	}
	switch result.Status {
	case "accepted", "unknown":
		return false, nil
	}
	return true, fmt.Errorf("mail refused: %s", result.Code)
}

// ShopBooking implements domain.ShopBooking with the login of the person who
// accepts, so quote and project check the permissions themselves.
type ShopBooking struct{ invoices, projects *peer.Client }

func ShopBookingFromEnv() *ShopBooking {
	return NewShopBooking(peer.FromEnv("INVOICE_BASE_URL", "http://cratedesk-invoice:8006", "Die Rechnungsverwaltung"),
		peer.FromEnv("PROJECT_BASE_URL", "http://cratedesk-project:8003", "Die Projektverwaltung"))
}

func NewShopBooking(invoices, projects *peer.Client) *ShopBooking {
	return &ShopBooking{invoices: invoices, projects: projects.WithTimeout(130 * time.Second)}
}

const quotesPath = "/api/v1/quotes"

func (b *ShopBooking) CreateQuote(ctx context.Context, authorization string, draft domain.ShopQuoteDraft) (*domain.ShopQuoteDocument, error) {
	var created domain.ShopQuoteDocument
	if err := b.invoices.Post(ctx, quotesPath, authorization, draft, &created); err != nil {
		return nil, err
	}
	return b.Quote(ctx, authorization, created.ID)
}

func (b *ShopBooking) Quote(ctx context.Context, authorization string, id uuid.UUID) (*domain.ShopQuoteDocument, error) {
	var quote domain.ShopQuoteDocument
	if _, err := b.invoices.Get(ctx, quotesPath+"/"+id.String(), authorization, &quote); err != nil {
		return nil, err
	}
	if _, err := b.invoices.Get(ctx, quotesPath+"/"+id.String()+"/items", authorization, &quote.Items); err != nil {
		return nil, err
	}
	return &quote, nil
}

func (b *ShopBooking) SetQuoteStatus(ctx context.Context, authorization string, id uuid.UUID, status string) error {
	return b.invoices.Patch(ctx, quotesPath+"/"+id.String()+"/status", authorization, map[string]string{"status": status}, nil)
}

func (b *ShopBooking) LinkProject(ctx context.Context, authorization string, quote, project uuid.UUID) error {
	return b.invoices.Patch(ctx, quotesPath+"/"+quote.String()+"/project", authorization, map[string]uuid.UUID{"project_id": project}, nil)
}

func (b *ShopBooking) CreateProject(ctx context.Context, authorization string, draft domain.ShopProjectDraft) (uuid.UUID, []domain.ShopShortage, error) {
	var created struct {
		Project struct {
			ID uuid.UUID `json:"id"`
		} `json:"project"`
		Shortages []struct {
			EquipmentName string `json:"equipment_name"`
			Quantity      int64  `json:"quantity"`
			Missing       *int64 `json:"missing"`
			Message       string `json:"message"`
		} `json:"shortages"`
		Unmatched []struct {
			Description string      `json:"description"`
			Quantity    json.Number `json:"quantity"`
		} `json:"unmatched_positions"`
	}
	if err := b.projects.Post(ctx, "/api/v1/projects/from-quote", authorization, draft, &created); err != nil {
		return uuid.Nil, nil, err
	}
	shortages := []domain.ShopShortage{}
	for _, s := range created.Shortages {
		missing := s.Quantity
		if s.Missing != nil {
			missing = *s.Missing
		}
		shortages = append(shortages, domain.ShopShortage{Name: s.EquipmentName, Missing: missing, Message: s.Message})
	}
	for _, u := range created.Unmatched {
		missing, _ := strconv.ParseFloat(u.Quantity.String(), 64)
		shortages = append(shortages, domain.ShopShortage{Name: strings.SplitN(u.Description, "\n", 2)[0], Missing: int64(missing), Message: "Steht in den Projektnotizen"})
	}
	return created.Project.ID, shortages, nil
}
