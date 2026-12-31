import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { addDays, formatMoney, formatPercent } from '../../services/finance'
import { invoicesApi, isClaim, isOpenInvoice, isOverdueInvoice, openAmount, shownStatus } from '../../services/invoices'
import { formatDateTime } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { INVOICE_PAYMENT_LABELS, INVOICE_TYPE_LABELS, type Invoice, type InvoicePayment } from '../../types/invoice'
import { DunningSection } from './DunningSection'
import { EInvoiceSection } from './EInvoiceSection'
import { documentLanguageName } from './documentLanguage'
import { Card, Fact, FinancePage, InvoiceBadge, invoiceTitle, ItemsTable, Loaded, showDay } from './financeViews'
import { InvoiceReadiness, useMissingDetails } from './InvoiceReadiness'
import { PartialDialog, PaymentDialog, PaymentReversalDialog, ReversalDialog } from './InvoiceDialogs'
import { CreditDialog, FinalDialog, FinalizeDialog, InvoiceTotals, RelatedInvoices, useAdvances, useRelated } from './LinkedInvoices'
import { useDownload, useFinanceAction } from './useFinanceAction'

type Dialog = 'finalize' | 'delete' | 'send' | 'payment' | 'reversal' | 'partial' | 'final' | 'credit' | null

/** Abgeschlossene Rechnungen zeigen den festgeschriebenen Hinweis, Entwürfe den voraussichtlichen. */
function taxHint(invoice: Invoice): string {
  if (invoice.tax_note) return invoice.tax_note
  if (invoice.kleinunternehmer) return 'Keine Umsatzsteuer nach § 19 UStG (Kleinunternehmer).'
  if (!invoice.is_reverse_charge) return ''
  return invoice.status === 'draft' ? 'Reverse Charge: Der Steuerhinweis richtet sich nach USt-IdNr. und Land des Kunden und wird beim Abschließen festgeschrieben.' : 'Steuerschuldnerschaft des Leistungsempfängers (Reverse Charge).'
}

const mailContent = { '': 'als PDF', zugferd: 'als ZUGFeRD-Rechnung (PDF mit eingebetteter XML)', xrechnung: 'als XRechnung (XML) mit einer PDF zum Lesen' } as const

function InvoiceActions({ invoice }: { invoice: Invoice }) {
  const navigate = useNavigate()
  const { admin, manage } = usePermissions()
  const [dialog, setDialog] = useState<Dialog>(null)
  const close = () => setDialog(null)
  const toInvoice = (next: Invoice) => { close(); navigate(`/invoices/${next.id}`) }
  const download = useDownload('PDF konnte nicht geladen werden')
  const remove = useFinanceAction({ run: () => invoicesApi.remove(invoice.id), done: 'Entwurf gelöscht', failed: 'Entwurf konnte nicht gelöscht werden', after: () => navigate('/invoices', { replace: true }) })
  const send = useFinanceAction({ run: () => invoicesApi.send(invoice.id), done: `Rechnung an ${invoice.customer_email} gesendet`, failed: 'Rechnung konnte nicht gesendet werden', after: close })
  const markSent = useFinanceAction({ run: () => invoicesApi.markSent(invoice.id), done: 'Rechnung als versendet vermerkt', failed: 'Versand konnte nicht vermerkt werden' })
  const draft = invoice.status === 'draft', isOpen = isOpenInvoice(invoice)
  const missing = useMissingDetails(invoice).data?.missing ?? []
  const advances = useAdvances(invoice).data ?? [], own = advances.filter(advance => advance.own)
  // Ein Entwurf mit Teil- oder Schlussrechnung ist nur noch deren Grundlage.
  const followed = (useRelated(invoice).data ?? []).filter(row => row.original_invoice_id === invoice.id && row.status !== 'cancelled').map(row => row.invoice_type)
  const base = invoice.invoice_type === 'invoice', settled = followed.includes('final')
  const button = (label: string, action: () => void, style = 'secondary', busy = false) => <button type="button" className={`btn btn--${style}`} disabled={busy} onClick={action}>{label}</button>
  return (
    <>
      {button('PDF herunterladen', () => download.mutate({ load: () => invoicesApi.pdf(invoice.id), name: `${invoice.invoice_number || 'Entwurf'}.pdf` }), 'secondary', download.isPending)}
      {manage && draft && <>
        {button('Bearbeiten', () => navigate(`/invoices/${invoice.id}/edit`))}
        {base && !settled && button('Teilrechnung', () => setDialog('partial'))}
        {base && !settled && own.length > 0 && button('Schlussrechnung', () => setDialog('final'), 'primary')}
        {admin && !invoice.invoice_number && button('Löschen', () => setDialog('delete'), 'danger')}
        {!(base && (settled || followed.includes('partial'))) && button('Abschließen', () => setDialog('finalize'), own.length > 0 ? 'secondary' : 'primary')}
      </>}
      {manage && !draft && invoice.status !== 'cancelled' && <>
        {invoice.status === 'finalized' && button('Als versendet vermerken', () => markSent.mutate(), 'secondary', markSent.isPending)}
        {invoice.customer_email && button('Per E-Mail senden', () => setDialog('send'))}
        {isOpen && button('Zahlung erfassen', () => setDialog('payment'), 'primary')}
        {isClaim(invoice) && invoice.total_gross > invoice.amount_credited && button('Gutschrift erstellen', () => setDialog('credit'))}
        {invoice.invoice_type !== 'reversal' && button('Stornieren', () => setDialog('reversal'), 'danger')}
      </>}
      {dialog === 'finalize' && <FinalizeDialog invoice={invoice} missing={missing} advances={advances} onClose={close} />}
      <ConfirmationDialog isOpen={dialog === 'delete'} title="Entwurf löschen" confirmLabel="Entwurf löschen" danger busy={remove.isPending} onClose={close} onConfirm={() => remove.mutate()}>
        Der Entwurf für {invoice.customer_name} wird endgültig gelöscht.
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={dialog === 'send'} title="Rechnung senden" confirmLabel="Jetzt senden" busy={send.isPending} onClose={close} onConfirm={() => send.mutate()}>
        {invoiceTitle(invoice)} wird {mailContent[invoice.e_invoice_format]} an {invoice.customer_email} gesendet.
      </ConfirmationDialog>
      {dialog === 'payment' && <PaymentDialog invoice={invoice} onClose={close} />}
      {dialog === 'reversal' && <ReversalDialog invoice={invoice} onClose={close} onDone={toInvoice} />}
      {dialog === 'final' && <FinalDialog invoice={invoice} advances={own} onClose={close} onDone={toInvoice} />}
      {dialog === 'credit' && <CreditDialog invoice={invoice} onClose={close} onDone={toInvoice} />}
      {dialog === 'partial' && <PartialDialog invoice={invoice} onClose={close} onDone={toInvoice} />}
    </>
  )
}

