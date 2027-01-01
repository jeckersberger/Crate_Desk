package lending

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

func (n *noticeBox) has(title string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, m := range n.sent {
		if m.Title == title && m.Type == NoticeType && m.ReferenceID != nil {
			return true
		}
	}
	return false
}

func (f *firm) noticed(title string) {
	f.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if f.notices.has(title) {
			return
		}
	}
	f.t.Fatalf("no notice %q", title)
}

func TestLoanFromSearchToReturn(t *testing.T) {
	a, b, licht := pair(t)
	spot := uuid.New()
	a.add(licht, spot, "Spot 1", "EQP-1", 1)
	a.add(licht, spot, "Spot 2", "EQP-2", 1)
	a.add(licht, spot, "Spot 3", "EQP-3", 1)
	a.add(uuid.New(), uuid.New(), "Spot privat", "EQP-4", 1)

	from, until := at(1, 8, 0), at(3, 14, 0)
	results, err := b.loans.Search(t.Context(), b.tenant, Query{From: from, Until: until, Search: "spot", Quantity: 2}, nil)
	b.must(err)
	if len(results) != 1 || len(results[0].Items) != 1 || results[0].Items[0].Available != 2 || *results[0].Items[0].Price != 3000 {
		t.Fatalf("only what is released and never more than asked for: %+v", results)
	}

	loan := b.ask("spot", 2, from, until)
	if loan.Status != StatusRequested || loan.Pending != actionRequest || loan.ProjectName != "Geheimes Projekt" {
		t.Fatalf("own record: %+v", loan)
	}
	again, err := b.loans.Create(t.Context(), b.caller, NewLoan{ID: loan.ID, PartnerID: b.partner, ProjectID: *loan.ProjectID, Terms: loan.Terms})
	if err != nil || again.RequestVersion != 1 {
		t.Fatalf("sending the form twice makes one loan: %+v, %v", again, err)
	}
	received := a.until(loan.ID, "received", func(l *Loan) bool { return l.Wish != nil })
	a.noticed("Neue Leihanfrage von Technik B")
	if received.PartnerName != "Technik B" || received.Message != "Für Samstag" || received.Terms.Lines[0].Quantity != 2 {
		t.Fatalf("request at the lender: %+v", received)
	}
	if raw, _ := json.Marshal(received); strings.Contains(string(raw), "Geheim") {
		t.Fatal("the partner must not learn the name of the project")
	}
	if items, err := a.loans.Check(t.Context(), a.tenant, loan.ID); err != nil || items[0].Available != 2 {
		t.Fatalf("availability for the lender: %+v, %v", items, err)
	}
	if len(a.bookings) != 0 {
		t.Fatal("nothing is reserved before a person confirmed")
	}

	_, err = a.loans.Confirm(t.Context(), a.caller, loan.ID, Input{Revision: received.Revision})
	refusedWith(t, err, "welcher Kunde")
	confirmed, err := a.confirm(loan.ID)
	a.must(err)
	if confirmed.Status != StatusConfirmed || confirmed.ProjectName != "Verleih an Technik B" || confirmed.ProjectID == nil || len(a.quotes) != 1 {
		t.Fatalf("confirmed: %+v", confirmed)
	}
	quote := a.quotes[*confirmed.QuoteID]
	if quote.Status != "accepted" || quote.Items[0].Article != (Ref{"type", spot}) || quote.Items[0].UnitPrice != 3000 {
		t.Fatalf("quote: %+v", quote)
	}
	_, err = a.loans.Confirm(t.Context(), a.caller, loan.ID, Input{Revision: confirmed.Revision})
	refusedWith(t, err, "nicht mehr")
	if terms, err := a.loans.PartnerTerms(t.Context(), a.tenant, a.partner); err != nil || terms.CustomerID == nil || *terms.CustomerID != a.customer {
		t.Fatalf("the customer is asked for once: %+v, %v", terms, err)
	}

	got := b.until(loan.ID, "confirmed", func(l *Loan) bool { return l.Status == StatusConfirmed && l.DueAt == nil })
	b.noticed("Verleih A hat die Leihe zugesagt")
	stock := b.synced[loan.ID]
	if got.Answer != "Gern" || got.Pending != "" || len(got.Devices) != 2 || stock.ProjectID != *loan.ProjectID || len(stock.Devices) != 2 || stock.Devices[0].Barcode != "EQP-1" || !stock.From.Equal(from) || !stock.Until.Equal(until) {
		t.Fatalf("loan %+v, stock %+v", got, stock)
	}
	if stock.Devices[0].SourceID == a.gear[0].ID {
		t.Fatal("the internal id of the lender stays inside")
	}

	a.scan(loan.ID, func(k *booking) { k.Out = 1 })
	b.until(loan.ID, "out", status(StatusOut))
	_, err = b.loans.Act(t.Context(), b.caller, loan.ID, actionWithdraw, Input{Revision: b.loan(loan.ID).Revision})
	refusedWith(t, err, "schon Geräte ausgegeben")
	_, err = b.loans.Act(t.Context(), b.caller, loan.ID, actionBroughtBack, Input{Revision: b.loan(loan.ID).Revision})
	b.must(err)
	a.noticed("Technik B hat Geräte zurückgebracht")

	b.mu.Lock()
	b.kept = true
	b.mu.Unlock()
	a.scan(loan.ID, func(k *booking) {
		if k.Gear.Name == "Spot 1" {
			k.Returned, k.Damaged = 1, 1
		}
	})
	b.until(loan.ID, "returning", status(StatusReturning))
	b.noticed("Verleih A hat beschädigte Geräte zurückgenommen")
	a.scan(loan.ID, func(k *booking) { k.Returned = 1 })
	closed := b.until(loan.ID, "closed", func(l *Loan) bool { return l.Status == StatusClosed && len(l.Notes) == 2 })
	if !b.synced[loan.ID].Devices[0].Back || closed.ClosedAt == nil || !strings.Contains(closed.Notes[0], "bei Ihnen") {
		t.Fatalf("closed: %+v", closed)
	}
	b.mu.Lock()
	b.kept = false
	b.mu.Unlock()
	b.exec(`UPDATE federation_loans SET due_at=NOW()`)
	b.until(loan.ID, "nothing left to do", func(l *Loan) bool { return len(l.Notes) == 0 && l.DueAt == nil })
	if end := a.until(loan.ID, "closed", status(StatusClosed)); end.ClosedAt == nil {
		t.Fatalf("lender: %+v", end)
	}
}

