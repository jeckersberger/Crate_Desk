import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { expenseCategoryApi, recurringApi } from '../../services/expense'
import { addDays, formatMoney, moneyInput, parseMoney, parsePercent, percentInput, today } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import { FREQUENCY_LABELS, type RecurringExpense, type RecurringInput } from '../../types/expense'
import { PAYMENT_METHOD_LABELS } from '../../types/invoice'
import { Loaded, showDay } from '../Invoices/financeViews'
import { useFinanceAction } from '../Invoices/useFinanceAction'

const labels = (values: Record<string, string>) => Object.entries(values).map(([value, label]) => ({ value, label }))

type Form = Omit<RecurringInput, 'amount' | 'vat_rate'> & { amount: string; vat: string }

function readForm({ amount: amountText, vat, ...rest }: Form): RecurringInput {
  const amount = parseMoney(amountText), vat_rate = parsePercent(vat)
  if (!rest.name.trim()) throw new Error('Bitte einen Namen angeben.')
  if (amount === null || amount <= 0) throw new Error('Bitte einen gültigen Bruttobetrag eingeben, zum Beispiel 119,00.')
  if (vat_rate === null || vat_rate > 3000) throw new Error('Der Steuersatz muss zwischen 0 und 30 % liegen.')
  if (!rest.next_date) throw new Error('Bitte den nächsten Termin angeben.')
  return { ...rest, amount, vat_rate }
}

function RecurringDialog({ plan, onClose }: { plan: RecurringExpense | null; onClose: () => void }) {
  const [form, setForm] = useState<Form>(() => ({
    name: plan?.name ?? '', vendor: plan?.vendor ?? '', amount: plan ? moneyInput(plan.amount) : '', vat: percentInput(plan?.vat_rate ?? 1900), frequency: plan?.frequency ?? 'monthly',
    next_date: plan?.next_date ?? today(), category_id: plan?.category_id ?? '', payment_method: plan?.payment_method ?? 'bank_transfer',
  }))
  const [problem, setProblem] = useState('')
  const categories = useQuery({ queryKey: ['finance', 'expense-categories'], queryFn: expenseCategoryApi.list })
  const save = useFinanceAction({ run: (input: RecurringInput) => recurringApi.save(plan?.id ?? null, input), done: 'Wiederkehrende Ausgabe gespeichert', failed: 'Wiederkehrende Ausgabe konnte nicht gespeichert werden', after: onClose })
  const field = (name: keyof Form) => ({ id: `recurring-${name}`, value: form[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [name]: value })) } })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try { save.mutate(readForm(form)) } catch (error) { setProblem(wireError(error)) }
  }
  const choices = (categories.data ?? []).filter(category => category.is_active || category.id === form.category_id)
  const due = form.next_date !== '' && form.next_date <= today() && plan?.is_active !== false
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={plan ? 'Wiederkehrende Ausgabe bearbeiten' : 'Neue wiederkehrende Ausgabe'} size="lg">
      <form className="module-ui" onSubmit={submit} noValidate>
        {plan && <p className="module-hint">Änderungen gelten ab dem nächsten Termin. Schon angelegte Ausgaben bleiben, wie sie sind.</p>}
        <div className="module-grid">
          <Input label="Name *" maxLength={255} placeholder="zum Beispiel Lagermiete" {...field('name')} />
          <Input label="Lieferant" maxLength={255} {...field('vendor')} />
          <Input label="Betrag brutto (€) *" inputMode="decimal" {...field('amount')} />
          <Input label="Enthaltene USt. %" inputMode="decimal" {...field('vat')} />
          <Select label="Wie oft" options={labels(FREQUENCY_LABELS)} {...field('frequency')} />
          <Input label="Nächster Termin *" type="date" min={addDays(today(), -365)} helperText={due ? 'Fällige Termine werden beim Speichern gleich angelegt.' : undefined} {...field('next_date')} />
          <Select label="Kategorie" placeholder="Ohne Kategorie" error={categories.error ? wireError(categories.error) : undefined} options={choices.map(category => ({ value: category.id, label: category.name }))} {...field('category_id')} />
          <Select label="Zahlungsart" options={labels(PAYMENT_METHOD_LABELS)} {...field('payment_method')} />
        </div>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}

