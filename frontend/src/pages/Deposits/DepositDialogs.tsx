import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { depositsApi } from '../../services/deposits'
import { formatMoney, moneyInput, parseMoney, today } from '../../services/finance'
import { invoicesApi, isOpenInvoice, openAmount } from '../../services/invoices'
import { wireError } from '../../services/moduleWire'
import type { Deposit, DepositKind, DepositMovement } from '../../types/deposit'
import { PAYMENT_METHOD_LABELS, type Invoice, type PaymentMethod } from '../../types/invoice'
import { showDay } from '../Invoices/financeViews'
import { DialogForm } from '../Invoices/InvoiceDialogs'
import { useFinanceAction } from '../Invoices/useFinanceAction'

const REFRESH = ['project-state']
const amountProblem = (cents: number | null, max: number, exceeded: string) => cents === null || cents <= 0 ? 'Bitte einen gültigen Betrag eingeben.' : cents > max ? exceeded : ''

/** Vereinbart eine Kaution oder ändert Betrag und Vermerk. */
export function AgreementDialog({ projectId, deposit, proposal, onClose }: { projectId: string; deposit: Deposit | null; proposal: number; onClose: () => void }) {
  const start = deposit?.amount ?? proposal
  const [amount, setAmount] = useState(start ? moneyInput(start) : ''), [note, setNote] = useState(deposit?.note ?? '')
  const cents = parseMoney(amount)
  const save = useFinanceAction({
    run: (value: number) => deposit ? depositsApi.update(deposit.id, value, note.trim()) : depositsApi.create(projectId, value, note.trim()),
    done: result => `Kaution über ${formatMoney(result.amount)} gespeichert`, failed: 'Kaution konnte nicht gespeichert werden', after: onClose, refresh: REFRESH,
  })
  const problem = cents === null || cents <= 0 ? 'Bitte einen gültigen Betrag eingeben.' : deposit && cents < deposit.received ? `Es sind bereits ${formatMoney(deposit.received)} eingegangen; weniger lässt sich nicht vereinbaren.` : ''
  return (
    <DialogForm title={deposit ? 'Kaution ändern' : 'Kaution vereinbaren'} problem={problem} label="Kaution speichern" busy={save.isPending} onClose={onClose} onSubmit={() => save.mutate(cents ?? 0)}>
      {!deposit && proposal > 0 && <p className="module-hint">Der Betrag stammt aus dem Angebot zu diesem Projekt.</p>}
      <Input id="deposit-amount" label="Betrag (€) *" inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />
      <TextArea id="deposit-note" label="Vermerk" rows={2} maxLength={500} value={note} onChange={event => setNote(event.target.value)} />
    </DialogForm>
  )
}

/** Offene Rechnungen zum Projekt und zum Kunden; mit anderen lässt sich nicht verrechnen. */
async function openInvoices(deposit: Deposit): Promise<Invoice[]> {
  const pages = await Promise.all([
    invoicesApi.list({ project_id: deposit.project_id, status: 'open' }, 1, 100),
    ...(deposit.customer_id ? [invoicesApi.list({ customer_id: deposit.customer_id, status: 'open' }, 1, 100)] : []),
  ])
  return [...new Map(pages.flatMap(page => page.items).filter(isOpenInvoice).map(invoice => [invoice.id, invoice])).values()]
}

const TEXTS: Record<DepositKind, { title: string; hint: string; label: string; done: string }> = {
  received: { title: 'Kaution erhalten', hint: 'Hält fest, dass der Kunde die Kaution bezahlt hat.', label: 'Eingang buchen', done: 'Eingang der Kaution gebucht' },
  returned: { title: 'Kaution zurückzahlen', hint: 'Hält die Rückzahlung fest. Das Geld überweisen oder übergeben Sie selbst.', label: 'Rückzahlung buchen', done: 'Rückzahlung gebucht' },
  retained: { title: 'Kaution einbehalten', hint: 'Der Betrag bleibt endgültig bei Ihnen und zählt ab diesem Tag als Einnahme. Bei Schäden ist eine Rechnung mit Verrechnung oft die sauberere Lösung; im Zweifel bitte die Steuerberatung fragen.', label: 'Einbehalt buchen', done: 'Einbehalt gebucht' },
  offset: { title: 'Mit Rechnung verrechnen', hint: 'Der Betrag wird als Zahlung auf der Rechnung gebucht und zählt ab diesem Tag als Einnahme.', label: 'Verrechnung buchen', done: 'Kaution verrechnet' },
}

