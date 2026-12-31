import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { expenseApi } from '../../services/expense'
import { formatMoney, formatPercent, today } from '../../services/finance'
import { formatDateTime } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { EXPENSE_TYPE_LABELS, REVIEW_FIELD_LABELS, type Expense } from '../../types/expense'
import { PAYMENT_METHOD_LABELS } from '../../types/invoice'
import { Card, Fact, FinancePage, Loaded, showDay } from '../Invoices/financeViews'
import { useFinanceAction } from '../Invoices/useFinanceAction'
import { ExpenseBadge } from './ExpenseBadge'
import { ExpenseForm } from './ExpenseForm'
import './ReceiptReader.scss'
import { Receipts } from './Receipts'

function Actions({ expense, onBack }: { expense: Expense; onBack: () => void }) {
  const [dialog, setDialog] = useState<'edit' | 'delete' | 'approve' | 'reject' | 'cancel' | 'paid' | null>(null), [reason, setReason] = useState(''), [paidDate, setPaidDate] = useState(today)
  const close = () => setDialog(null)
  const approve = useFinanceAction({ run: () => expenseApi.approve(expense.id), done: 'Ausgabe freigegeben', failed: 'Freigabe fehlgeschlagen', after: close })
  const reopen = useFinanceAction({ run: () => expenseApi.reopen(expense.id), done: 'Ausgabe steht wieder zur Prüfung', failed: 'Ausgabe konnte nicht zurückgesetzt werden' })
  const reject = useFinanceAction({ run: () => expenseApi.reject(expense.id, reason.trim()), done: 'Ausgabe abgelehnt', failed: 'Ablehnung fehlgeschlagen', after: close })
  const cancel = useFinanceAction({ run: () => expenseApi.cancel(expense.id, reason.trim()), done: 'Ausgabe storniert', failed: 'Storno fehlgeschlagen', after: close })
  const paid = useFinanceAction({ run: () => expenseApi.markPaid(expense.id, paidDate), done: 'Zahltag eingetragen', failed: 'Zahltag konnte nicht eingetragen werden', after: close })
  const remove = useFinanceAction({ run: () => expenseApi.remove(expense.id), done: 'Ausgabe gelöscht', failed: 'Ausgabe konnte nicht gelöscht werden', after: onBack })
  const booked = expense.status === 'approved' || expense.status === 'cancelled'
  return (
    <>
      {!booked && <button type="button" className="btn btn--danger" onClick={() => setDialog('delete')}>Löschen</button>}
      {!booked && <button type="button" className="btn btn--secondary" onClick={() => setDialog('edit')}>Bearbeiten</button>}
      {expense.status === 'rejected' && <button type="button" className="btn btn--secondary" disabled={reopen.isPending} onClick={() => reopen.mutate()}>Erneut prüfen</button>}
      {expense.status === 'approved' && <button type="button" className="btn btn--danger" onClick={() => setDialog('cancel')}>Stornieren</button>}
      {expense.status === 'approved' && !expense.paid_date && <button type="button" className="btn btn--primary" onClick={() => setDialog('paid')}>Als bezahlt eintragen</button>}
      {expense.status === 'pending' && <button type="button" className="btn btn--secondary" onClick={() => setDialog('reject')}>Ablehnen</button>}
      {expense.status === 'pending' && <button type="button" className="btn btn--primary" disabled={expense.review_fields.length > 0} onClick={() => setDialog('approve')}>Freigeben</button>}
      {dialog === 'edit' && <ExpenseForm expense={expense} onClose={close} onSaved={close} />}
      <ConfirmationDialog isOpen={dialog === 'delete'} title="Ausgabe löschen" confirmLabel="Ausgabe löschen" danger busy={remove.isPending} onClose={close} onConfirm={() => remove.mutate()}>
        {expense.description} über {formatMoney(expense.amount)} wird mit allen Belegen endgültig gelöscht.
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={dialog === 'approve'} title="Ausgabe freigeben" confirmLabel="Verbindlich freigeben" busy={approve.isPending} onClose={close} onConfirm={() => approve.mutate()}>
        {expense.description} über {formatMoney(expense.amount)} wird festgeschrieben und kann danach nicht mehr geändert oder gelöscht werden, nur noch storniert.{!expense.paid_date && ' Den Zahltag können Sie später einmalig nachtragen.'}
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={dialog === 'cancel'} title="Ausgabe stornieren" confirmLabel="Endgültig stornieren" danger busy={cancel.isPending} incomplete={!reason.trim()} onClose={close} onConfirm={() => cancel.mutate()}>
        <p>Die Ausgabe zählt nicht mehr mit, bleibt aber mit Grund und Belegen erhalten. Bei einem Fehler legen Sie sie danach richtig neu an.</p>
        <TextArea id="cancel-reason" label="Grund *" rows={3} maxLength={1000} value={reason} onChange={event => setReason(event.target.value)} />
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={dialog === 'paid'} title="Zahltag eintragen" confirmLabel="Zahltag festschreiben" busy={paid.isPending} incomplete={!paidDate || paidDate > today()} onClose={close} onConfirm={() => paid.mutate()}>
        <p>Der Zahltag bestimmt, in welchem Jahr die Ausgabe für die Steuer zählt. Er kann danach nicht mehr geändert werden.</p>
        <Input id="paid-date" type="date" label="Bezahlt am *" max={today()} value={paidDate} onChange={event => setPaidDate(event.target.value)} />
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={dialog === 'reject'} title="Ausgabe ablehnen" confirmLabel="Ablehnen" danger busy={reject.isPending} incomplete={!reason.trim()} onClose={close} onConfirm={() => reject.mutate()}>
        <TextArea id="reject-reason" label="Grund *" rows={3} maxLength={1000} value={reason} onChange={event => setReason(event.target.value)} />
      </ConfirmationDialog>
    </>
  )
}

