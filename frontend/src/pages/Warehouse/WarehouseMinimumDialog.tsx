import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Modal } from '../../components/Modal/Modal'
import { wireError } from '../../services/moduleWire'
import { minimumFromInput, stockListService, type StockListItem } from '../../services/stockList'
import { warehousePlaces } from '../../services/warehousePlaces'
import { useAuthStore } from '../../stores/authStore'
import { toast } from '../../utils/toasts'

/** Eigene Mindestmengen für einzelne Lager, zusätzlich zum Mindestbestand des Artikels. */
export function WarehouseMinimumDialog({ item, onClose }: { item: StockListItem; onClose: () => void }) {
  const session = useAuthStore(state => state.sessionId), client = useQueryClient()
  const warehouses = useQuery({ queryKey: ['warehouses', session], queryFn: warehousePlaces.warehouses })
  const before = (id: string) => item.minimums.find(row => row.warehouse_id === id)?.minimum_stock ?? 0
  const [values, setValues] = useState<Record<string, string>>({})
  const [problem, setProblem] = useState('')
  const save = useMutation({
    mutationFn: async () => {
      const changes = Object.entries(values).map(([id, value]) => ({ id, minimum: minimumFromInput(value) }))
      for (const { id, minimum } of changes) if (minimum !== before(id)) await stockListService.setWarehouseMinimum(item.id, id, minimum)
    },
    onSuccess: () => { toast.success('Mindestbestand gespeichert', item.name); onClose() },
    onError: error => setProblem(wireError(error)),
    onSettled: () => {
      void client.invalidateQueries({ queryKey: ['stock-list'] })
      void client.invalidateQueries({ queryKey: ['badge-counts'] })
    },
  })
  const submit = (event: FormEvent) => { event.preventDefault(); setProblem(''); save.mutate() }
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title="Mindestbestand je Lager">
      <form className="module-ui" onSubmit={submit} noValidate>
        <p className="module-hint">{item.name}: Sie werden gewarnt, sobald in einem Lager weniger liegt. Leer lassen, wenn für ein Lager keine eigene Menge gelten soll. Der Mindestbestand für alle Lager zusammen steht beim Artikel.</p>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        {warehouses.isPending && <p role="status">Lager werden geladen…</p>}
        {warehouses.error && <div className="module-alert" role="alert">{wireError(warehouses.error)}</div>}
        {warehouses.data?.length === 0 && <p>Es ist noch kein Lager angelegt. Legen Sie zuerst unter „Lagerorte“ ein Lager an.</p>}
        <div className="module-grid">
          {warehouses.data?.filter(row => row.is_active || before(row.id)).map(row => (
            <Input key={row.id} label={`${row.name} (${item.unit})`} inputMode="numeric" value={values[row.id] ?? (before(row.id) || '')}
              onChange={event => { const { value } = event.target; setValues(current => ({ ...current, [row.id]: value })) }} />
          ))}
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending || !warehouses.data?.length}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