func TestPeriodsMeetToTheMinute(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	agreed(a, b, "pult", 1, at(1, 8, 0), at(1, 14, 0))
	agreed(a, b, "pult", 1, at(1, 14, 0), at(1, 18, 0))
	id := b.ask("pult", 1, at(1, 17, 59), at(1, 20, 0)).ID
	_, err := a.confirm(id)
	refusedWith(t, err, "nicht frei")
}

func TestTwoRequestsForTheLastDevice(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	ids := []uuid.UUID{b.ask("pult", 1, at(1, 8, 0), at(1, 14, 0)).ID, b.ask("pult", 1, at(1, 10, 0), at(1, 16, 0)).ID}
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i, id := range ids {
		revision := a.until(id, "received", func(l *Loan) bool { return l.Wish != nil }).Revision
		wg.Go(func() {
			_, results[i] = a.loans.Confirm(t.Context(), a.caller, id, Input{Revision: revision, CustomerID: &a.customer})
		})
	}
	wg.Wait()
	if (results[0] == nil) == (results[1] == nil) || len(a.bookings) != 1 {
		t.Fatalf("exactly one gets the device: %v, bookings %d", results, len(a.bookings))
	}
}

func TestNothingBeyondTheReleases(t *testing.T) {
	a, b, licht := pair(t)
	lamp, hidden := a.add(licht, uuid.New(), "Lampe", "EQP-1", 1), a.add(licht, uuid.New(), "Laser", "EQP-2", 1)
	a.share(Share{Kind: "device", RefID: hidden.ID, Label: "Laser", Excluded: true, PartnerID: &a.partner})
	query := Query{From: at(1, 8, 0), Until: at(2, 8, 0), Quantity: 1}
	search := func() PartnerResult {
		t.Helper()
		results, err := b.loans.Search(t.Context(), b.tenant, query, nil)
		if err != nil || len(results) != 1 {
			t.Fatalf("%+v, %v", results, err)
		}
		return results[0]
	}
	if found := search(); len(found.Items) != 1 || found.Items[0].Name != "Lampe" {
		t.Fatalf("exception ignored: %+v", found)
	}
	// Somebody who guesses the id gets no further than the search.
	line := Line{Ref: Ref{"device", hidden.ID}, Name: "Laser", Unit: "Stück", Quantity: 1, Pieces: 1}
	guessed, err := b.loans.Create(t.Context(), b.caller, NewLoan{ID: uuid.New(), PartnerID: b.partner, ProjectID: uuid.New(), Terms: Terms{From: query.From, Until: query.Until, Lines: []Line{line}}})
	b.must(err)
	if refused := b.until(guessed.ID, "declined", status(StatusDeclined)); !strings.Contains(refused.Answer, "nicht mehr für Sie freigegeben") {
		t.Fatalf("answer: %+v", refused)
	}
	if _, err := load(t.Context(), a.pool, a.tenant, guessed.ID, false); err == nil {
		t.Fatal("the lender must not even get the request")
	}

	loan := b.ask("lampe", 1, query.From, query.Until)
	a.until(loan.ID, "received", func(l *Loan) bool { return l.Wish != nil })
	a.share(Share{Kind: "device", RefID: lamp.ID, Label: "Lampe", Excluded: true})
	_, err = a.confirm(loan.ID)
	refusedWith(t, err, "nicht mehr für diesen Partner freigegeben")

	a.mu.Lock()
	a.modules = &[]string{"warehouse"}
	a.mu.Unlock()
	a.loans.modules.known = map[uuid.UUID]moduleState{}
	if found := search(); found.Error != closedText {
		t.Fatalf("module off: %+v", found)
	}
	a.mu.Lock()
	a.modules = nil
	a.mu.Unlock()
	a.loans.modules.known = map[uuid.UUID]moduleState{}
	_, err = a.loans.SaveSettings(t.Context(), a.tenant, uuid.New(), Settings{})
	a.must(err)
	if found := search(); found.Error != closedText {
		t.Fatalf("switch off: %+v", found)
	}
	_, err = a.loans.SaveSettings(t.Context(), a.tenant, uuid.New(), Settings{Enabled: true})
	a.must(err)
	a.exec(`UPDATE federation_partners SET status='blocked'`)
	if found := search(); found.Error == "" || len(found.Items) != 0 {
		t.Fatalf("blocked partner: %+v", found)
	}
	a.exec(`UPDATE federation_partners SET status='active'`)
	a.offline.Store(true)
	if found := search(); found.Error == "" || found.PartnerName != "Verleih A" {
		t.Fatalf("who does not answer is named: %+v", found)
	}
}

