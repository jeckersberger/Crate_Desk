import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { holdActionLabel, loadHoldHistory, loadHolds, releaseHold, reviewHolds, type HoldRecord, type HoldState } from '../../services/equipmentHolds'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { holdSources } from '../../types/equipmentHold'
import { useSave } from '../Maintenance/useMaintenance'
import { useActorNames } from './useActorNames'
import '../../styles/modulePage.scss'

const orphan = 'Zu dieser Sperre ist kein Vorgang gespeichert. Vermutlich ist das Speichern nach dem Sperren gescheitert. Der Grund kann weiterhin bestehen.'

function stateLabel(hold: HoldRecord, state: HoldState | undefined, checking: boolean) {
  if (!state) return checking ? 'Wird geprüft…' : 'Nicht prüfbar'
  if (state === 'orphan') return <span className="is-warning">Kein Vorgang gespeichert</span>
  const text = state === 'settled' ? 'Erledigt' : hold.source === 'repair' ? 'Reparatur offen' : 'Letzter E-Check nicht bestanden'
  return hold.source === 'repair' ? <Link to={`/maintenance/tasks/${hold.reference_id}`}>{text}</Link> : text
}

function ReleaseWarning({ hold, state }: { hold: HoldRecord; state?: HoldState }) {
  if (state === 'settled') return <p>Der Vorgang in der Werkstatt ist erledigt. Das Material wird wieder für den Verleih freigegeben.</p>
  const text = state === 'needed'
    ? hold.source === 'repair' ? 'Achtung: Die Reparatur ist noch nicht abgeschlossen.' : 'Achtung: Der letzte E-Check wurde nicht bestanden. Das Gerät kann eine Gefahr sein.'
    : state === 'orphan' ? `Achtung: ${orphan}` : 'Achtung: Der Vorgang in der Werkstatt konnte nicht geprüft werden. Der Grund kann weiterhin bestehen.'
  return <p role="alert" className="module-alert"><strong>{text}</strong> Nach dem Aufheben kann das Material sofort wieder ausgegeben werden. Heben Sie die Sperre nur auf, wenn Sie das Gerät geprüft haben.</p>
}

function History({ equipmentId, name }: { equipmentId: string; name: (id: string | null) => string }) {
  const [open, setOpen] = useState(false)
  const history = useQuery({ queryKey: ['equipment-stock', 'hold-history', equipmentId], queryFn: () => loadHoldHistory(equipmentId), enabled: open, retry: false })
  return (
    <details onToggle={event => setOpen(event.currentTarget.open)}>
      <summary>Verlauf der Verleihsperren</summary>
      {history.isLoading && <p>Verlauf wird geladen…</p>}
      {history.error && <p role="alert" className="module-alert">{wireError(history.error)} <button type="button" className="btn btn--sm btn--secondary" onClick={() => void history.refetch()}>Erneut laden</button></p>}
      {history.data?.length === 0 && <p className="module-hint">Noch keine Sperre protokolliert.</p>}
      {!!history.data?.length && <div className="module-table-wrap"><table className="module-table">
        <thead><tr><th>Zeitpunkt</th><th>Änderung</th><th>Quelle</th><th>Menge</th><th>Grund</th><th>Von</th></tr></thead>
        <tbody>{history.data.map(event => <tr key={event.id}>
          <td>{formatDateTime(event.created_at)}</td><td>Sperre {holdActionLabel(event, history.data)}</td><td>{holdSources[event.hold.source]}</td>
          <td>{event.hold.quantity}</td><td>{event.hold.reason}</td><td>{name(event.actor_id)}</td>
        </tr>)}</tbody>
      </table></div>}
    </details>
  )
}