function InvoiceBody({ invoice }: { invoice: Invoice }) {
  const { manage } = usePermissions()
  const items = useQuery({ queryKey: ['finance', 'invoice-items', invoice.id], queryFn: () => invoicesApi.items(invoice.id) })
  const payments = useQuery({ queryKey: ['finance', 'payments', invoice.id], queryFn: () => invoicesApi.payments(invoice.id) })
  const [reversing, setReversing] = useState<InvoicePayment | null>(null)
  const claim = isClaim(invoice), overdue = isOverdueInvoice(invoice)
  return (
    <>
      <InvoiceReadiness invoice={invoice} />
      {invoice.status === 'cancelled' && invoice.reversal_invoice_id && <p className="finance-note">Diese Rechnung wurde storniert. <Link to={`/invoices/${invoice.reversal_invoice_id}`}>Stornorechnung öffnen</Link></p>}
      {invoice.status === 'cancelled' && invoice.amount_paid > 0 && <div className="module-alert">Auf diese stornierte Rechnung wurden {formatMoney(invoice.amount_paid)} gezahlt. Nach der Rückzahlung an den Kunden bitte bei der Zahlung „Rückzahlung vermerken“ wählen.</div>}
      {invoice.original_invoice_id && !['final', 'credit_note'].includes(invoice.invoice_type) && <p className="finance-note">{invoice.invoice_type === 'partial' ? `Teilrechnung über ${invoice.partial_percentage ?? 0} %. ` : `${invoice.cancellation_reason ? `Stornogrund: ${invoice.cancellation_reason}. ` : ''}`}<Link to={`/invoices/${invoice.original_invoice_id}`}>Ursprüngliche Rechnung öffnen</Link></p>}
      <div className="finance-columns">
        <div>
          <Card title="Positionen">
            <Loaded query={items} failed="Positionen konnten nicht geladen werden">
              {data => <><ItemsTable items={data} /><InvoiceTotals invoice={invoice} items={data}>
                {claim && invoice.status !== 'draft' && <><div><dt>Bezahlt</dt><dd>{formatMoney(invoice.amount_paid)}</dd></div>{invoice.amount_credited > 0 && <div><dt>Gutgeschrieben</dt><dd>{formatMoney(invoice.amount_credited)}</dd></div>}{invoice.amount_discounted > 0 && <div><dt>Skonto</dt><dd>{formatMoney(invoice.amount_discounted)}</dd></div>}{invoice.status !== 'cancelled' && <div><dt>Offen</dt><dd>{formatMoney(Math.max(openAmount(invoice), 0))}</dd></div>}</>}
              </InvoiceTotals></>}
            </Loaded>
            {taxHint(invoice) && <p className="module-hint">{taxHint(invoice)}</p>}
          </Card>
          {invoice.notes && <Card title="Hinweise"><p className="module-text">{invoice.notes}</p></Card>}
        </div>
        <div>
          <Card title="Angaben">
            <dl className="module-facts">
              <Fact label="Status"><InvoiceBadge status={shownStatus(invoice)} /></Fact>
              <Fact label="Art">{INVOICE_TYPE_LABELS[invoice.invoice_type]}</Fact>
              <Fact label="Sprache">{documentLanguageName(invoice.language)}</Fact>
              <Fact label="Rechnungsdatum">{showDay(invoice.invoice_date)}</Fact>
              <Fact label="Leistungsdatum">{showDay(invoice.performance_date)}</Fact>
              <Fact label="Fällig am">{showDay(invoice.due_date)}</Fact>
              {claim && invoice.cash_discount_pct > 0 && <Fact label="Skonto">{`${formatPercent(invoice.cash_discount_pct)} bis ${showDay(addDays(invoice.invoice_date, invoice.cash_discount_days))}`}</Fact>}
              {invoice.finalized_at && <Fact label="Abgeschlossen">{formatDateTime(invoice.finalized_at)}</Fact>}
              {invoice.sent_at && <Fact label="Versendet">{formatDateTime(invoice.sent_at)}</Fact>}
              {invoice.project_id && <Fact label="Projekt"><Link to={`/projects/${invoice.project_id}`}>Projekt öffnen</Link></Fact>}
              {invoice.quote_id && <Fact label="Angebot"><Link to={`/quotes/${invoice.quote_id}`}>Angebot öffnen</Link></Fact>}
            </dl>
          </Card>
          <RelatedInvoices invoice={invoice} />
          <Card title="Kunde">
            <div><strong>{invoice.customer_name}</strong><p className="module-text">{invoice.customer_address || 'Keine Anschrift hinterlegt'}</p></div>
            <dl className="module-facts">
              <Fact label="E-Mail">{invoice.customer_email || 'Nicht hinterlegt'}</Fact>
              {invoice.customer_vat_id && <Fact label="USt-IdNr.">{invoice.customer_vat_id}</Fact>}
            </dl>
          </Card>
          {invoice.invoice_type !== 'proforma' && <EInvoiceSection invoice={invoice} manage={manage} />}
          {claim && invoice.status !== 'draft' && (
            <Card title="Zahlungen">
              <Loaded query={payments} failed="Zahlungen konnten nicht geladen werden">
                {data => data.length === 0 ? <p className="module-hint">Noch keine Zahlung erfasst.</p> : (
                  <ul className="module-history">{data.map(payment => <li key={payment.id}><strong>{formatMoney(payment.amount)}</strong><span>{showDay(payment.payment_date)}, {INVOICE_PAYMENT_LABELS[payment.payment_method]}{payment.reverses_payment_id && ', Gegenbuchung'}{payment.reference && `, ${payment.reference}`}</span>
                    {payment.discount !== 0 && <span>{`Skonto ${formatMoney(payment.discount)}`}</span>}
                    {payment.reversed && <span>{invoice.status === 'cancelled' ? 'Ausgeglichen' : 'Storniert'}</span>}
                    {payment.payment_method === 'deposit' && payment.amount > 0 && !payment.reversed && <span>Stornieren im Projekt unter Kaution</span>}
                    {manage && payment.payment_method !== 'deposit' && payment.amount > 0 && !payment.reversed && <div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" onClick={() => setReversing(payment)}>{invoice.status === 'cancelled' ? 'Rückzahlung vermerken' : 'Zahlung stornieren'}</button></div>}
                  </li>)}</ul>
                )}
              </Loaded>
              {reversing && <PaymentReversalDialog invoice={invoice} payment={reversing} onClose={() => setReversing(null)} />}
            </Card>
          )}
          {claim && invoice.status !== 'draft' && <DunningSection invoiceId={invoice.id} title={invoiceTitle(invoice)} email={invoice.customer_email} overdue={overdue} manage={manage} />}
        </div>
      </div>
    </>
  )
}

function InvoiceDetail() {
  const { id = '' } = useParams()
  const invoice = useQuery({ queryKey: ['finance', 'invoice', id], queryFn: () => invoicesApi.get(id) })
  const data = invoice.data
  return (
    <FinancePage title={data ? invoiceTitle(data) : 'Rechnung'} nav={false} hint={<Link to="/invoices">← Alle Rechnungen</Link>} actions={data && <InvoiceActions key={data.id} invoice={data} />}>
      <Loaded query={invoice} failed="Rechnung konnte nicht geladen werden">{loaded => <InvoiceBody invoice={loaded} />}</Loaded>
    </FinancePage>
  )
}

export default InvoiceDetail
