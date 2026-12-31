import { useState, type FormEvent } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { Modal } from '../../components/Modal/Modal'
import { budgetApi } from '../../services/expense'
import { formatMoney, moneyInput, parseMoney } from '../../services/finance'
import { BUDGET_PERIOD_LABELS, type Budget, type BudgetPeriod, type ExpenseCategory } from '../../types/expense'
import { useFinanceAction } from '../Invoices/useFinanceAction'

/** Verbrauch im laufenden Zeitraum; ab der Warnschwelle mit deutlichem Hinweis. */
export function BudgetUse({ budget }: { budget?: Budget }) {
  if (!budget?.is_active) return <>—</>
  const used = Math.floor(budget.spent * 100 / budget.amount)
  return (
    <>
      {formatMoney(budget.spent)} von {formatMoney(budget.amount)}
      <small>{BUDGET_PERIOD_LABELS[budget.period]}, {used} % verbraucht</small>
      {budget.spent > budget.amount ? <small className="is-warning">Budget überschritten</small> : used >= budget.threshold && <small className="is-warning">Budget fast verbraucht</small>}
    </>
  )
}

export function BudgetDialog({ category, budget, onClose }: { category: ExpenseCategory; budget?: Budget; onClose: () => void }) {
  const [amount, setAmount] = useState(budget ? moneyInput(budget.amount) : ''), [threshold, setThreshold] = useState(String(budget?.threshold ?? 80))
  const [period, setPeriod] = useState<BudgetPeriod>(budget?.period ?? 'monthly'), [active, setActive] = useState(budget?.is_active ?? true), [problem, setProblem] = useState('')
  const save = useFinanceAction({
    run: (cents: number) => budgetApi.save(budget?.id ?? null, { name: category.name, scope_type: 'category', scope_id: category.id, period_type: period, amount: cents, alert_threshold_pct: Number(threshold), is_active: active }),
    done: 'Budget gespeichert', failed: 'Budget konnte nicht gespeichert werden', after: onClose,
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const cents = parseMoney(amount)
    if (cents === null || cents <= 0) return setProblem('Bitte einen gültigen Betrag eingeben, zum Beispiel 500,00.')
    if (!/^\d{1,3}$/.test(threshold) || Number(threshold) < 1 || Number(threshold) > 100) return setProblem('Die Warnschwelle muss zwischen 1 und 100 % liegen.')
    setProblem('')
    save.mutate(cents)
  }
  return (
    <Modal isOpen onClose={onClose} title={`Budget für ${category.name}`}>
      <form className="module-ui finance-ui" onSubmit={submit} noValidate>
        <Input id="budget-amount" label="Betrag brutto (€) *" inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />
        <Select id="budget-period" label="Zeitraum" value={period} options={Object.entries(BUDGET_PERIOD_LABELS).map(([value, label]) => ({ value, label }))} onChange={event => setPeriod(event.target.value as BudgetPeriod)} />
        <Input id="budget-threshold" label="Hinweis ab (% verbraucht)" inputMode="numeric" value={threshold} onChange={event => setThreshold(event.target.value)} />
        {budget && <label className="finance-check"><input type="checkbox" checked={active} onChange={event => setActive(event.target.checked)} />Budget verwenden</label>}
        <p className="module-hint">Gezählt werden alle Ausgaben der Kategorie im laufenden Zeitraum, auch noch nicht freigegebene. Neue Ausgaben werden nie gesperrt.</p>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div className="module-actions"><button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button><button type="submit" className="btn btn--primary" disabled={save.isPending}>Budget speichern</button></div>
      </form>
    </Modal>
  )
}