func TestStrangersAndFalseReports(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	loan := agreed(a, b, "pult", 1, at(1, 8, 0), at(1, 14, 0))
	c := newFirm(t, "Fremde C")
	connect(a, c)
	c.run()
	var other uuid.UUID
	a.must(a.pool.QueryRow(t.Context(), `SELECT id FROM federation_partners WHERE partner_name='Fremde C'`).Scan(&other))
	c.exec(`INSERT INTO federation_loans(tenant_id,id,role,partner_id,status,starts_at,ends_at,terms,project_id,created_by) SELECT $1,$2,'borrower',$3,'confirmed',NOW(),NOW()+interval '1 day',$4,$5,$5`,
		c.tenant, loan.ID, c.partner, loan.Terms, uuid.New())
	if _, err := c.loans.Act(t.Context(), c.caller, loan.ID, actionWithdraw, Input{Revision: 1}); err != nil {
		t.Fatal(err)
	}
	c.until(loan.ID, "refused", func(l *Loan) bool { return l.Pending == "" && !l.Undelivered })
	if events := c.loan(loan.ID).Events; !strings.Contains(events[0].Note, unknownLoan) {
		t.Fatalf("a stranger must not learn anything: %+v", events)
	}
	if a.loan(loan.ID).Status != StatusConfirmed {
		t.Fatal("a stranger changed the loan")
	}

	lie := func(change func(*state)) error {
		t.Helper()
		current := b.loan(loan.ID)
		report := state{ID: loan.ID, Version: current.StateVersion + 1, Request: current.RequestVersion, Status: StatusConfirmed, Terms: current.Terms, Devices: append([]Device{}, current.Devices...)}
		change(&report)
		payload, _ := json.Marshal(report)
		tx, err := b.pool.Begin(t.Context())
		b.must(err)
		defer tx.Rollback(t.Context())
		_, err = b.loans.onState(t.Context(), tx, current.partner(), payload)
		return err
	}
	b.must(lie(func(*state) {}))
	extra := Device{ID: uuid.New(), Name: "Geschenk", Unit: "Stück", Quantity: 1}
	refusedWith(t, lie(func(r *state) { r.Devices = append(r.Devices, extra) }), "mehr Geräte gemeldet als angefragt")
	refusedWith(t, lie(func(r *state) { r.Terms.Lines = append([]Line{}, r.Terms.Lines...); r.Terms.Lines[0].Quantity = 2 }), "weicht von der Anfrage ab")
	refusedWith(t, lie(func(r *state) { r.Terms.Until = at(9, 8, 0) }), "weicht von der Anfrage ab")
	refusedWith(t, lie(func(r *state) {
		price := int64(1)
		r.Terms.Lines = append([]Line{}, r.Terms.Lines...)
		r.Terms.Lines[0].Price = &price
	}), "weicht von der Anfrage ab")
	refusedWith(t, lie(func(r *state) { r.Devices[0].Back = 1 }), "ungültig")
	refusedWith(t, lie(func(r *state) { r.Status = "geschenkt" }), "ungültig")
	refusedWith(t, lie(func(r *state) { r.ID = uuid.New() }), unknownLoan)
}