/** Alle aktiven Verleihsperren eines Geräts, auch solche ohne gespeicherten Vorgang. */
export function EquipmentHoldPanel({ equipmentId }: { equipmentId: string }) {
  const { manage } = usePermissions()
  const name = useActorNames()
  const client = useQueryClient()
  const [asking, setAsking] = useState<HoldRecord | null>(null)
  const holds = useQuery({ queryKey: ['equipment-stock', 'holds', equipmentId], queryFn: () => loadHolds(equipmentId), retry: false, staleTime: 0 })
  const active = holds.data ?? []
  const states = useQuery({
    queryKey: ['maintenance', 'hold-states', equipmentId, active.map(hold => hold.reference_id)], queryFn: () => reviewHolds(equipmentId, active),
    enabled: active.length > 0, retry: false, staleTime: 0,
  })
  const stateOf = (hold: HoldRecord) => states.error ? undefined : states.data?.[hold.reference_id]
  const release = useSave((hold: HoldRecord) => releaseHold(equipmentId, hold, stateOf(hold)), 'Verleihsperre aufgehoben', () => {
    void client.invalidateQueries({ queryKey: ['equipment-availability'] })
  })

  return (
    <section className="detail-card module-ui" aria-label="Verleihsperren">
      <h2>Verleihsperren</h2>
      {holds.isLoading && <p>Verleihsperren werden geladen…</p>}
      {holds.error && <p role="alert" className="module-alert">Die Verleihsperren konnten nicht geladen werden. {wireError(holds.error)} <button type="button" className="btn btn--sm btn--secondary" onClick={() => void holds.refetch()}>Erneut laden</button></p>}
      {release.error ? <p role="alert" className="module-alert">{wireError(release.error)}</p> : null}
      {!holds.error && holds.data?.length === 0 && <p className="module-hint">Keine aktive Verleihsperre.</p>}
      {!holds.error && active.length > 0 && <>
        {states.error && <p role="alert" className="module-alert">Die zugehörigen Vorgänge der Werkstatt konnten nicht geprüft werden. {wireError(states.error)}</p>}
        <div className="module-table-wrap"><table className="module-table">
          <thead><tr><th>Quelle</th><th>Menge</th><th>Grund</th><th>Seit</th><th>Von</th><th>Vorgang</th>{manage && <th>Aktion</th>}</tr></thead>
          <tbody>{active.map(hold => <tr key={hold.reference_id}>
            <td>{holdSources[hold.source]}</td><td>{hold.quantity}</td><td>{hold.reason}</td>
            <td>{hold.created_at ? formatDateTime(hold.created_at) : 'Unbekannt'}</td><td>{name(hold.created_by)}</td>
            <td>{stateLabel(hold, stateOf(hold), states.isFetching)}</td>
            {manage && <td><button type="button" className="btn btn--sm btn--secondary" disabled={release.isPending} onClick={() => { setAsking(hold); void states.refetch() }}>Sperre aufheben</button></td>}
          </tr>)}</tbody>
        </table></div>
        {active.some(hold => stateOf(hold) === 'orphan') && <p className="module-hint">{orphan}</p>}
      </>}
      <History equipmentId={equipmentId} name={name} />
      <ConfirmationDialog isOpen={!!asking} title="Verleihsperre aufheben?" danger={!!asking && stateOf(asking) !== 'settled'} busy={release.isPending || states.isFetching}
        confirmLabel={asking && stateOf(asking) === 'settled' ? 'Sperre aufheben' : 'Trotzdem aufheben'} onClose={() => setAsking(null)}
        onConfirm={() => { if (asking) release.mutate(asking, { onSettled: () => setAsking(null) }) }}>
        {asking && <div className="module-ui">
          <p>{holdSources[asking.source]} · {asking.quantity} Stück · {asking.reason}</p>
          {states.isFetching ? <p>Der Vorgang in der Werkstatt wird geprüft…</p> : <ReleaseWarning hold={asking} state={stateOf(asking)} />}
          <p className="module-hint">Name und Zeitpunkt werden im Verlauf gespeichert.</p>
        </div>}
      </ConfirmationDialog>
    </section>
  )
}