export function MovementDialog({ deposit, kind, onClose }: { deposit: Deposit; kind: DepositKind; onClose: () => void }) {
  const texts = TEXTS[kind], incoming = kind === 'received', pays = incoming || kind === 'returned'
  const limit = incoming ? deposit.amount - deposit.received : deposit.held
  const [amount, setAmount] = useState(moneyInput(limit)), [date, setDate] = useState(today()), [method, setMethod] = useState<PaymentMethod>('bank_transfer'), [reason, setReason] = useState(''), [invoiceId, setInvoiceId] = useState('')
  const invoices = useQuery({ queryKey: ['finance', 'deposit-invoices', deposit.id], queryFn: () => openInvoices(deposit), enabled: kind === 'offset' })
  const invoice = invoices.data?.find(row => row.id === invoiceId), cents = parseMoney(amount)
  const save = useFinanceAction({
    run: (value: number) => depositsApi.move(deposit.id, { kind, amount: value, date, reason: reason.trim(), ...(pays ? { method } : {}), ...(kind === 'offset' ? { invoice_id: invoiceId } : {}) }),
    done: texts.done, failed: 'Buchung nicht möglich', after: onClose, refresh: REFRESH,
  })
  const choose = (id: string) => {
    const chosen = invoices.data?.find(row => row.id === id)
    setInvoiceId(id)
    if (chosen) setAmount(moneyInput(Math.min(deposit.held, openAmount(chosen))))
  }
  const problem = (kind === 'offset' && !invoice ? 'Bitte die Rechnung auswählen.' : '')
    || amountProblem(cents, limit, incoming ? `Von der vereinbarten Kaution fehlen nur noch ${formatMoney(limit)}.` : `Verwahrt sind nur noch ${formatMoney(limit)}.`)
    || (invoice && cents !== null && cents > openAmount(invoice) ? `Auf der Rechnung sind nur noch ${formatMoney(openAmount(invoice))} offen.` : '')
    || (!date || date > today() ? 'Bitte das Datum angeben; es darf nicht in der Zukunft liegen.' : '')
    || (kind === 'retained' && !reason.trim() ? 'Bitte den Grund für den Einbehalt angeben.' : '')
  return (
    <DialogForm title={texts.title} problem={problem} label={texts.label} busy={save.isPending} onClose={onClose} onSubmit={() => save.mutate(cents ?? 0)}>
      <p className="module-hint">{texts.hint}</p>
      {kind === 'offset' && (invoices.error ? <div className="module-alert" role="alert">{wireError(invoices.error)}</div>
        : invoices.data?.length === 0 ? <div className="module-alert">Zu diesem Projekt und Kunden gibt es keine offene Rechnung. Bitte zuerst eine Rechnung abschließen.</div>
          : <Select id="deposit-invoice" label="Rechnung *" value={invoiceId} disabled={invoices.isPending} onChange={event => choose(event.target.value)}
              options={[{ value: '', label: invoices.isPending ? 'Wird geladen…' : 'Bitte wählen' }, ...(invoices.data ?? []).map(row => ({ value: row.id, label: `${row.invoice_number}, offen ${formatMoney(openAmount(row))}` }))]} />)}
      <div className="module-grid">
        <Input id="deposit-move-amount" label="Betrag (€) *" inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />
        <Input id="deposit-move-date" label="Datum *" type="date" max={today()} value={date} onChange={event => setDate(event.target.value)} />
        {pays && <Select id="deposit-move-method" label="Zahlungsart" value={method} options={Object.entries(PAYMENT_METHOD_LABELS).map(([value, label]) => ({ value, label }))} onChange={event => setMethod(event.target.value as PaymentMethod)} />}
      </div>
      <Input id="deposit-move-reason" label={kind === 'retained' ? 'Grund *' : 'Vermerk'} maxLength={500} value={reason} onChange={event => setReason(event.target.value)} />
    </DialogForm>
  )
}

/** Nimmt eine Buchung durch eine Gegenbuchung zurück; gelöscht wird nichts. */
export function MovementReversalDialog({ deposit, movement, onClose }: { deposit: Deposit; movement: DepositMovement; onClose: () => void }) {
  const [reason, setReason] = useState('')
  const reverse = useFinanceAction({ run: () => depositsApi.reverse(deposit.id, movement.id, reason.trim()), done: 'Buchung storniert', failed: 'Buchung konnte nicht storniert werden', after: onClose, refresh: REFRESH })
  return (
    <DialogForm title="Buchung stornieren" problem={reason.trim() ? '' : 'Bitte den Grund angeben.'} label="Buchung endgültig stornieren" danger busy={reverse.isPending} onClose={onClose} onSubmit={() => reverse.mutate()}>
      <p>{`Zur Buchung über ${formatMoney(movement.amount)} vom ${showDay(movement.date)} entsteht eine Gegenbuchung; beide bleiben sichtbar.`}{movement.kind === 'offset' && ' Auch die Zahlung auf der Rechnung wird zurückgenommen.'}</p>
      <TextArea id="deposit-reversal-reason" label="Grund *" rows={3} maxLength={500} value={reason} onChange={event => setReason(event.target.value)} />
    </DialogForm>
  )
}
