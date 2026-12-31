package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestCalculateTax(t *testing.T) {
	for _, test := range []struct {
		amount, tip int64
		rate        int
		vat         int64
	}{
		{11900, 0, 1900, 1900},
		{1, 0, 1900, 0},
		{10000, 0, 1900, 1597}, // 1596,64
		{10700, 0, 700, 700},
		{5000, 0, 0, 0},
		{12900, 1000, 1900, 1900}, // Trinkgeld ohne Steuer
	} {
		e := Expense{Amount: test.amount, TipAmount: test.tip, VATRate: test.rate}
		e.CalculateTax()
		if e.VATAmount != test.vat || e.NetAmount+e.VATAmount != test.amount {
			t.Errorf("%+v: Steuer %d, Netto %d", test, e.VATAmount, e.NetAmount)
		}
	}
}

func TestStatusChanges(t *testing.T) {
	e := &Expense{Status: StatusPending}
	if e.Reopen() == nil || e.Reject(" ") == nil {
		t.Fatal("unzulässiger Wechsel erlaubt")
	}
	if err := e.Approve(uuid.New(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if e.CanEdit() == nil || e.Approve(uuid.New(), time.Now()) == nil || e.Reject("x") == nil {
		t.Fatal("freigegebener Beleg ist änderbar")
	}
	if e.Reopen() == nil || e.Cancel(uuid.New(), " ", time.Now()) == nil {
		t.Fatal("Freigabe zurückgenommen oder ohne Grund storniert")
	}
	if err := e.Cancel(uuid.New(), "Falscher Betrag", time.Now()); err != nil || e.Status != StatusCancelled || e.ApprovedBy == nil || e.CancelledAt == nil {
		t.Fatal("Storno fehlgeschlagen")
	}
	if e.CanEdit() == nil || e.Reopen() == nil || e.Approve(uuid.New(), time.Now()) == nil || e.Cancel(uuid.New(), "x", time.Now()) == nil {
		t.Fatal("stornierter Beleg ist änderbar")
	}
	e = &Expense{Status: StatusPending}
	if err := e.Reject("Doppelt"); err != nil || e.RejectionReason != "Doppelt" || e.Cancel(uuid.New(), "x", time.Now()) == nil {
		t.Fatal("Ablehnung fehlgeschlagen")
	}
	if err := e.Reopen(); err != nil || e.Status != StatusPending || e.RejectionReason != "" {
		t.Fatal("Ablehnung nicht zurückgenommen")
	}
}

func TestMarkPaid(t *testing.T) {
	e := &Expense{Status: StatusPending}
	if e.MarkPaid("2026-01-02") == nil {
		t.Fatal("offener Beleg als bezahlt gebucht")
	}
	e.Status = StatusApproved
	for _, date := range []string{"", "2026-02-30", "2099-01-01"} {
		if e.MarkPaid(date) == nil {
			t.Errorf("Zahltag %q angenommen", date)
		}
	}
	if err := e.MarkPaid(Today()); err != nil || e.PaidDate != Today() {
		t.Fatalf("Zahltag heute: %v", err)
	}
	if e.MarkPaid("2026-01-02") == nil {
		t.Fatal("Zahltag nachträglich geändert")
	}
}