/** Unsicher gelesene Angaben; vor der Freigabe muss sie jemand mit dem Beleg vergleichen. */
function OpenReview({ expense, manage }: { expense: Expense; manage: boolean }) {
  const confirm = useFinanceAction({ run: () => expenseApi.confirmReading(expense.id), done: 'Angaben bestätigt', failed: 'Angaben konnten nicht bestätigt werden' })
  return (
    <div className="reading-notes">
      <p><strong>Unsicher gelesen: {expense.review_fields.map(field => REVIEW_FIELD_LABELS[field]).join(', ')}</strong></p>
      <p>Bitte mit dem Beleg vergleichen. Falsches lässt sich über „Bearbeiten“ ändern. Erst danach kann die Ausgabe freigegeben werden.</p>
      {manage && <div><button type="button" className="btn btn--secondary btn--sm" disabled={confirm.isPending} onClick={() => confirm.mutate()}>Angaben stimmen</button></div>}
    </div>
  )
}

export function ExpenseDetail({ id, onBack }: { id: string; onBack: () => void }) {
  const { manage } = usePermissions()
  const query = useQuery({ queryKey: ['finance', 'expense', id], queryFn: () => expenseApi.get(id) })
  return (
    <FinancePage title={query.data?.description ?? 'Ausgabe'} nav={false} hint={<Link to="/expenses">← Alle Ausgaben</Link>} actions={manage && query.data && <Actions expense={query.data} onBack={onBack} />}>
      <Loaded query={query} failed="Ausgabe konnte nicht geladen werden">
        {expense => (
          <>
            {expense.rejection_reason && <div className="module-alert">Abgelehnt: {expense.rejection_reason}</div>}
            {expense.status === 'cancelled' && <div className="module-alert">Storniert{expense.cancelled_at && ` am ${formatDateTime(expense.cancelled_at)}`}: {expense.cancellation_reason}</div>}
            {expense.status === 'pending' && expense.review_fields.length > 0 && <OpenReview expense={expense} manage={manage} />}
            <div className="finance-columns">
              <div>
                <Card title="Angaben">
                  <dl className="module-facts">
                    <Fact label="Status"><ExpenseBadge status={expense.status} doubtful={expense.review_fields.length > 0} /></Fact>
                    <Fact label="Belegart">{EXPENSE_TYPE_LABELS[expense.expense_type]}</Fact>
                    <Fact label="Brutto">{formatMoney(expense.amount)}</Fact>
                    <Fact label={`Enthaltene USt. (${formatPercent(expense.vat_rate)})`}>{formatMoney(expense.vat_amount)}</Fact>
                    <Fact label="Netto">{formatMoney(expense.net_amount)}</Fact>
                    <Fact label="Belegdatum">{showDay(expense.expense_date)}</Fact>
                    {expense.due_date && <Fact label="Zahlbar bis">{showDay(expense.due_date)}</Fact>}
                    <Fact label="Bezahlt am">{expense.paid_date ? showDay(expense.paid_date) : 'Noch nicht eingetragen'}</Fact>
                    <Fact label="Zahlungsart">{expense.payment_method in PAYMENT_METHOD_LABELS ? PAYMENT_METHOD_LABELS[expense.payment_method as keyof typeof PAYMENT_METHOD_LABELS] : expense.payment_method}</Fact>
                    <Fact label="Lieferant">{expense.vendor || 'Nicht angegeben'}</Fact>
                    {expense.vendor_vat_id && <Fact label="USt-IdNr.">{expense.vendor_vat_id}</Fact>}
                    {expense.vendor_iban && <Fact label="IBAN">{expense.vendor_iban}</Fact>}
                    {expense.receipt_number && <Fact label="Belegnummer">{expense.receipt_number}</Fact>}
                    {expense.booking_account && <Fact label="Buchungskonto">{expense.booking_account}</Fact>}
                    {expense.recurring_id && <Fact label="Herkunft">Automatisch angelegt, <Link to="/expenses?view=recurring">wiederkehrende Ausgaben</Link></Fact>}
                    {expense.project_id && <Fact label="Projekt"><Link to={`/projects/${expense.project_id}`}>Projekt öffnen</Link></Fact>}
                  </dl>
                </Card>
                {expense.expense_type === 'entertainment' && <Card title="Bewirtung"><dl className="module-facts">
                  <Fact label="Ort">{expense.entertainment_location}</Fact><Fact label="Anlass">{expense.entertainment_reason}</Fact><Fact label="Teilnehmer">{expense.entertainment_guests}</Fact><Fact label="Trinkgeld">{formatMoney(expense.tip_amount)}</Fact>
                </dl></Card>}
                {expense.notes && <Card title="Bemerkung"><p className="module-text">{expense.notes}</p></Card>}
              </div>
              <div><Receipts expense={expense} manage={manage} /></div>
            </div>
          </>
        )}
      </Loaded>
    </FinancePage>
  )
}
