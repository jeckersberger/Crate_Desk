import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Modal } from '../../components/Modal/Modal'
import { budgetApi, expenseCategoryApi } from '../../services/expense'
import type { ExpenseCategory } from '../../types/expense'
import { Loaded } from '../Invoices/financeViews'
import { useFinanceAction } from '../Invoices/useFinanceAction'
import { BudgetDialog, BudgetUse } from './CategoryBudget'

function CategoryDialog({ category, onClose }: { category: ExpenseCategory | null; onClose: () => void }) {
  const [form, setForm] = useState({ name: category?.name ?? '', code: category?.code ?? '', description: category?.description ?? '' }), [active, setActive] = useState(category?.is_active ?? true)
  const save = useFinanceAction({ run: () => expenseCategoryApi.save(category?.id ?? null, { ...form, is_active: active }), done: 'Kategorie gespeichert', failed: 'Kategorie konnte nicht gespeichert werden', after: onClose })
  const field = (name: keyof typeof form) => ({ id: `category-${name}`, value: form[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [name]: value })) } })
  return (
    <Modal isOpen onClose={onClose} title={category ? 'Kategorie bearbeiten' : 'Neue Kategorie'}>
      <form className="module-ui finance-ui" onSubmit={event => { event.preventDefault(); save.mutate() }}>
        <Input label="Name *" required maxLength={255} {...field('name')} />
        <Input label="Buchungskonto" maxLength={20} {...field('code')} />
        <Input label="Beschreibung" maxLength={500} {...field('description')} />
        {category && <label className="finance-check"><input type="checkbox" checked={active} onChange={event => setActive(event.target.checked)} />Für neue Ausgaben auswählbar</label>}
        <div className="module-actions"><button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button><button type="submit" className="btn btn--primary" disabled={save.isPending || !form.name.trim()}>Kategorie speichern</button></div>
      </form>
    </Modal>
  )
}

export function ExpenseCategories({ manage }: { manage: boolean }) {
  const [editing, setEditing] = useState<ExpenseCategory | 'new' | null>(null), [planning, setPlanning] = useState<ExpenseCategory | null>(null)
  const categories = useQuery({ queryKey: ['finance', 'expense-categories'], queryFn: expenseCategoryApi.list })
  const budgets = useQuery({ queryKey: ['finance', 'budgets'], queryFn: budgetApi.list })
  const budgetOf = (id: string) => budgets.data?.filter(budget => budget.category_id === id).sort((a, b) => Number(b.is_active) - Number(a.is_active))[0]
  const defaults = useFinanceAction({ run: expenseCategoryApi.addDefaults, done: 'Standardkategorien ergänzt', failed: 'Standardkategorien konnten nicht angelegt werden' })
  return (
    <>
      {manage && <div className="module-actions">
        <button type="button" className="btn btn--secondary" disabled={defaults.isPending} onClick={() => defaults.mutate()}>Standardkategorien ergänzen</button>
        <button type="button" className="btn btn--primary" onClick={() => setEditing('new')}>+ Neue Kategorie</button>
      </div>}
      <Loaded query={categories} failed="Kategorien konnten nicht geladen werden">
        {rows => rows.length === 0 ? <EmptyState title="Noch keine Kategorien" description="Legen Sie eigene Kategorien an oder übernehmen Sie die Standardkategorien mit Kontenvorschlag nach SKR03." /> : (
          <div className="module-table-wrap"><table className="module-table">
            <thead><tr><th>Name</th><th>Buchungskonto</th><th>Beschreibung</th><th>Budget</th><th>Status</th>{manage && <th>Aktion</th>}</tr></thead>
            <tbody>{rows.map(row => <tr key={row.id}><td>{row.name}</td><td>{row.code || '—'}</td><td>{row.description || '—'}</td><td>{budgets.error ? 'Nicht geladen' : <BudgetUse budget={budgetOf(row.id)} />}</td><td>{row.is_active ? 'Aktiv' : 'Ausgeblendet'}</td>{manage && <td><div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" onClick={() => setEditing(row)}>Bearbeiten</button><button type="button" className="btn btn--secondary btn--sm" disabled={!budgets.data} onClick={() => setPlanning(row)}>Budget</button></div></td>}</tr>)}</tbody>
          </table></div>
        )}
      </Loaded>
      {planning && <BudgetDialog category={planning} budget={budgetOf(planning.id)} onClose={() => setPlanning(null)} />}
      {editing && <CategoryDialog category={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
    </>
  )
}