func TestMessagesFollowAfterAnOutage(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	results, err := b.loans.Search(t.Context(), b.tenant, Query{From: at(1, 8, 0), Until: at(1, 14, 0), Quantity: 1}, nil)
	b.must(err)
	item := results[0].Items[0]
	a.offline.Store(true)
	b.offline.Store(true)
	loan, err := b.loans.Create(t.Context(), b.caller, NewLoan{ID: uuid.New(), PartnerID: b.partner, ProjectID: uuid.New(),
		Terms: Terms{From: at(1, 8, 0), Until: at(1, 14, 0), Lines: []Line{{Ref: item.Ref, Name: item.Name, Unit: item.Unit, Quantity: 1, Pieces: 1, Price: item.Price}}}})
	b.must(err)
	time.Sleep(1500 * time.Millisecond)
	if own := b.loan(loan.ID); !own.Undelivered || own.Status != StatusRequested {
		t.Fatalf("own record works without the partner: %+v", own)
	}
	a.offline.Store(false)
	a.until(loan.ID, "request after the outage", func(l *Loan) bool { return l.Wish != nil })
	_, err = a.confirm(loan.ID)
	a.must(err)
	a.scan(loan.ID, func(k *booking) { k.Out = 1 })
	time.Sleep(1500 * time.Millisecond)
	if own := b.loan(loan.ID); own.Status != StatusRequested {
		t.Fatalf("nothing got through: %+v", own)
	}
	b.offline.Store(false)
	b.until(loan.ID, "everything after the outage", status(StatusOut))

	// The own stock may fail as well.
	b.down.Store(true)
	a.scan(loan.ID, func(k *booking) { k.Returned = 1 })
	b.until(loan.ID, "closed", status(StatusClosed))
	time.Sleep(300 * time.Millisecond)
	b.down.Store(false)
	b.exec(`UPDATE federation_loans SET due_at=NOW()`)
	b.until(loan.ID, "stock follows", func(l *Loan) bool { return l.DueAt == nil })
	if !b.synced[loan.ID].Devices[0].Back {
		t.Fatal("return is missing in the own stock")
	}
}

