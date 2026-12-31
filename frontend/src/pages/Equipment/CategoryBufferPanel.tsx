import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { maxBufferHours, saveCategoryBuffer } from '../../services/equipment'
import { wireError } from '../../services/moduleWire'
import type { Category } from '../../types/equipment'
import '../../styles/modulePage.scss'

function BufferRow({ category }: { category: Category }) {
  const client = useQueryClient()
  const saved = category.buffer_hours ?? 0
  const [value, setValue] = useState(String(saved))
  const [done, setDone] = useState(false)
  const save = useMutation({
    mutationFn: () => saveCategoryBuffer(category.id, Number(value)),
    onSuccess: async () => {
      // Die Pufferzeit ändert Verfügbarkeit und Engpässe.
      await Promise.all([['categories'], ['equipment-availability'], ['equipment-shortages']].map(queryKey => client.invalidateQueries({ queryKey })))
      setDone(true)
    },
  })
  const valid = /^\d{1,4}$/.test(value) && Number(value) <= maxBufferHours
  return (
    <tr>
      <td>{category.name}</td>
      <td><input type="number" className="form-input" min={0} max={maxBufferHours} step={1} aria-label={`Pufferzeit ${category.name} in Stunden`} value={value} disabled={save.isPending}
        onChange={event => { setValue(event.target.value); setDone(false); save.reset() }} /></td>
      <td>
        <button type="button" className="btn btn--sm btn--secondary" aria-label={`Pufferzeit ${category.name} speichern`} disabled={!valid || save.isPending || Number(value) === saved} onClick={() => save.mutate()}>{save.isPending ? 'Speichert…' : 'Speichern'}</button>
        {!valid && <p role="alert">Bitte ganze Stunden von 0 bis {maxBufferHours} angeben.</p>}
        {save.error ? <p role="alert">{wireError(save.error)}</p> : done && <span role="status"> Gespeichert</span>}
      </td>
    </tr>
  )
}

/** Rüst- und Pufferzeit je Kategorie: So lange bleibt Material nach der Rückgabe gesperrt. */
export function CategoryBufferPanel({ categories }: { categories: Category[] }) {
  if (!categories.length) return null
  return (
    <details className="module-ui">
      <summary>Rüst- und Pufferzeit je Kategorie</summary>
      <p className="module-hint">Nach der Rückgabe ist Material erst nach dieser Zeit wieder verfügbar. 0 Stunden bedeutet: sofort. Die Zeit gilt für Verfügbarkeit, Reservierungen und Engpässe.</p>
      <div className="module-table-wrap"><table className="module-table">
        <thead><tr><th>Kategorie</th><th>Stunden</th><th>Aktion</th></tr></thead>
        <tbody>{categories.map(category => <BufferRow key={category.id} category={category} />)}</tbody>
      </table></div>
    </details>
  )
}