function RowActions({ plan, onEdit }: { plan: RecurringExpense; onEdit: () => void }) {
  const [deleting, setDeleting] = useState(false)
  const toggle = useFinanceAction({
    run: () => recurringApi.setActive(plan.id, !plan.is_active), failed: 'Änderung fehlgeschlagen',
    done: saved => saved.is_active ? `Läuft wieder, nächster Termin ${showDay(saved.next_date)}` : 'Pausiert',
  })
  const remove = useFinanceAction({ run: () => recurringApi.remove(plan.id), done: 'Wiederkehrende Ausgabe gelöscht', failed: 'Löschen fehlgeschlagen', after: () => setDeleting(false) })
  const button = (label: string, onClick: () => void, disabled = false) => <button type="button" className="btn btn--secondary btn--sm" aria-label={`${plan.name}: ${label}`} disabled={disabled} onClick={onClick}>{label}</button>
  return (
    <div className="module-actions">
      {button('Bearbeiten', onEdit)}
      {button(plan.is_active ? 'Pausieren' : 'Fortsetzen', () => toggle.mutate(), toggle.isPending)}
      {button('Löschen', () => setDeleting(true))}
      <ConfirmationDialog isOpen={deleting} title="Wiederkehrende Ausgabe löschen" confirmLabel="Endgültig löschen" danger busy={remove.isPending} onClose={() => setDeleting(false)} onConfirm={() => remove.mutate()}>
        Für {plan.name} entstehen keine neuen Ausgaben mehr. Schon angelegte Ausgaben bleiben erhalten.
      </ConfirmationDialog>
    </div>
  )
}

/** Vorlagen für Miete, Versicherung und Ähnliches; der Server legt fällige Ausgaben selbst an. */
export function RecurringExpenses({ manage }: { manage: boolean }) {
  const [editing, setEditing] = useState<RecurringExpense | 'new' | null>(null)
  const plans = useQuery({ queryKey: ['finance', 'recurring-expenses'], queryFn: recurringApi.list })
  const categories = useQuery({ queryKey: ['finance', 'expense-categories'], queryFn: expenseCategoryApi.list })
  const categoryName = (id: string) => !id ? 'Ohne Kategorie' : categories.data?.find(category => category.id === id)?.name ?? '—'
  return (
    <>
      {manage && <div className="module-actions"><button type="button" className="btn btn--primary" onClick={() => setEditing('new')}>+ Neue wiederkehrende Ausgabe</button></div>}
      <p className="module-hint">Zu jedem Termin entsteht automatisch eine Ausgabe zur Prüfung. Dort ergänzen Sie den Beleg und geben sie frei. Während einer Pause entstehen keine Ausgaben, auch nicht nachträglich.</p>
      <Loaded query={plans} failed="Wiederkehrende Ausgaben konnten nicht geladen werden">
        {rows => rows.length === 0 ? <EmptyState title="Noch keine wiederkehrenden Ausgaben" description="Legen Sie zum Beispiel Miete, Versicherung oder Softwarekosten einmal an." /> : (
          <div className="module-table-wrap"><table className="module-table">
            <thead><tr><th>Name</th><th>Nächster Termin</th><th>Kategorie</th><th>Status</th><th className="is-number">Brutto</th>{manage && <th>Aktion</th>}</tr></thead>
            <tbody>{rows.map(plan => (
              <tr key={plan.id}>
                <td>{plan.name}{plan.vendor && <small>{plan.vendor}</small>}</td>
                <td>{plan.is_active ? showDay(plan.next_date) : '—'}<small>{FREQUENCY_LABELS[plan.frequency]}</small></td>
                <td>{categoryName(plan.category_id)}</td>
                <td>{plan.is_active ? 'Läuft' : 'Pausiert'}</td>
                <td className="is-number">{formatMoney(plan.amount)}</td>
                {manage && <td><RowActions plan={plan} onEdit={() => setEditing(plan)} /></td>}
              </tr>
            ))}</tbody>
          </table></div>
        )}
      </Loaded>
      {editing && <RecurringDialog plan={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </>
  )
}