func TestProposalNeedsTheBorrower(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 5)
	_, err := a.loans.SavePartnerTerms(t.Context(), a.caller, a.partner, PartnerTerms{PriceOnRequest: true, CustomerID: &a.customer})
	a.must(err)
	loan := b.ask("pult", 5, at(1, 8, 0), at(2, 8, 0))
	if loan.Terms.Lines[0].Price != nil {
		t.Fatal("price on request")
	}
	_, err = a.confirm(loan.ID)
	refusedWith(t, err, "Änderung vorschlagen")

	price := int64(4200)
	propose := func(quantity int) error {
		current := a.loan(loan.ID)
		terms := Terms{From: at(1, 9, 30), Until: at(2, 8, 0), Lines: []Line{{Ref: current.Terms.Lines[0].Ref, Quantity: quantity, Price: &price}}}
		_, err := a.loans.Propose(t.Context(), a.caller, loan.ID, Input{Revision: current.Revision, Terms: &terms, Note: "Nur drei frei"})
		return err
	}
	refusedWith(t, propose(6), "nicht mehr enthalten als angefragt")
	a.must(propose(3))
	_, err = a.confirm(loan.ID)
	refusedWith(t, err, "Antwort des Partners")
	offered := b.until(loan.ID, "proposal", func(l *Loan) bool { return l.Proposal != nil })
	b.noticed("Verleih A schlägt eine Änderung vor")
	if offered.Proposal.Lines[0].Quantity != 3 || *offered.Proposal.Lines[0].Price != 4200 || offered.Terms.Lines[0].Quantity != 5 {
		t.Fatalf("proposal: %+v", offered)
	}
	_, err = b.loans.Act(t.Context(), b.caller, loan.ID, actionRefuse, Input{Revision: offered.Revision, Note: "Zu wenig"})
	b.must(err)
	a.until(loan.ID, "refused", func(l *Loan) bool { return l.Proposal == nil })
	a.must(propose(4))
	offered = b.until(loan.ID, "second proposal", func(l *Loan) bool { return l.Proposal != nil })
	_, err = b.loans.Act(t.Context(), b.caller, loan.ID, actionAgree, Input{Revision: offered.Revision})
	b.must(err)
	a.until(loan.ID, "agreed", func(l *Loan) bool { return l.Proposal == nil && l.Terms.Lines[0].Quantity == 4 })
	if len(a.bookings) != 0 {
		t.Fatal("a person still has to confirm")
	}
	_, err = a.confirm(loan.ID)
	a.must(err)
	final := b.until(loan.ID, "confirmed", status(StatusConfirmed))
	if final.Terms.Lines[0].Quantity != 4 || *final.Terms.Lines[0].Price != 4200 || !final.Terms.From.Equal(at(1, 9, 30)) || final.Devices[0].Quantity != 4 {
		t.Fatalf("agreed terms: %+v", final)
	}
}

func TestChangeOfAConfirmedLoan(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	first := agreed(a, b, "pult", 1, at(1, 8, 0), at(2, 8, 0))
	second := agreed(a, b, "pult", 1, at(4, 8, 0), at(5, 8, 0))
	change := func(until time.Time) *Loan {
		t.Helper()
		current := b.until(first.ID, "free for a change", func(l *Loan) bool { return l.Pending == "" && l.Wish == nil })
		wanted, err := b.loans.Quote(t.Context(), b.tenant, first.ID, Terms{From: at(1, 8, 0), Until: until, Lines: []Line{{Ref: current.Terms.Lines[0].Ref, Quantity: 1}}})
		b.must(err)
		_, err = b.loans.Act(t.Context(), b.caller, first.ID, actionChange, Input{Revision: current.Revision, Terms: wanted})
		b.must(err)
		return a.until(first.ID, "wish", func(l *Loan) bool { return l.Wish != nil })
	}
	change(at(4, 9, 0))
	a.noticed("Technik B möchte eine Leihe ändern")
	_, err := a.confirm(first.ID)
	refusedWith(t, err, "schon vergeben")
	_, err = a.loans.Decline(t.Context(), a.caller, first.ID, Input{Revision: a.loan(first.ID).Revision, Note: "Danach vergeben"}, false)
	a.must(err)
	kept := b.until(first.ID, "change declined", func(l *Loan) bool { return l.Wish == nil && l.Answer == "Danach vergeben" })
	if kept.Status != StatusConfirmed || !kept.Terms.Until.Equal(at(2, 8, 0)) {
		t.Fatalf("the agreement stays: %+v", kept)
	}

	change(at(4, 8, 0))
	_, err = a.confirm(first.ID)
	a.must(err)
	longer := b.until(first.ID, "longer", func(l *Loan) bool { return l.Terms.Until.Equal(at(4, 8, 0)) && l.DueAt == nil })
	if *longer.Terms.Lines[0].Price != 3000 || !b.synced[first.ID].Until.Equal(at(4, 8, 0)) || !b.synced[second.ID].From.Equal(at(4, 8, 0)) {
		t.Fatalf("longer: %+v", longer)
	}
	cancelled := 0
	for _, quote := range a.quotes {
		if quote.Status == "cancelled" {
			cancelled++
		}
	}
	if len(a.quotes) != 3 || cancelled != 1 {
		t.Fatalf("the new quote replaces the old one: %d quotes, %d cancelled", len(a.quotes), cancelled)
	}
}

