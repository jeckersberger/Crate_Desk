package lending

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

const secretName = "Kim Geheimnis"

func price(cents int64) *int64 { return &cents }

func (f *firm) person(name string) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.people[id] = name
	return id
}

// want asks for people; a nil price leaves it to the lender.
func (f *firm) want(activity string, count int, offered *int64, from, until time.Time) *Loan {
	f.t.Helper()
	loan, err := f.loans.Create(f.t.Context(), f.caller, NewLoan{ID: uuid.New(), PartnerID: f.partner, ProjectID: uuid.New(), Note: "Stadtfest",
		Terms: Terms{From: from, Until: until, Place: "Halle 1", Lines: []Line{{Ref: Ref{kindStaff, uuid.New()}, Name: activity, Unit: staffUnit, Quantity: count, Pieces: 1, Price: offered}}}})
	f.must(err)
	return loan
}

func (f *firm) send(id uuid.UUID, crew ...uuid.UUID) (*Loan, error) {
	f.t.Helper()
	loan := f.until(id, "request", func(l *Loan) bool { return l.Wish != nil })
	chosen := []Placed{}
	for _, member := range crew {
		chosen = append(chosen, Placed{Line: loan.Wish.Lines[0].ID, Member: member})
	}
	return f.loans.Confirm(f.t.Context(), f.caller, id, Input{Revision: loan.Revision, CustomerID: &f.customer, Crew: &chosen})
}

// planned counts assignments that are still valid.
func (f *firm) planned() (list []*fakeAssignment) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range f.assignments {
		if a.Status != "cancelled" {
			list = append(list, a)
		}
	}
	return
}

func (f *firm) taskList() (list []map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, task := range f.tasks {
		list = append(list, task)
	}
	return
}

