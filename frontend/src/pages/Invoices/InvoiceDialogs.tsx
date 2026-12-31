import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { formatMoney, moneyInput, parseMoney, today } from '../../services/finance'
import { cashDiscount, invoicesApi, openAmount } from '../../services/invoices'
import { PAYMENT_METHOD_LABELS, type Invoice, type InvoicePayment, type PaymentMethod } from '../../types/invoice'
import { invoiceTitle, showDay } from './financeViews'
import { useFinanceAction } from './useFinanceAction'

interface DialogProps { invoice: Invoice; onClose: () => void }
interface FrameProps { title: string; problem: string; label: string; busy: boolean; danger?: boolean; onClose: () => void; onSubmit: () => void; children: React.ReactNode }

export function DialogForm({ title, problem, label, busy, danger, onClose, onSubmit, children }: FrameProps) {
  const [tried, setTried] = useState(false)
  return (
    <Modal isOpen onClose={busy ? () => undefined : onClose} title={title}>
      <form className="module-ui" noValidate onSubmit={event => { event.preventDefault(); setTried(true); if (!problem) onSubmit() }}>
        {children}
        {tried && problem && <div className="module-alert" role="alert">{problem}</div>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={busy}>Abbrechen</button>
          <button type="submit" className={`btn ${danger ? 'btn--danger' : 'btn--primary'}`} disabled={busy}>{busy ? 'Wird gespeichert…' : label}</button>
        </div>
      </form>
    </Modal>
  )
}

export function PaymentDialog({ invoice, onClose }: DialogProps) {
  const open = openAmount(invoice), offer = cashDiscount(invoice)
  const [amount, setAmount] = useState(moneyInput(open)), [date, setDate] = useState(today()), [method, setMethod] = useState<PaymentMethod>('bank_transfer'), [reference, setReference] = useState('')
  // Innerhalb der Frist ist der Abzug vorgewählt, bis jemand selbst entscheidet.
  const [chosen, setChosen] = useState<boolean | null>(null)
  const inTime = offer !== null && date !== '' && date <= offer.until, granted = offer !== null && (chosen ?? inTime), discount = granted && offer ? offer.amount : 0
  const shown = granted ? moneyInput(open - discount) : amount, cents = parseMoney(shown)
  const save = useFinanceAction({
    run: (value: number) => invoicesApi.addPayment(invoice.id, { amount: value, payment_date: date, payment_method: method, reference: reference.trim(), ...(discount ? { discount } : {}) }),
    done: payment => payment.discount ? `Zahlung über ${formatMoney(payment.amount)} mit ${formatMoney(payment.discount)} Skonto erfasst` : `Zahlung über ${formatMoney(payment.amount)} erfasst`, failed: 'Zahlung konnte nicht erfasst werden', after: onClose,
  })
  const problem = cents === null || cents <= 0 ? 'Bitte einen gültigen Betrag eingeben.' : cents > open ? `Es sind nur noch ${formatMoney(open)} offen.` : !date ? 'Bitte das Zahlungsdatum angeben.' : ''
  return (
    <DialogForm title="Zahlung erfassen" problem={problem} label="Zahlung speichern" busy={save.isPending} onClose={onClose} onSubmit={() => save.mutate(cents ?? 0)}>
      <p className="module-hint">{invoiceTitle(invoice)}, offen {formatMoney(open)}</p>
      {offer && <label className="finance-check"><input type="checkbox" checked={granted} onChange={event => setChosen(event.target.checked)} />{`Skonto von ${formatMoney(offer.amount)} abziehen (vereinbart bis ${showDay(offer.until)})`}</label>}
      {granted && !inTime && <div className="module-alert">Die Skontofrist war am Zahlungstag schon abgelaufen. Den Abzug anzuerkennen ist Ihre Entscheidung.</div>}
      <div className="module-grid">
        <Input id="payment-amount" label="Betrag (€) *" inputMode="decimal" disabled={granted} value={shown} onChange={event => setAmount(event.target.value)} />
        <Input id="payment-date" label="Zahlungsdatum *" type="date" value={date} onChange={event => setDate(event.target.value)} />
        <Select id="payment-method" label="Zahlungsart" value={method} options={Object.entries(PAYMENT_METHOD_LABELS).map(([value, label]) => ({ value, label }))} onChange={event => setMethod(event.target.value as PaymentMethod)} />
        <Input id="payment-reference" label="Referenz" maxLength={200} value={reference} onChange={event => setReference(event.target.value)} />
      </div>
    </DialogForm>
  )
}

/** Bei stornierten Rechnungen ist die Gegenbuchung die Rückzahlung, sonst eine Korrektur. */
export function PaymentReversalDialog({ invoice, payment, onClose }: DialogProps & { payment: InvoicePayment }) {
  const refund = invoice.status === 'cancelled'
  const [reason, setReason] = useState(''), [refundDate, setRefundDate] = useState(today)
  const problem = !reason.trim() ? refund ? 'Bitte angeben, wie zurückgezahlt wurde.' : 'Bitte den Grund angeben.'
    : refund && (!refundDate || refundDate > today() || refundDate < payment.payment_date) ? 'Bitte den Tag der Rückzahlung angeben: nicht vor der Zahlung und nicht in der Zukunft.' : ''
  const reverse = useFinanceAction({ run: () => invoicesApi.reversePayment(invoice.id, payment.id, reason.trim(), refund ? refundDate : ''), done: refund ? 'Rückzahlung vermerkt' : 'Zahlung storniert', failed: refund ? 'Rückzahlung konnte nicht vermerkt werden' : 'Zahlung konnte nicht storniert werden', after: onClose })
  return (
    <DialogForm title={refund ? 'Rückzahlung vermerken' : 'Zahlung stornieren'} problem={problem} label={refund ? 'Rückzahlung vermerken' : 'Zahlung endgültig stornieren'} danger={!refund} busy={reverse.isPending} onClose={onClose} onSubmit={() => reverse.mutate()}>
      <p>{refund
        ? `Zur Zahlung über ${formatMoney(payment.amount)} vom ${showDay(payment.payment_date)} wird eine Rückzahlung in gleicher Höhe vermerkt. Das Geld überweisen Sie selbst.`
        : `Zur Zahlung über ${formatMoney(payment.amount)} vom ${showDay(payment.payment_date)} entsteht eine Gegenbuchung. Der Betrag ist danach wieder offen, beide Buchungen bleiben sichtbar.`}</p>
      {refund && <Input id="payment-refund-date" type="date" label="Zurückgezahlt am *" min={payment.payment_date} max={today()} value={refundDate} onChange={event => setRefundDate(event.target.value)} />}
      <TextArea id="payment-reversal-reason" label={refund ? 'Vermerk *' : 'Grund *'} rows={3} maxLength={200} value={reason} onChange={event => setReason(event.target.value)} />
    </DialogForm>
  )
}

export function ReversalDialog({ invoice, onClose, onDone }: DialogProps & { onDone: (reversal: Invoice) => void }) {
  const [reason, setReason] = useState('')
  const reverse = useFinanceAction({ run: () => invoicesApi.reverse(invoice.id, reason.trim()), done: reversal => `Stornorechnung ${reversal.invoice_number} erstellt`, failed: 'Storno fehlgeschlagen', after: onDone })
  return (
    <DialogForm title={`${invoiceTitle(invoice)} stornieren`} problem={reason.trim() ? '' : 'Bitte den Grund angeben.'} label="Endgültig stornieren" danger busy={reverse.isPending} onClose={onClose} onSubmit={() => reverse.mutate()}>
      <p>Es entsteht eine Stornorechnung über {formatMoney(-invoice.total_gross)} mit eigener Nummer. Das lässt sich nicht rückgängig machen.</p>
      {invoice.amount_paid > 0 && <div className="module-alert">Auf diese Rechnung wurden {formatMoney(invoice.amount_paid)} gezahlt. Eine Rückzahlung an den Kunden muss gesondert erfolgen.</div>}
      <TextArea id="reversal-reason" label="Grund *" rows={3} maxLength={500} value={reason} onChange={event => setReason(event.target.value)} />
    </DialogForm>
  )
}

export function PartialDialog({ invoice, onClose, onDone }: DialogProps & { onDone: (partial: Invoice) => void }) {
  const [percentage, setPercentage] = useState('50')
  const value = /^\d{1,3}$/.test(percentage.trim()) ? Number(percentage) : 0
  const create = useFinanceAction({ run: () => invoicesApi.createPartial(invoice.id, value), done: 'Teilrechnung als Entwurf angelegt', failed: 'Teilrechnung konnte nicht angelegt werden', after: onDone })
  return (
    <DialogForm title="Teilrechnung erstellen" problem={value < 1 || value > 100 ? 'Bitte einen ganzen Anteil von 1 bis 100 % eingeben.' : ''} label="Teilrechnung anlegen" busy={create.isPending} onClose={onClose} onSubmit={() => create.mutate()}>
      <p>Der Anteil wird je Steuersatz von diesem Entwurf berechnet. Alle Teilrechnungen zusammen dürfen 100 % nicht überschreiten; den Rest berechnen Sie danach mit einer Schlussrechnung statt mit diesem Entwurf.</p>
      <Input id="partial-percentage" label="Anteil in % *" inputMode="numeric" value={percentage} onChange={event => setPercentage(event.target.value)} />
    </DialogForm>
  )
}
