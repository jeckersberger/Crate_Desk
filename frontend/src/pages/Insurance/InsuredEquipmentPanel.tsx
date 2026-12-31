import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'
import ErrorState from '../../components/ErrorState/ErrorState'
import { equipmentApi } from '../../services/api'
import { euroToCents, formatCents, insuranceApi, insuranceError } from '../../services/insurance'
import type { InsuredEquipment } from '../../types/insurance'
import { toast } from '../../utils/toasts'
import { SearchSelect } from './SearchSelect'

export function InsuredEquipmentPanel({ policyId, canEdit }: { policyId: string; canEdit: boolean }) {
  const client = useQueryClient()
  const [equipmentId, setEquipmentId] = useState('')
  const [insuredValue, setInsuredValue] = useState('')
  const [problem, setProblem] = useState('')
  const [removing, setRemoving] = useState<InsuredEquipment | null>(null)

  const { data: items, isLoading, error, refetch } = useQuery({
    queryKey: ['insurance', 'equipment', policyId], queryFn: () => insuranceApi.listEquipment(policyId),
  })
  const { data: replacement } = useQuery({
    queryKey: ['insurance', 'replacement-value', equipmentId], enabled: !!equipmentId,
    queryFn: async () => (await equipmentApi.getById(equipmentId))?.replacement_value ?? null,
  })
  const refresh = () => client.invalidateQueries({ queryKey: ['insurance'] })

  const add = useMutation({
    mutationFn: (cents: number) => insuranceApi.addEquipment(policyId, equipmentId, cents),
    onSuccess: async added => {
      setEquipmentId('')
      setInsuredValue('')
      toast.success('Gerät zugeordnet', added.equipment_name)
      await refresh()
    },
    onError: failure => setProblem(insuranceError(failure)),
  })
  const remove = useMutation({
    mutationFn: (item: InsuredEquipment) => insuranceApi.removeEquipment(policyId, item.id),
    onSuccess: async (_, item) => {
      toast.success('Zuordnung entfernt', item.equipment_name)
      await refresh()
    },
    onError: failure => { setProblem(insuranceError(failure)); void refresh() },
    onSettled: () => setRemoving(null),
  })

  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    if (!equipmentId) return setProblem('Bitte ein Gerät auswählen.')
    try { add.mutate(euroToCents(insuredValue, 'Versicherungswert')) } catch (failure) { setProblem(insuranceError(failure)) }
  }
  const total = (items ?? []).reduce((sum, item) => sum + item.insured_value, 0)

  return (
    <section className="detail-card" aria-labelledby="insured-equipment-title">
      <h2 className="detail-card__title" id="insured-equipment-title">Versicherte Geräte{items ? ` (${items.length})` : ''}</h2>
      {problem && <div className="insurance-alert" role="alert">{problem}</div>}
      {isLoading ? <p>Geräte werden geladen…</p>
        : error ? <ErrorState compact title="Geräte konnten nicht geladen werden" description={insuranceError(error)} onRetry={() => void refetch()} />
          : !items?.length ? <p>Dieser Police ist noch kein Gerät zugeordnet.</p>
            : (
              <div className="insurance-table-wrap">
                <table className="insurance-table">
                  <thead><tr><th>Gerät</th><th>Versicherungswert</th>{canEdit && <th><span className="sr-only">Aktion</span></th>}</tr></thead>
                  <tbody>
                    {items.map(item => (
                      <tr key={item.id}>
                        <td>{item.equipment_name || `Name nicht gespeichert (${item.equipment_id})`}</td>
                        <td>{item.insured_value ? formatCents(item.insured_value) : 'Nicht angegeben'}</td>
                        {canEdit && <td><button type="button" className="btn btn--sm btn--secondary" aria-label={`${item.equipment_name || item.equipment_id} entfernen`} onClick={() => { setProblem(''); setRemoving(item) }}>Entfernen</button></td>}
                      </tr>
                    ))}
                  </tbody>
                  <tfoot><tr><th>Summe</th><td>{formatCents(total)}</td>{canEdit && <td />}</tr></tfoot>
                </table>
              </div>
            )}

      {canEdit && (
        <form onSubmit={submit} className="insurance-inline-form" noValidate>
          <h3>Gerät zuordnen</h3>
          <SearchSelect id="insured-device" source="equipment" label="Gerät" placeholder="Gerät auswählen" value={equipmentId} onChange={setEquipmentId} />
          <Input id="insured-value" label="Versicherungswert (€)" type="number" min={0} step="0.01" inputMode="decimal" placeholder="0,00"
            value={insuredValue} onChange={event => setInsuredValue(event.target.value)} />
          {!!replacement && (
            <button type="button" className="btn btn--sm btn--secondary" onClick={() => setInsuredValue(replacement.toFixed(2))}>
              Wiederbeschaffungswert übernehmen ({formatCents(Math.round(replacement * 100))})
            </button>
          )}
          <button type="submit" className="btn btn--primary" disabled={add.isPending}>{add.isPending ? 'Wird zugeordnet…' : 'Gerät zuordnen'}</button>
        </form>
      )}

      <ConfirmationDialog isOpen={!!removing} title="Zuordnung entfernen" confirmLabel="Entfernen" danger busy={remove.isPending}
        onClose={() => setRemoving(null)} onConfirm={() => removing && remove.mutate(removing)}>
        <p>„{removing?.equipment_name || removing?.equipment_id}“ ist danach nicht mehr über diese Police erfasst. Das Gerät selbst bleibt im Bestand.</p>
      </ConfirmationDialog>
    </section>
  )
}