func TestWithdrawAndRelease(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	open := b.ask("pult", 1, at(1, 8, 0), at(2, 8, 0))
	b.until(open.ID, "received", func(l *Loan) bool { return l.Pending == "" })
	_, err := b.loans.Act(t.Context(), b.caller, open.ID, actionWithdraw, Input{Revision: b.loan(open.ID).Revision})
	b.must(err)
	b.until(open.ID, "withdrawn", status(StatusWithdrawn))

	loan := agreed(a, b, "pult", 1, at(1, 8, 0), at(2, 8, 0))
	b.until(loan.ID, "settled", func(l *Loan) bool { return l.DueAt == nil && len(b.synced) > 0 })
	_, err = b.loans.Act(t.Context(), b.caller, loan.ID, actionWithdraw, Input{Revision: b.loan(loan.ID).Revision, Note: "Fällt aus"})
	b.must(err)
	gone := a.until(loan.ID, "withdrawn", status(StatusWithdrawn))
	a.noticed("Technik B hat die Leihe zurückgezogen")
	if len(a.of(*gone.ProjectID)) != 1 {
		t.Fatal("only a person changes the own project")
	}
	b.until(loan.ID, "own stock empty", func(l *Loan) bool { return l.Status == StatusWithdrawn && l.DueAt == nil })
	if len(b.synced[loan.ID].Devices) != 0 {
		t.Fatalf("stock: %+v", b.synced[loan.ID])
	}
	open1 := true
	if list, _, err := a.loans.List(t.Context(), a.tenant, Filter{Open: &open1, Page: 1, PerPage: 20}); err != nil || len(list) != 1 {
		t.Fatalf("the lender still has something to do: %+v, %v", list, err)
	}
	released, err := a.loans.Release(t.Context(), a.caller, loan.ID, Input{Revision: gone.Revision})
	a.must(err)
	if released.ProjectID != nil || a.free(a.gear[0], at(1, 8, 0), at(2, 8, 0)) != 1 {
		t.Fatalf("released: %+v", released)
	}

	// Handed over at the same moment: the lender's scan wins.
	late := agreed(a, b, "pult", 1, at(1, 8, 0), at(2, 8, 0))
	a.loans.poll = time.Hour
	a.exec(`UPDATE federation_loans SET due_at=NOW()+interval '1 hour'`)
	a.scan(late.ID, func(k *booking) { k.Out = 1 })
	_, err = b.loans.Act(t.Context(), b.caller, late.ID, actionWithdraw, Input{Revision: b.loan(late.ID).Revision})
	b.must(err)
	still := b.until(late.ID, "too late", func(l *Loan) bool { return l.Pending == "" })
	if still.Status != StatusConfirmed && still.Status != StatusOut {
		t.Fatalf("too late: %+v", still)
	}
	b.noticed("Verleih A konnte den Rückzug nicht annehmen")
}

