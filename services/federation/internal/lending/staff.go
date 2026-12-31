package lending

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

// kindStaff marks a position that asks for people. Such a request runs like a
// loan, but the lender plans own people instead of reserving devices. Who they
// are stays with the lender: messages contain only activity, number, period,
// place and price.
const kindStaff = "staff"

const staffUnit = "Person"

func (t *Terms) staff() bool { return len(t.Lines) > 0 && t.Lines[0].Kind == kindStaff }

// Placed is an own person planned for one place of a position. Only ids are
// kept; the crew-service knows the names.
type Placed struct {
	Line       uuid.UUID `json:"line_id"`
	Member     uuid.UUID `json:"member_id"`
	Assignment uuid.UUID `json:"assignment_id"`
	Task       uuid.UUID `json:"task_id"`
}

func (p Placed) same(o Placed) bool { return p.Line == o.Line && p.Member == o.Member }

// staffTerms takes over what the borrower asks for. There is no price list for
// people: the borrower names a price or the lender has to propose one.
func (s *Service) staffTerms(ctx context.Context, tenant uuid.UUID, wanted Terms) (*Terms, error) {
	on, err := s.modules.on(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if !on {
		return nil, peer.Reject("Diese Firma nimmt derzeit keine Anfragen von Partnern an.")
	}
	wanted.Lines, wanted.Version = slices.Clone(wanted.Lines), 0
	for i := range wanted.Lines {
		wanted.Lines[i].Unit = staffUnit
	}
	wanted.agreedPrices()
	return &wanted, nil
}

// person is an active member of the own crew and whether it has time.
type person struct {
	ID     uuid.UUID  `json:"id"`
	UserID *uuid.UUID `json:"user_id"`
	Name   string     `json:"name"`
	Busy   string     `json:"busy"`
}

// staffing is a checked choice of people for the terms of a loan.
type staffing struct {
	terms  Terms
	chosen []Placed
	gone   []Placed
	people map[uuid.UUID]person
	moved  bool
}

// choose checks who shall go before anything is booked. Without a choice the
// people already planned stay, as far as there is still a place for them.
func (s *Service) choose(ctx context.Context, caller Caller, loan *Loan, terms Terms, wanted *[]Placed) (*staffing, error) {
	plan := &staffing{terms: terms, people: map[uuid.UUID]person{}, moved: !terms.samePeriod(loan.Terms) || terms.Place != loan.Terms.Place}
	kept := []Placed{}
	if loan.ProjectID != nil && len(loan.Crew) > 0 {
		var assignments []struct {
			ID     uuid.UUID `json:"id"`
			Status string    `json:"status"`
		}
		if _, err := s.services.Crew.Get(ctx, "/api/v1/crew-assignments?project_id="+loan.ProjectID.String(), caller.Authorization, &assignments); err != nil {
			return nil, err
		}
		active := map[uuid.UUID]bool{}
		for _, a := range assignments {
			active[a.ID] = a.Status != "cancelled"
		}
		for _, p := range loan.Crew { // whoever declined needs a new assignment
			if active[p.Assignment] {
				kept = append(kept, p)
			}
		}
	}
	choice := kept
	if wanted != nil {
		choice = *wanted
	}
	places, taken := map[uuid.UUID]int{}, map[uuid.UUID]bool{}
	for _, p := range choice {
		line := terms.line(Ref{kindStaff, p.Line})
		if line == nil || places[p.Line] >= line.Quantity {
			if wanted == nil {
				continue
			}
			return nil, bad("Es sind mehr Personen eingeteilt als angefragt.")
		}
		if taken[p.Member] {
			return nil, bad("Bitte jede Person nur einmal einteilen.")
		}
		places[p.Line]++
		taken[p.Member] = true
		if i := slices.IndexFunc(kept, p.same); i >= 0 {
			p = kept[i]
		} else {
			p.Assignment, p.Task = uuid.Nil, uuid.Nil
		}
		plan.chosen = append(plan.chosen, p)
	}
	for _, p := range loan.Crew {
		if !slices.Contains(plan.chosen, p) {
			plan.gone = append(plan.gone, p)
		}
	}
	if len(plan.chosen) == 0 {
		return plan, nil
	}
	query := url.Values{"from": {terms.From.Format(time.RFC3339)}, "until": {terms.Until.Format(time.RFC3339)}}
	if loan.ProjectID != nil {
		query.Set("except_project", loan.ProjectID.String())
	}
	var people []person
	if _, err := s.services.Crew.Get(ctx, "/api/v1/crew/free?"+query.Encode(), caller.Authorization, &people); err != nil {
		return nil, err
	}
	for _, p := range people {
		plan.people[p.ID] = p
	}
	busy := []string{}
	for _, p := range plan.chosen {
		if p.Assignment != uuid.Nil && !plan.moved {
			continue
		}
		who, known := plan.people[p.Member]
		if !known {
			return nil, bad("Eine gewählte Person gibt es nicht mehr. Bitte neu auswählen.")
		}
		if who.Busy != "" {
			busy = append(busy, who.Name)
		}
	}
	if len(busy) > 0 {
		return nil, conflict("In diesem Zeitraum nicht frei: %s. Bitte jemand anderen einteilen.", notify.List(busy, 5))
	}
	return plan, nil
}

// place books what choose has checked. After a failure the loan contains what
// was reached; it has to be saved, so that repeating it continues there.
func (s *Service) place(ctx context.Context, caller Caller, loan *Loan, plan *staffing) error {
	if err := s.unplace(ctx, caller, loan, plan.gone); err != nil {
		return err
	}
	period := map[string]any{"starts_at": plan.terms.From.Format(time.RFC3339), "ends_at": plan.terms.Until.Format(time.RFC3339), "place": plan.terms.Place}
	for _, p := range plan.chosen {
		path := "/api/v1/crew/" + p.Member.String() + "/assignments"
		line := plan.terms.line(Ref{kindStaff, p.Line})
		if p.Assignment == uuid.Nil {
			p.Assignment = uuid.New()
			// Remembered before the answer is known; choose sorts out what did not come about.
			loan.Crew = append(loan.Crew, p)
			body := map[string]any{"id": p.Assignment, "project_id": loan.ProjectID, "role": line.Name}
			for name, value := range period {
				body[name] = value
			}
			if err := s.services.Crew.Post(ctx, path, caller.Authorization, body, nil); err != nil {
				return err
			}
		} else if plan.moved {
			if err := s.services.Crew.Put(ctx, path+"/"+p.Assignment.String()+"/times", caller.Authorization, period, nil); err != nil {
				return err
			}
			if err := s.dropTask(ctx, caller, p.Task); err != nil {
				return err
			}
			p.Task = uuid.Nil
		}
		at := slices.IndexFunc(loan.Crew, p.same)
		if p.Task == uuid.Nil {
			loan.Crew[at].Task = uuid.Nil
			// The same task again after a failure, another one after a move.
			p.Task = uuid.NewSHA1(p.Assignment, []byte(fmt.Sprint("task", plan.terms.From.Unix(), plan.terms.Until.Unix(), plan.terms.Place)))
			if err := s.task(ctx, caller, loan, plan, *line, p); err != nil {
				return err
			}
		}
		loan.Crew[at] = p
	}
	return nil
}

// task tells the person what to do, where and when.
func (s *Service) task(ctx context.Context, caller Caller, loan *Loan, plan *staffing, line Line, p Placed) error {
	who, start := plan.people[p.Member], plan.terms.From.In(notify.Berlin)
	text := []string{"Einsatz für " + loan.PartnerName, plan.terms.period()}
	if plan.terms.Place != "" {
		text = append(text, "Ort: "+plan.terms.Place)
	}
	body := map[string]any{"id": p.Task, "title": clip(line.Name+": "+who.Name, 200), "description": strings.Join(append(text, "Eingeteilt: "+who.Name), "\n"),
		"status": "open", "priority": "normal", "due_date": start.Format(time.DateOnly), "due_time": start.Format("15:04"), "project_id": loan.ProjectID, "assignee_id": who.UserID}
	err := s.services.Project.Post(ctx, "/api/v1/tasks", caller.Authorization, body, nil)
	if who.UserID != nil && isStatus(err, 400) { // the account is locked, the person may still come
		body["assignee_id"] = nil
		err = s.services.Project.Post(ctx, "/api/v1/tasks", caller.Authorization, body, nil)
	}
	return err
}

func (s *Service) dropTask(ctx context.Context, caller Caller, id uuid.UUID) error {
	if id == uuid.Nil {
		return nil
	}
	err := s.services.Project.Delete(ctx, "/api/v1/tasks/"+id.String(), caller.Authorization)
	if isStatus(err, 404) {
		return nil
	}
	return err
}

// unplace cancels assignments and removes their tasks.
func (s *Service) unplace(ctx context.Context, caller Caller, loan *Loan, gone []Placed) error {
	for _, p := range slices.Clone(gone) {
		path := "/api/v1/crew/" + p.Member.String() + "/assignments/" + p.Assignment.String() + "/status"
		err := s.services.Crew.Put(ctx, path, caller.Authorization, map[string]string{"status": "cancelled"}, nil)
		if err != nil && !isStatus(err, 404) && !isStatus(err, 409) { // already declined or finished
			return err
		}
		if err := s.dropTask(ctx, caller, p.Task); err != nil {
			return err
		}
		loan.Crew = slices.DeleteFunc(loan.Crew, func(other Placed) bool { return other.Assignment == p.Assignment })
	}
	return nil
}

// Staff changes who goes. The partner is not told, for them nothing changes.
func (s *Service) Staff(ctx context.Context, caller Caller, id uuid.UUID, in Input) (*Loan, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ConfirmBudget)
	defer cancel()
	var refused error
	loan, err := s.change(ctx, caller, id, in, roleLender, func(tx pgx.Tx, loan *Loan) error {
		if !loan.Terms.staff() || loan.Status != StatusConfirmed || loan.ProjectID == nil || in.Crew == nil {
			return errNotNow
		}
		plan, err := s.choose(ctx, caller, loan, loan.Terms, in.Crew)
		if err != nil {
			return err
		}
		if refused = s.place(ctx, caller, loan, plan); refused == nil {
			if err := record(ctx, tx, loan, caller.Name, fmt.Sprintf("Einteilung geändert: %d von %d", len(loan.Crew), loan.Terms.pieces()), "", ""); err != nil {
				return err
			}
		}
		return save(ctx, tx, loan)
	})
	if err == nil {
		err = refused
	}
	return loan, err
}

// over closes a staff request once its period has passed.
func (s *Service) over(ctx context.Context, seen *Loan) error {
	return database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		loan, err := load(ctx, tx, seen.TenantID, seen.ID, true)
		if err != nil || loan.Revision != seen.Revision {
			return err // changed in the meantime; it is due again soon
		}
		now, end := time.Now(), loan.Terms.Until
		if loan.final() {
			_, err = tx.Exec(ctx, `UPDATE federation_loans SET due_at=NULL WHERE tenant_id=$1 AND id=$2`, loan.TenantID, loan.ID)
			return wrap("watch", err)
		}
		if now.Before(end) {
			_, err = tx.Exec(ctx, `UPDATE federation_loans SET due_at=$3 WHERE tenant_id=$1 AND id=$2`, loan.TenantID, loan.ID, end)
			return wrap("watch", err)
		}
		loan.Status, loan.Wish, loan.Proposal, loan.ClosedAt, loan.DueAt = StatusClosed, nil, nil, &now, nil
		if err := record(ctx, tx, loan, "", "Einsatz beendet", "", ""); err != nil {
			return err
		}
		return s.report(ctx, tx, loan, eventProgress, "")
	})
}
