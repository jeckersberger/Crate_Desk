import { useRef, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { ProjectSelect } from '../../components/ProjectSelect/ProjectSelect'
import { expenseApi, expenseCategoryApi } from '../../services/expense'
import { moneyInput, today } from '../../services/finance'
import { incomingInvoicesApi } from '../../services/incomingInvoices'
import { wireError } from '../../services/moduleWire'
import { EXPENSE_TYPE_LABELS, REVIEW_FIELD_LABELS, type Expense, type ReceiptReading, type ReviewField } from '../../types/expense'
import { PAYMENT_METHOD_LABELS } from '../../types/invoice'
import { toast } from '../../utils/toasts'
import { useFinanceAction } from '../Invoices/useFinanceAction'
import { applyReading, blankExpense, changeField, expenseToForm, percentInput, readExpense, type ExpenseFormState, type FieldName } from './expenseDraft'
import { Doubtful, ReadingNotes, ReceiptPreview, useReceiptReading } from './ReceiptReader'
import { ReceiptInput } from './Receipts'

const labels = (values: Record<string, string>) => Object.entries(values).map(([value, label]) => ({ value, label }))

/** Erfasst oder ändert eine Ausgabe; ein gewählter Beleg wird ausgelesen und nach dem Speichern hochgeladen. */
export function ExpenseForm({ expense, receipt = null, onClose, onSaved }: { expense?: Expense; receipt?: File | null; onClose: () => void; onSaved: (expense: Expense) => void }) {
  const navigate = useNavigate()
  const [form, setForm] = useState<ExpenseFormState>(() => expense ? expenseToForm(expense) : blankExpense())
  const [file, setFile] = useState(receipt), [problem, setProblem] = useState('')
  const categories = useQuery({ queryKey: ['finance', 'expense-categories'], queryFn: expenseCategoryApi.list })
  // Von Hand geänderte Felder überschreibt das Auslesen nicht.
  const touched = useRef(new Set<FieldName>())
  const reader = useReceiptReading(file, reading => setForm(current => applyReading(current, reading, touched.current)))
  const change = (name: FieldName, value: string) => { touched.current.add(name); setForm(current => changeField(current, name, value)) }
  const field = (name: FieldName) => ({ id: `expense-${name}`, value: form[name], onChange: (event: { target: { value: string } }) => change(name, event.target.value) })
  const doubt = (name: ReviewField, value: string) => ({
    open: form.review_fields.includes(name), label: REVIEW_FIELD_LABELS[name], found: value !== '', required: name === 'amount' || name === 'vat_rate' || name === 'expense_date',
    onConfirm: () => setForm(current => ({ ...current, review_fields: current.review_fields.filter(open => open !== name) })),
  })
  const takeRate = ({ rate, gross }: ReceiptReading['vat_lines'][number]) => setForm(current => ({ ...current, amount: moneyInput(gross), vat: percentInput(rate), review_fields: current.review_fields.filter(open => open !== 'vat_rate') }))
  const adopt = useFinanceAction({
    run: (invoice: File) => incomingInvoicesApi.upload(invoice), done: 'E-Rechnung eingelesen', failed: 'E-Rechnung konnte nicht eingelesen werden',
    after: invoice => { onClose(); navigate(`/expenses?incoming=${invoice.id}`) },
  })
  const save = useFinanceAction({
    run: async (input: ReturnType<typeof readExpense>) => {
      const saved = expense ? await expenseApi.update(expense.id, input) : await expenseApi.create(input)
      if (file) {
        // Die Ausgabe ist bereits gespeichert; ein Belegfehler darf sie nicht als gescheitert melden.
        try { await expenseApi.addReceipt(saved.id, file) } catch (error) { toast.error('Beleg wurde nicht gespeichert', `${wireError(error)} Die Ausgabe selbst ist gespeichert.`) }
      }
      return saved
    },
    done: 'Ausgabe gespeichert', failed: 'Ausgabe konnte nicht gespeichert werden', after: onSaved,
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try { save.mutate(readExpense(form)) } catch (error) { setProblem(wireError(error)) }
  }
  const choices = (categories.data ?? []).filter(category => category.is_active || category.id === form.category_id)
  const meal = form.expense_type === 'entertainment'
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={expense ? 'Ausgabe bearbeiten' : 'Neue Ausgabe'} size={file ? 'xl' : 'lg'}>
      <div className={`receipt-entry${file ? ' receipt-entry--split' : ''}`}>
      <form className="module-ui" onSubmit={submit} noValidate>
        {!expense && (
          <div className="module-actions">
            {!file && <span className="module-hint">Aus einem Foto oder PDF trägt CrateDesk die Angaben selbst ein.</span>}
            {reader.busy && <span role="status">Beleg wird gelesen…</span>}
            {reader.busy && <button type="button" className="btn btn--secondary btn--sm" onClick={reader.skip}>Selbst eintragen</button>}
            <ReceiptInput label={file ? 'Anderen Beleg wählen' : 'Beleg auswählen (PDF, JPEG, PNG)'} onFile={setFile} />
          </div>
        )}
        {reader.problem && <p className="module-hint" role="status">{reader.problem} Der Beleg wird trotzdem gespeichert.</p>}
        {reader.reading && <ReadingNotes reading={reader.reading} open={form.review_fields.length} adopting={adopt.isPending} onAdopt={() => file && adopt.mutate(file)} onRate={takeRate} />}
        {expense?.status === 'rejected' && <p className="module-hint">Nach dem Speichern wird die abgelehnte Ausgabe erneut zur Prüfung vorgelegt.</p>}
        <div className="module-grid">
          <Select label="Belegart" options={labels(EXPENSE_TYPE_LABELS)} {...field('expense_type')} id="expense-type" />
          <Input label="Beschreibung *" maxLength={500} {...field('description')} />
          <Doubtful {...doubt('vendor', form.vendor)}><Input label="Lieferant" maxLength={255} {...field('vendor')} /></Doubtful>
          <Doubtful {...doubt('amount', form.amount)}><Input label="Betrag brutto (€) *" inputMode="decimal" {...field('amount')} /></Doubtful>
          <Doubtful {...doubt('vat_rate', form.vat)}><Input label="Enthaltene USt. %" inputMode="decimal" {...field('vat')} /></Doubtful>
          <Doubtful {...doubt('expense_date', form.expense_date)}><Input label="Belegdatum *" type="date" {...field('expense_date')} /></Doubtful>
          <Select label="Kategorie" placeholder="Ohne Kategorie" error={categories.error ? wireError(categories.error) : undefined} options={choices.map(category => ({ value: category.id, label: category.name }))} {...field('category_id')} />
          <Doubtful {...doubt('payment_method', form.payment_method)}><Select label="Zahlungsart" options={labels(PAYMENT_METHOD_LABELS)} {...field('payment_method')} onChange={event => {
            const { value } = event.target
            // Bar bezahlt wird am Tag des Belegs.
            change('payment_method', value)
            if (value === 'cash') setForm(current => ({ ...current, paid_date: current.paid_date || current.expense_date }))
          }} /></Doubtful>
          <Input label="Bezahlt am" type="date" max={today()} helperText="Leer lassen, solange nicht bezahlt. Dieser Tag zählt für die Steuer." {...field('paid_date')} />
          <Doubtful {...doubt('due_date', form.due_date)}><Input label="Zahlbar bis" type="date" {...field('due_date')} /></Doubtful>
          <Doubtful {...doubt('receipt_number', form.receipt_number)}><Input label="Belegnummer" maxLength={100} {...field('receipt_number')} /></Doubtful>
          <Doubtful {...doubt('vendor_vat_id', form.vendor_vat_id)}><Input label="USt-IdNr. des Lieferanten" maxLength={30} {...field('vendor_vat_id')} /></Doubtful>
          <Doubtful {...doubt('vendor_iban', form.vendor_iban)}><Input label="IBAN des Lieferanten" maxLength={42} {...field('vendor_iban')} /></Doubtful>
          <Input label="Buchungskonto" maxLength={20} {...field('booking_account')} />
          <ProjectSelect id="expense-project" label="Projekt" value={form.project} onChange={project => setForm(current => ({ ...current, project }))} />
        </div>
        {meal && (
          <div className="module-grid">
            <Input label="Ort der Bewirtung *" maxLength={255} {...field('entertainment_location')} />
            <Input label="Anlass *" maxLength={500} {...field('entertainment_reason')} />
            <Input label="Teilnehmer *" maxLength={2000} {...field('entertainment_guests')} />
            <Input label="Davon Trinkgeld (€)" inputMode="decimal" helperText="Trinkgeld enthält keine Umsatzsteuer." {...field('tip')} />
          </div>
        )}
        <TextArea label="Bemerkung" rows={3} maxLength={5000} {...field('notes')} />
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending || reader.busy}>{save.isPending ? 'Wird gespeichert…' : 'Ausgabe speichern'}</button>
        </div>
      </form>
      {file && <ReceiptPreview file={file} />}
      </div>
    </Modal>
  )
}