func TestSwappedDeviceFollows(t *testing.T) {
	a, b, licht := pair(t)
	kind := uuid.New()
	a.add(licht, kind, "Spot 1", "EQP-1", 1)
	spare := a.add(licht, kind, "Spot 2", "EQP-2", 1)
	loan := agreed(a, b, "spot", 1, at(1, 8, 0), at(2, 8, 0))
	a.scan(loan.ID, func(k *booking) { k.Gear, k.Out = spare, 1 })
	got := b.until(loan.ID, "swapped", status(StatusOut))
	if len(got.Devices) != 1 || got.Devices[0].Barcode != "EQP-2" {
		t.Fatalf("devices: %+v", got.Devices)
	}
	b.until(loan.ID, "stock", func(l *Loan) bool { return l.DueAt == nil })
	if d := b.synced[loan.ID].Devices; len(d) != 1 || d[0].Barcode != "EQP-2" {
		t.Fatalf("stock: %+v", d)
	}
	// More than agreed in the project is the lender's own business.
	a.mu.Lock()
	a.bookings = append(a.bookings, &booking{ID: uuid.New(), Project: a.bookings[0].Project, Gear: a.gear[0], Quantity: 1})
	a.mu.Unlock()
	noted := a.until(loan.ID, "note", func(l *Loan) bool { return len(l.Notes) == 1 })
	if !strings.Contains(noted.Notes[0], "mehr als vereinbart") || len(b.loan(loan.ID).Devices) != 1 {
		t.Fatalf("notes: %+v", noted.Notes)
	}
}

func TestConfirmContinuesAfterAnInterruption(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 2)
	id := b.ask("pult", 2, at(1, 8, 0), at(2, 8, 0)).ID
	_, err := a.confirm(id)
	a.must(err)
	// As if the answer had been lost: everything is booked, but not remembered.
	a.exec(`UPDATE federation_loans SET status='requested',wish=terms,project_id=NULL,devices='[]',due_at=NULL`)
	repeated, err := a.confirm(id)
	a.must(err)
	if len(a.quotes) != 1 || len(a.projects) != 1 || len(a.bookings) != 1 || repeated.Status != StatusConfirmed {
		t.Fatalf("booked twice: %d quotes, %d projects, %d bookings", len(a.quotes), len(a.projects), len(a.bookings))
	}
}

func TestNewConnectionAndEndWithoutPartner(t *testing.T) {
	a, b, licht := pair(t)
	a.add(licht, uuid.New(), "Pult", "EQP-9", 1)
	loan := agreed(a, b, "pult", 1, at(1, 8, 0), at(2, 8, 0))
	b.must(b.link.Disconnect(t.Context(), b.tenant, b.partner))
	for end := time.Now().Add(10 * time.Second); a.loan(loan.ID).Connected && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		a.exec(`UPDATE federation_connections SET retry_at=NOW()`)
	}
	a.scan(loan.ID, func(k *booking) { k.Out = 1 })
	a.until(loan.ID, "out", func(l *Loan) bool { return l.Status == StatusOut })

	invitation, err := a.link.Invite(t.Context(), a.tenant, uuid.New(), &a.partner)
	a.must(err)
	_, err = b.link.Connect(t.Context(), b.tenant, invitation.Code, &b.partner)
	b.must(err)
	b.until(loan.ID, "state over the new connection", status(StatusOut))
	_, err = b.loans.End(t.Context(), b.caller, loan.ID, Input{Revision: b.loan(loan.ID).Revision})
	if !errorsIs(err, errNotNow) {
		t.Fatalf("connected loans end with the return: %v", err)
	}
	b.must(b.link.Disconnect(t.Context(), b.tenant, b.partner))
	// Ending while the stock is just being compared must not get lost.
	var ended *Loan
	b.mu.Lock()
	b.during = func() {
		current, one := load(context.Background(), b.pool, b.tenant, loan.ID, false)
		if err = one; err == nil {
			ended, err = b.loans.End(context.Background(), b.caller, loan.ID, Input{Revision: current.Revision})
		}
	}
	b.mu.Unlock()
	b.exec(`UPDATE federation_loans SET due_at=NOW()`)
	b.until(loan.ID, "end", func(l *Loan) bool { return l.Status == StatusClosed })
	b.mu.Lock()
	b.must(err)
	if ended == nil || ended.Status != StatusClosed {
		t.Fatalf("ended: %+v", ended)
	}
	b.mu.Unlock()
	b.until(loan.ID, "stock", func(l *Loan) bool { return l.DueAt == nil })
	if !b.synced[loan.ID].Devices[0].Back {
		t.Fatal("the devices leave the own stock")
	}
}

func errorsIs(err, target error) bool {
	known, ok := err.(*errors.AppError)
	return ok && known.Message == target.(*errors.AppError).Message
}
