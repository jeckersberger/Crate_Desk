package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// Notices informiert eingeteilte Personen über ihre Einsätze.
type Notices struct {
	repo   domain.NoticeRepository
	sender notify.Sender
}

func NewNotices(repo domain.NoticeRepository, sender notify.Sender) *Notices {
	return &Notices{repo: repo, sender: sender}
}

// Assignments meldet neue und geänderte Einsätze. Nicht Zugestelltes bleibt vorgemerkt.
func (n *Notices) Assignments(ctx context.Context) error {
	open, err := n.repo.OpenNotices(ctx, time.Now().In(notify.Berlin).Format(time.DateOnly))
	if err != nil {
		return err
	}
	var failed error
	for _, notice := range open {
		if err := n.sender.Send(ctx, assignmentMessage(notice)); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		failed = errors.Join(failed, n.repo.NoticeSent(ctx, notice))
	}
	return failed
}

func assignmentMessage(notice domain.AssignmentNotice) notify.Message {
	title, text := "Neuer Einsatz", ""
	switch {
	case notice.Status == domain.AssignmentStatusCancelled:
		title = "Einsatz abgesagt"
	case notice.Status == domain.AssignmentStatusPlanned:
		text = " Bitte sagen Sie zu oder ab."
		if notice.Notice == domain.NoticeChanged {
			title = "Einsatz neu geplant"
		}
	case notice.Notice == domain.NoticeChanged:
		title = "Einsatz bestätigt"
	}
	return personal(notice, "crew_assignment", notify.ID("crew_assignment", notice.AssignmentID.String(), notice.At.UTC().Format(time.RFC3339Nano)),
		title, describe(notice)+period(notice)+"."+text)
}

// Reminders implements notify.Daily: am Tag vor dem Einsatz ein Hinweis je Person.
func (n *Notices) Reminders(ctx context.Context, day string) ([]notify.Message, error) {
	starting, err := n.repo.Starting(ctx, day)
	if err != nil {
		return nil, err
	}
	var messages []notify.Message
	for from := 0; from < len(starting); {
		first, to := starting[from], from
		var names []string
		unanswered := false
		for ; to < len(starting) && starting[to].UserID == first.UserID && starting[to].TenantID == first.TenantID; to++ {
			names = append(names, describe(starting[to]))
			unanswered = unanswered || starting[to].Status == domain.AssignmentStatusPlanned
		}
		title := "Morgen beginnt Ihr Einsatz"
		if len(names) > 1 {
			title = fmt.Sprintf("Morgen beginnen %d Einsätze", len(names))
		}
		text := germanDay(first.StartDate) + ": " + notify.List(names, 5) + "."
		if unanswered {
			text += " Ihre Zusage steht noch aus."
		}
		messages = append(messages, personal(first, "crew_reminder", notify.ID("crew_reminder", first.TenantID.String(), first.UserID.String(), day), title, text))
		from = to
	}
	return messages, nil
}

func describe(notice domain.AssignmentNotice) string {
	name := notice.ProjectName
	if name == "" {
		name = "Einsatz"
	}
	if notice.Role != "" {
		name += " (" + notice.Role + ")"
	}
	return name
}

func period(notice domain.AssignmentNotice) string {
	switch {
	case notice.StartsAt != nil && notice.EndsAt != nil:
		text := ", " + moment(*notice.StartsAt) + " bis " + moment(*notice.EndsAt) + " Uhr"
		if notice.Place != "" {
			text += ", Ort: " + notice.Place
		}
		return text
	case notice.StartDate == "" && notice.EndDate == "":
		return ", Termin noch offen"
	case notice.StartDate == "":
		return ", bis " + germanDay(notice.EndDate)
	case notice.EndDate == "" || notice.EndDate == notice.StartDate:
		return ", am " + germanDay(notice.StartDate)
	}
	return ", " + germanDay(notice.StartDate) + " bis " + germanDay(notice.EndDate)
}

func moment(t time.Time) string { return t.In(notify.Berlin).Format("02.01.2006 15:04") }

func germanDay(day string) string {
	parsed, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return parsed.Format("02.01.2006")
}

func personal(notice domain.AssignmentNotice, kind string, id uuid.UUID, title, text string) notify.Message {
	return notify.Message{ID: id, TenantID: notice.TenantID, UserID: &notice.UserID, Type: kind, Title: title, Text: text,
		ReferenceID: &notice.AssignmentID, ReferenceType: "crew_assignment"}
}
