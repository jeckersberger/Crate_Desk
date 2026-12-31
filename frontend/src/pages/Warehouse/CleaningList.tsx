import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { conditionApi, type Cleaning } from '../../services/condition'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'

function CleaningRow({ row, named }: { row: Cleaning; named: boolean }) {
  const client = useQueryClient(), { write } = usePermissions()
  const open = row.quantity - row.cleaned
  const [amount, setAmount] = useState(String(open))
  const wanted = open === 1 ? 1 : Number(amount)
  const valid = Number.isSafeInteger(wanted) && wanted >= 1 && wanted <= open
  const save = useMutation({
    mutationFn: () => conditionApi.setCleaned(row.id, row.cleaned + wanted),
    onSettled: () => Promise.all([['equipment-cleaning'], ['equipment-availability']].map(queryKey => client.invalidateQueries({ queryKey }))),
  })
  return (
    <tr>
      {named && <td><Link to={`/equipment/${row.equipment_id}`}>{row.equipment_name}</Link>{row.barcode && <small>{row.barcode}</small>}</td>}
      <td className="is-number">{open} {row.unit || 'Stück'}</td>
      <td>{formatDateTime(row.returned_at)}{row.project_id && <small><Link to={`/projects/${row.project_id}`}>Zum Projekt</Link></small>}</td>
      <td>
        {write && <div className="module-actions">
          {open > 1 && <input className="form-input" style={{ width: '6rem' }} type="number" min={1} max={open} step={1} aria-label={`Gereinigte Menge, ${row.equipment_name}`} value={amount} disabled={save.isPending} onChange={event => { setAmount(event.target.value); save.reset() }} />}
          <button type="button" className="btn btn--primary btn--sm" aria-label={`${row.equipment_name} als gereinigt melden`} disabled={!valid || save.isPending} onClick={() => save.mutate()}>{save.isPending ? 'Speichert…' : 'Gereinigt'}</button>
        </div>}
        {save.error && <p role="alert">{wireError(save.error)}</p>}
      </td>
    </tr>
  )
}

/** Zurückgegebenes Material, das vor der nächsten Ausgabe noch gereinigt werden muss. */
export function CleaningList({ rows, named = true }: { rows: Cleaning[]; named?: boolean }) {
  return (
    <div className="module-table-wrap"><table className="module-table">
      <thead><tr>{named && <th>Gerät</th>}<th className="is-number">Noch zu reinigen</th><th>Zurück seit</th><th aria-label="Aktion"></th></tr></thead>
      <tbody>{rows.map(row => <CleaningRow key={`${row.id}-${row.cleaned}`} row={row} named={named} />)}</tbody>
    </table></div>
  )
}
