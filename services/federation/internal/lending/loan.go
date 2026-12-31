// Package lending lets two connected companies borrow equipment and staff from each other.
// Each side keeps its own record of a loan. The lender decides about its state and
// reports it completely every time, the borrower only sends wishes. So messages can
// be repeated or skipped, and nobody ever changes the stock of the other company.
package lending

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
)

const (
	roleLender   = "lender"
	roleBorrower = "borrower"
)

// Status of a loan. A wish or proposal that is still open is stored next to it.
const (
	StatusRequested = "requested"
	StatusConfirmed = "confirmed"
	StatusOut       = "out"       // something was issued, nothing is back
	StatusReturning = "returning" // a part is back
	StatusClosed    = "closed"
	StatusDeclined  = "declined"
	StatusWithdrawn = "withdrawn"
)

var finalStatus = []string{StatusClosed, StatusDeclined, StatusWithdrawn}

const (
	maxLines    = 50
	maxQuantity = 1000
	maxPieces   = 1000   // contents of one set
	maxPrice    = 1e9    // cents
	maxDevices  = 500    // per loan
	maxPiece    = 100000 // of one device kept by quantity
	maxText     = 2000
	maxPeriod   = 366 * 24 * time.Hour
	maxPlace    = 300
	maxStaff    = 100 // people per activity
)

// Ref names something of the lender: a device, any devices of a type, or a set.
// Staff has a made-up id, since it is only asked for by activity.
type Ref struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
}

func (r Ref) valid() bool {
	return r.ID != uuid.Nil && (r.Kind == "device" || r.Kind == "type" || r.Kind == "set" || r.Kind == kindStaff)
}

// Line is one position of a loan.
type Line struct {
	Ref
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Quantity int    `json:"quantity"`
	// Pieces is how many pieces belong to one of these, more than 1 for sets and
	// devices with fixed accessories.
	Pieces int `json:"pieces"`
	// Price is net in cents for one of these and the whole period; nil: on request.
	Price *int64 `json:"price"`
	// Seen is the price the borrower knows. Only the lender's record uses it.
	Seen *int64 `json:"seen,omitempty"`
}

// Terms are what a loan is about.
type Terms struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
	Lines []Line    `json:"lines"`
	Place string    `json:"place,omitempty"` // where staff has to go
	// Version of the lender's message that contained a proposal.
	Version int `json:"version,omitempty"`
}

// Device is one device of the lender in a loan, with the codes that stick to it.
type Device struct {
	ID       uuid.UUID `json:"id"` // made up for this loan, not the lender's own id
	Name     string    `json:"name"`
	Unit     string    `json:"unit"`
	Quantity int       `json:"quantity"`
	Barcode  string    `json:"barcode"`
	RFID     string    `json:"rfid_tag"`
	Serial   string    `json:"serial_number"`
	Out      int       `json:"out"`
	Back     int       `json:"back"` // includes Damaged
	Damaged  int       `json:"damaged"`
}

// Loan is the record of one side.
type Loan struct {
	TenantID    uuid.UUID `json:"-"`
	ID          uuid.UUID `json:"id"`
	Role        string    `json:"role"`
	PartnerID   uuid.UUID `json:"partner_id"`
	PartnerName string    `json:"partner_name"`
	Status      string    `json:"status"`
	Terms       Terms     `json:"terms"`
	Wish        *Terms    `json:"wish"`
	Proposal    *Terms    `json:"proposal"`
	// Asked are all terms the borrower ever wanted; the lender can only agree to those.
	Asked          []Terms    `json:"-"`
	Devices        []Device   `json:"devices"`
	Crew           []Placed   `json:"crew"` // only the lender's own record
	Notes          []string   `json:"notes"`
	Message        string     `json:"message"`
	Answer         string     `json:"answer"`
	ProjectID      *uuid.UUID `json:"project_id"`
	ProjectName    string     `json:"project_name"`
	QuoteID        *uuid.UUID `json:"quote_id"`
	Attempt        int        `json:"-"`
	Revision       int        `json:"revision"`
	RequestVersion int        `json:"-"`
	StateVersion   int        `json:"-"`
	Pending        string     `json:"pending"`
	MessageID      *uuid.UUID `json:"-"`
	Undelivered    bool       `json:"undelivered"`
	BroughtBackAt  *time.Time `json:"brought_back_at"`
	ClosedAt       *time.Time `json:"closed_at"`
	DueAt          *time.Time `json:"-"`
	CreatedBy      *uuid.UUID `json:"-"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	Events         []Event    `json:"events,omitempty"`
	// Connected: messages can reach the partner, now or later.
	Connected bool `json:"connected"`
	outgoing  []byte
}

// Event is one entry of the history.
type Event struct {
	ActorName string    `json:"actor_name"`
	Text      string    `json:"text"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

func (l *Loan) final() bool { return slices.Contains(finalStatus, l.Status) }

// issued reports whether devices are or were handed over.
func (l *Loan) issued() bool {
	return slices.ContainsFunc(l.Devices, func(d Device) bool { return d.Out > 0 })
}

// begun: from now on the borrower can no longer withdraw.
func (l *Loan) begun() bool {
	return l.issued() || l.Terms.staff() && l.Status != StatusRequested && !time.Now().Before(l.Terms.From)
}

// either chooses the wording for equipment or staff.
func (l *Loan) either(equipment, staff string) string {
	if l.Terms.staff() {
		return staff
	}
	return equipment
}

// WithoutPrices hides amounts from people who may not see them.
func (l *Loan) WithoutPrices() {
	for _, terms := range []*Terms{&l.Terms, l.Wish, l.Proposal} {
		if terms != nil {
			for i := range terms.Lines {
				terms.Lines[i].Price, terms.Lines[i].Seen = nil, nil
			}
		}
	}
}

func bad(format string, args ...any) error {
	return errors.Wrap(errors.ErrBadRequest, fmt.Sprintf(format, args...))
}

func conflict(format string, args ...any) error {
	return errors.Wrap(errors.ErrConflict, fmt.Sprintf(format, args...))
}

var (
	errLoanNotFound = errors.Wrap(errors.ErrNotFound, "Anfrage nicht gefunden.")
	errChanged      = errors.New("REVISION_CONFLICT", "Die Anfrage wurde zwischenzeitlich geändert. Bitte neu laden und erneut prüfen.", 409)
	errNotNow       = conflict("Das geht im aktuellen Stand nicht mehr. Bitte neu laden.")
)

// validText accepts text without control characters except line breaks.
func validText(text string, limit int, required bool) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit && (!required || strings.TrimSpace(text) != "") &&
		!strings.ContainsFunc(text, func(r rune) bool { return r < 32 && r != '\n' && r != '\r' && r != '\t' })
}

