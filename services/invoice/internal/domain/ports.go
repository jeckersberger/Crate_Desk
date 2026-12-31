package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Repositories bündelt alle Datenzugriffe einer Verbindung oder Transaktion.
type Repositories struct {
	Invoices   InvoiceRepository
	Items      InvoiceItemRepository
	Sequences  NumberSequenceRepository
	Payments   PaymentRepository
	Quotes     QuoteRepository
	QuoteItems QuoteItemRepository
	Dunning    DunningRepository
	Bank       BankRepository
	Datev      DatevRepository
	Reports    ReportRepository
	Layouts    LayoutRepository
	Documents  DocumentRepository
	Deposits   DepositRepository
}

// Store gibt Datenzugriffe ohne oder innerhalb einer Transaktion aus.
type Store interface {
	Repos() Repositories
	InTx(ctx context.Context, fn func(Repositories) error) error
}

type InvoiceRepository interface {
	Create(ctx context.Context, invoice *Invoice) error
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Invoice, error)
	GetByIDForUpdate(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Invoice, error)
	List(ctx context.Context, tenantID uuid.UUID, filter InvoiceFilter) ([]*Invoice, int64, error)
	Update(ctx context.Context, invoice *Invoice) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	MarkSent(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	UpdateStatus(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, status string) error
	// UpdatePaid schreibt gezahlten Betrag, gewährtes Skonto und Status fort.
	UpdatePaid(ctx context.Context, invoice *Invoice) error
	// LockChain sperrt die Nummern- und Hashkette der Firma bis zum Transaktionsende.
	LockChain(ctx context.Context, tenantID uuid.UUID) error
	GetLastHash(ctx context.Context, tenantID uuid.UUID) (hash string, finalizedAt time.Time, err error)
	SumPartialPercentage(ctx context.Context, originalID uuid.UUID, tenantID uuid.UUID) (int, error)
	// ListLinked liefert alle nicht stornierten Belege eines Typs zu einem Ausgangsbeleg, auch Entwürfe.
	ListLinked(ctx context.Context, originalID uuid.UUID, tenantID uuid.UUID, invoiceType string) ([]*Invoice, error)
	// ListOpenAdvances liefert die Abschläge zum Auftrag oder zum selben Projekt und Kunden, die
	// noch in keiner anderen gültigen Schlussrechnung abgezogen sind.
	ListOpenAdvances(ctx context.Context, inv *Invoice) ([]*Invoice, error)
	// DeductedIn liefert die abgeschlossene Schlussrechnung, die den Beleg abzieht; sonst nil.
	DeductedIn(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Invoice, error)
	// ListRelated liefert alle Belege, die auf diesen verweisen oder auf die er verweist.
	ListRelated(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) ([]*Invoice, error)
	UpdateCredited(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, amount int64, status string) error
	Stats(ctx context.Context, tenantID uuid.UUID, filter StatsFilter) (*InvoiceStats, error)
	// EInvoiceXML liefert das beim Abschluss gespeicherte XML; leer, wenn es keines gibt.
	EInvoiceXML(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) ([]byte, error)
}

type InvoiceItemRepository interface {
	Create(ctx context.Context, item *InvoiceItem) error
	ListByInvoice(ctx context.Context, invoiceID uuid.UUID, tenantID uuid.UUID) ([]*InvoiceItem, error)
	Delete(ctx context.Context, id uuid.UUID, invoiceID uuid.UUID, tenantID uuid.UUID) error
	DeleteAllByInvoice(ctx context.Context, invoiceID uuid.UUID, tenantID uuid.UUID) error
}

type NumberSequenceRepository interface {
	NextNumber(ctx context.Context, tenantID uuid.UUID, prefix string, year int) (int64, error)
}

type PaymentRepository interface {
	Create(ctx context.Context, payment *Payment) error
	GetByID(ctx context.Context, id uuid.UUID, invoiceID uuid.UUID, tenantID uuid.UUID) (*Payment, error)
	ListByInvoice(ctx context.Context, invoiceID uuid.UUID, tenantID uuid.UUID) ([]*Payment, error)
	// ListByPeriod liefert alle Zahlungen nach Zahltag, Gegenbuchungen eingeschlossen.
	ListByPeriod(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*PaymentEntry, error)
}

type QuoteRepository interface {
	Create(ctx context.Context, q *Quote) error
	// FindByShopOrder sperrt die Bestellung bis zum Ende der Transaktion und liefert
	// das Angebot dazu oder nil.
	FindByShopOrder(ctx context.Context, tenantID, orderID uuid.UUID) (*Quote, error)
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Quote, error)
	GetByIDForUpdate(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Quote, error)
	GetByPublicToken(ctx context.Context, token string) (*Quote, error)
	List(ctx context.Context, tenantID uuid.UUID, filter QuoteFilter) ([]*Quote, int64, error)
	Update(ctx context.Context, q *Quote) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	// ExpireSent setzt versendete Angebote nach Ablauf der Gültigkeit auf "expired".
	ExpireSent(ctx context.Context, tenantID uuid.UUID, today string) error
	// Respond speichert die Kundenantwort genau einmal; false, wenn nicht mehr möglich.
	Respond(ctx context.Context, token, response, message, today string) (bool, error)
	ClearConversion(ctx context.Context, invoiceID uuid.UUID, tenantID uuid.UUID) error
}

type QuoteItemRepository interface {
	Create(ctx context.Context, item *QuoteItem) error
	ListByQuote(ctx context.Context, quoteID uuid.UUID, tenantID uuid.UUID) ([]*QuoteItem, error)
	Delete(ctx context.Context, id uuid.UUID, quoteID uuid.UUID, tenantID uuid.UUID) error
	DeleteAllByQuote(ctx context.Context, quoteID uuid.UUID, tenantID uuid.UUID) error
}

// DunningRepository defines persistence operations for Dunning (Mahnwesen).
type DunningRepository interface {
	Create(ctx context.Context, entry *DunningEntry) error
	GetForUpdate(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*DunningEntry, error)
	Update(ctx context.Context, entry *DunningEntry) error
	ListByInvoice(ctx context.Context, invoiceID uuid.UUID, tenantID uuid.UUID) ([]*DunningEntry, error)
	ListPending(ctx context.Context, tenantID uuid.UUID) ([]*DunningEntry, error)
	ListOverdue(ctx context.Context, tenantID uuid.UUID, today string) ([]*Invoice, error)
	GetConfig(ctx context.Context, tenantID uuid.UUID) (*DunningConfig, error)
	UpsertConfig(ctx context.Context, config *DunningConfig) error
}

// BankRepository defines persistence operations for bank transactions.
type BankRepository interface {
	// Create speichert eine Buchung; false, wenn sie bereits importiert wurde.
	Create(ctx context.Context, tx *BankTransaction) (bool, error)
	GetForUpdate(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*BankTransaction, error)
	List(ctx context.Context, tenantID uuid.UUID, matched *bool, limit int) ([]*BankTransaction, error)
	// ListBetween liefert die Buchungen der Buchungstage from bis to samt Fingerabdruck.
	ListBetween(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*BankTransaction, error)
	UpdateMatch(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, invoiceID *uuid.UUID, confidence string) error
}