func TestStaffFromRequestToEnd(t *testing.T) {
	a, b, _ := pair(t)
	// Asking for people does not depend on releasing devices.
	_, err := a.loans.SaveSettings(t.Context(), a.tenant, uuid.New(), Settings{})
	a.must(err)
	kim, alex := a.person(secretName), a.person("Alex Vertraulich")
	from, until := at(1, 12, 0), at(2, 0, 0) // Friday 14:00 to Saturday 02:00 in Berlin

	id := b.want("Lichttechniker", 2, price(30000), from, until).ID
	confirmed, err := a.send(id, kim)
	a.must(err)
	if confirmed.Status != StatusConfirmed || len(confirmed.Crew) != 1 || confirmed.Crew[0].Member != kim || len(confirmed.Devices) != 0 {
		t.Fatalf("confirmed: %+v", confirmed)
	}
	jobs, tasks := a.planned(), a.taskList()
	if len(jobs) != 1 || jobs[0].Member != kim || !jobs[0].From.Equal(from) || !jobs[0].Until.Equal(until) || jobs[0].Place != "Halle 1" || jobs[0].Role != "Lichttechniker" || jobs[0].Project != *confirmed.ProjectID {
		t.Fatalf("assignment: %+v", jobs)
	}
	if len(tasks) != 1 || tasks[0]["due_date"] != "2099-05-01" || tasks[0]["due_time"] != "14:00" || tasks[0]["assignee_id"] != kim.String() ||
		tasks[0]["title"] != "Lichttechniker: "+secretName || !strings.Contains(tasks[0]["description"].(string), "Ort: Halle 1") {
		t.Fatalf("task: %+v", tasks)
	}
	quote := a.quotes[*confirmed.QuoteID]
	if len(quote.Items) != 1 || quote.Items[0].Quantity != 2 || quote.Items[0].UnitPrice != 30000 || quote.Items[0].Article.Kind != "" {
		t.Fatalf("quote: %+v", quote)
	}

	seen := b.until(id, "confirmed", status(StatusConfirmed))
	if len(seen.Crew) != 0 || seen.Terms.Place != "Halle 1" || *seen.Terms.total() != 60000 {
		t.Fatalf("borrower: %+v", seen)
	}

	// The second person follows later, without a word to the partner.
	// That the partner has received the answer does not outdate an open form.
	before := a.loan(id)
	a.until(id, "delivered", status(StatusConfirmed))
	line := before.Terms.Lines[0].ID
	both := []Placed{{Line: line, Member: kim}, {Line: line, Member: alex}}
	full, err := a.loans.Staff(t.Context(), a.caller, id, Input{Revision: before.Revision, Crew: &both})
	a.must(err)
	if len(full.Crew) != 2 || full.StateVersion != before.StateVersion || full.Crew[0] != before.Crew[0] || len(a.planned()) != 2 {
		t.Fatalf("second person: %+v", full)
	}
	for name, wrong := range map[string][]Placed{
		"twice":        {both[0], both[0]},
		"three":        {both[0], both[1], {Line: line, Member: uuid.New()}},
		"unknown line": {{Line: uuid.New(), Member: kim}},
		"stranger":     {{Line: line, Member: uuid.New()}},
	} {
		if _, err := a.loans.Staff(t.Context(), a.caller, id, Input{Revision: full.Revision, Crew: &wrong}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	// The period moves: assignments and tasks follow, the price is agreed anew.
	wish := seen.Terms
	wish.From, wish.Until, wish.Place = from.Add(time.Hour), until.Add(time.Hour), "Halle 2"
	wish.Lines = slices.Clone(wish.Lines)
	wish.Lines[0].Price = nil
	quoted, err := b.loans.Quote(t.Context(), b.tenant, id, wish)
	b.must(err)
	if quoted.Lines[0].Price != nil {
		t.Fatalf("price for another period: %+v", quoted)
	}
	wish.Lines[0].Price = price(32000)
	seen, err = b.loans.Act(t.Context(), b.caller, id, actionChange, Input{Revision: seen.Revision, Terms: &wish})
	b.must(err)
	asked := a.until(id, "change", func(l *Loan) bool { return l.Wish != nil })
	moved, err := a.loans.Confirm(t.Context(), a.caller, id, Input{Revision: asked.Revision})
	a.must(err)
	for _, job := range a.planned() {
		if !job.From.Equal(wish.From) || job.Place != "Halle 2" {
			t.Fatalf("not moved: %+v", job)
		}
	}
	tasks = a.taskList()
	if len(moved.Crew) != 2 || len(tasks) != 2 || tasks[0]["due_time"] != "15:00" || tasks[1]["due_time"] != "15:00" {
		t.Fatalf("tasks after the move: %+v", tasks)
	}
	b.until(id, "changed", func(l *Loan) bool { return l.Terms.Place == "Halle 2" && l.Wish == nil })

	// Nothing of all this left the installation of the lender.
	for _, f := range []*firm{a, b} {
		var sent string
		f.must(f.pool.QueryRow(t.Context(), `SELECT COALESCE(string_agg(outgoing::text,''),'') FROM federation_loans`).Scan(&sent))
		if sent == "" {
			t.Fatal("no message to look at")
		}
		noNames(t, f, sent, kim, alex)
	}
	raw, _ := json.Marshal(b.loan(id))
	noNames(t, b, string(raw), kim, alex)
	var stored string
	b.must(b.pool.QueryRow(t.Context(), `SELECT string_agg(l::text,'')||(SELECT string_agg(e::text,'') FROM federation_loan_events e) FROM federation_loans l`).Scan(&stored))
	noNames(t, b, stored, kim, alex)

	// The period is over: both sides close without anybody doing something.
	for _, f := range []*firm{a, b} {
		f.exec(`UPDATE federation_loans SET terms=jsonb_set(jsonb_set(terms,'{from}','"2020-01-01T00:00:00Z"'),'{until}','"2020-01-02T00:00:00Z"'),
			asked=COALESCE((SELECT jsonb_agg(jsonb_set(jsonb_set(x,'{from}','"2020-01-01T00:00:00Z"'),'{until}','"2020-01-02T00:00:00Z"')) FROM jsonb_array_elements(asked) x),'[]')`)
	}
	latest := b.loan(id)
	_, err = b.loans.Act(t.Context(), b.caller, id, actionWithdraw, Input{Revision: latest.Revision})
	refusedWith(t, err, "schon begonnen")
	a.exec(`UPDATE federation_loans SET due_at=NOW()`)
	b.until(id, "closed", status(StatusClosed))
	if closed := a.loan(id); closed.Status != StatusClosed || len(closed.Crew) != 2 || len(b.synced) != 0 {
		t.Fatalf("closed: %+v, stock %v", closed, b.synced)
	}
}

func noNames(t *testing.T, f *firm, text string, members ...uuid.UUID) {
	t.Helper()
	secrets := []string{secretName, "Vertraulich", "assignment"}
	for _, m := range members {
		secrets = append(secrets, m.String())
	}
	for _, secret := range secrets {
		if strings.Contains(text, secret) {
			t.Fatalf("%q must stay with the lender: %s", secret, text)
		}
	}
}

func TestStaffPriceBusyAndRelease(t *testing.T) {
	a, b, _ := pair(t)
	kim, alex := a.person(secretName), a.person("Alex Vertraulich")
	from, until := at(1, 12, 0), at(1, 20, 0)

	// Without a price the lender has to name one first.
	id := b.want("Tontechniker", 1, nil, from, until).ID
	_, err := a.send(id, kim)
	refusedWith(t, err, "kennt den Preis")
	open := a.loan(id)
	proposal := *open.Wish
	proposal.Lines = slices.Clone(proposal.Lines)
	proposal.Lines[0].Price = price(25000)
	_, err = a.loans.Propose(t.Context(), a.caller, id, Input{Revision: open.Revision, Terms: &proposal})
	a.must(err)
	offered := b.until(id, "proposal", func(l *Loan) bool { return l.Proposal != nil })
	if *offered.Proposal.Lines[0].Price != 25000 || offered.Proposal.Place != "Halle 1" {
		t.Fatalf("proposal: %+v", offered.Proposal)
	}
	_, err = b.loans.Act(t.Context(), b.caller, id, actionAgree, Input{Revision: offered.Revision})
	b.must(err)
	a.until(id, "agreed", func(l *Loan) bool { return l.Proposal == nil && l.Wish != nil && l.Wish.Lines[0].Seen != nil })
	_, err = a.send(id, kim)
	a.must(err)
	b.until(id, "confirmed", status(StatusConfirmed))

	// Kim is taken now; nothing is booked for the second request.
	second := b.want("Lichttechniker", 1, price(1), from.Add(time.Hour), until.Add(time.Hour)).ID
	_, err = a.send(second, kim)
	refusedWith(t, err, "nicht frei")
	if l := a.loan(second); l.ProjectID != nil || l.QuoteID != nil || len(a.planned()) != 1 {
		t.Fatalf("booked in spite of the conflict: %+v", l)
	}

	// The task cannot be saved: the rest stays and the next click completes it.
	a.mu.Lock()
	a.broken = "/api/v1/tasks"
	a.mu.Unlock()
	if _, err = a.send(second, alex); err == nil {
		t.Fatal("the failure must be reported")
	}
	if l := a.loan(second); l.Status != StatusRequested || len(l.Crew) != 1 || l.ProjectID == nil {
		t.Fatalf("interrupted: %+v", l)
	}
	a.mu.Lock()
	a.broken = ""
	a.mu.Unlock()
	_, err = a.send(second, alex)
	a.must(err)
	if len(a.planned()) != 2 || len(a.taskList()) != 2 {
		t.Fatalf("%d assignments, %d tasks", len(a.planned()), len(a.taskList()))
	}

	// Alex cannot come after all and is replaced; a new choice gets a new assignment.
	a.mu.Lock()
	for _, job := range a.assignments {
		if job.Member == alex {
			job.Status = "cancelled"
		}
	}
	a.mu.Unlock()
	l := a.loan(second)
	robin := a.person("Robin Vertraulich")
	replaced, err := a.loans.Staff(t.Context(), a.caller, second, Input{Revision: l.Revision, Crew: &[]Placed{{Line: l.Terms.Lines[0].ID, Member: robin}}})
	a.must(err)
	if len(replaced.Crew) != 1 || replaced.Crew[0].Member != robin || len(a.taskList()) != 2 {
		t.Fatalf("replaced: %+v", replaced)
	}

	// The borrower withdraws; releasing frees everybody.
	seen := b.until(second, "confirmed", status(StatusConfirmed))
	_, err = b.loans.Act(t.Context(), b.caller, second, actionWithdraw, Input{Revision: seen.Revision})
	b.must(err)
	gone := a.until(second, "withdrawn", status(StatusWithdrawn))
	if len(gone.Crew) != 1 {
		t.Fatalf("a person has to release: %+v", gone)
	}
	_, err = a.loans.Release(t.Context(), a.caller, second, Input{Revision: gone.Revision})
	a.must(err)
	first := a.loan(id)
	_, err = a.loans.Decline(t.Context(), a.caller, id, Input{Revision: first.Revision, Note: "Krank"}, true)
	a.must(err)
	if len(a.planned()) != 0 || len(a.taskList()) != 0 {
		t.Fatalf("left over: %v %v", a.planned(), a.taskList())
	}
	b.until(id, "cancelled", status(StatusDeclined))

	entries, _, err := b.loans.List(t.Context(), b.tenant, Filter{Page: 1, PerPage: 10})
	b.must(err)
	if len(entries) != 2 || !entries[0].Staff || !entries[1].Staff {
		t.Fatalf("list: %+v", entries)
	}
}

func TestStaffRequestsThatMakeNoSense(t *testing.T) {
	a, b, category := pair(t)
	spot := a.add(category, uuid.New(), "Spot", "1", 1)
	person := Line{Ref: Ref{kindStaff, uuid.New()}, Name: "Helfer", Unit: staffUnit, Quantity: 1, Pieces: 1}
	device := Line{Ref: Ref{"device", spot.ID}, Name: "Spot", Unit: "Stück", Quantity: 1, Pieces: 1}
	many, set := person, person
	many.Quantity, set.Pieces = maxStaff+1, 2
	for name, terms := range map[string]Terms{
		"mixed":            {Lines: []Line{person, device}},
		"mixed, reversed":  {Lines: []Line{device, person}},
		"too many":         {Lines: []Line{many}},
		"more than one":    {Lines: []Line{set}},
		"place for a spot": {Lines: []Line{device}, Place: "Halle 1"},
		"endless place":    {Lines: []Line{person}, Place: strings.Repeat("x", maxPlace+1)},
	} {
		terms.From, terms.Until = at(1, 8, 0), at(1, 9, 0)
		if terms.check() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// Without the partner module nobody can ask.
	a.mu.Lock()
	a.modules = &[]string{"warehouse"}
	a.mu.Unlock()
	id := b.want("Helfer", 1, nil, at(1, 8, 0), at(1, 9, 0)).ID
	if l := b.until(id, "declined", func(l *Loan) bool { return l.Status == StatusDeclined }); !strings.Contains(l.Answer, "keine Anfragen") {
		t.Fatalf("answer: %q", l.Answer)
	}
	if _, err := load(context.Background(), a.pool, a.tenant, id, false); err == nil {
		t.Fatal("stored without the module")
	}
}