// check validates period and positions, no matter who they come from.
func (t *Terms) check() error {
	t.From, t.Until = t.From.UTC().Truncate(time.Minute), t.Until.UTC().Truncate(time.Minute)
	if t.From.Year() < 2000 || t.Until.Year() > 2200 || !t.Until.After(t.From) {
		return bad("Bitte einen gültigen Zeitraum angeben. Das Ende muss nach dem Beginn liegen.")
	}
	if t.Until.Sub(t.From) > maxPeriod {
		return bad("Der Zeitraum darf höchstens ein Jahr umfassen.")
	}
	if len(t.Lines) < 1 || len(t.Lines) > maxLines {
		return bad("Bitte 1 bis %d Positionen angeben.", maxLines)
	}
	if !validText(t.Place, maxPlace, false) || t.Place != "" && !t.staff() {
		return bad("Der Einsatzort darf höchstens %d Zeichen haben.", maxPlace)
	}
	seen, pieces := map[Ref]bool{}, 0
	for _, line := range t.Lines {
		if (line.Kind == kindStaff) != t.staff() {
			return bad("Bitte Geräte und Personal getrennt anfragen.")
		}
		if line.Kind == kindStaff && (line.Quantity > maxStaff || line.Pieces != 1) {
			return bad("Bitte höchstens %d Personen je Tätigkeit anfragen.", maxStaff)
		}
		if !line.valid() || seen[line.Ref] || line.Quantity < 1 || line.Quantity > maxQuantity {
			return bad("Bitte jede Position nur einmal und mit einer Menge von 1 bis %d angeben.", maxQuantity)
		}
		if line.Pieces < 1 || line.Pieces > maxPieces || !validText(line.Name, 255, true) || !validText(line.Unit, 20, true) || !validPrice(line.Price) || !validPrice(line.Seen) {
			return bad("Eine Position ist ungültig. Bitte neu suchen.")
		}
		seen[line.Ref] = true
		pieces += line.Quantity * line.Pieces
	}
	if pieces > maxPiece {
		return bad("Das sind zu viele Geräte für eine Leihe. Bitte auf mehrere aufteilen.")
	}
	return nil
}

func validPrice(price *int64) bool { return price == nil || *price >= 0 && *price <= maxPrice }

func (t *Terms) pieces() int {
	sum := 0
	for _, line := range t.Lines {
		sum += line.Quantity * line.Pieces
	}
	return sum
}

func (t *Terms) line(ref Ref) *Line {
	for i := range t.Lines {
		if t.Lines[i].Ref == ref {
			return &t.Lines[i]
		}
	}
	return nil
}

func (t *Terms) samePeriod(other Terms) bool {
	return t.From.Equal(other.From) && t.Until.Equal(other.Until)
}

// same reports whether both agree in period, positions, quantities and prices.
func (t *Terms) same(other Terms) bool {
	for _, line := range t.Lines {
		if match := other.line(line.Ref); match == nil || !samePrice(match.Price, line.Price) {
			return false
		}
	}
	return t.sameQuantities(other)
}

func (t *Terms) sameQuantities(other Terms) bool {
	for _, line := range t.Lines {
		if match := other.line(line.Ref); match == nil || match.Quantity != line.Quantity {
			return false
		}
	}
	return t.samePeriod(other) && t.Place == other.Place && len(t.Lines) == len(other.Lines)
}

func samePrice(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// total is nil as long as a price is missing.
func (t *Terms) total() *int64 {
	var sum int64
	for _, line := range t.Lines {
		if line.Price == nil {
			return nil
		}
		sum += *line.Price * int64(line.Quantity)
	}
	return &sum
}

// agreedPrices makes the prices ones that both sides know.
func (t *Terms) agreedPrices() {
	for i := range t.Lines {
		t.Lines[i].Seen = t.Lines[i].Price
	}
}

func when(t time.Time) string { return t.In(notify.Berlin).Format("02.01.2006 15:04") }

func (t *Terms) period() string { return when(t.From) + " bis " + when(t.Until) + " Uhr" }

func (t *Terms) summary() string {
	names := make([]string, len(t.Lines))
	for i, line := range t.Lines {
		names[i] = fmt.Sprintf("%d × %s", line.Quantity, line.Name)
	}
	return notify.List(names, 3)
}
