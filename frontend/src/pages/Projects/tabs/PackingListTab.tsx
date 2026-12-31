import { Link } from 'react-router-dom'
import { useState, useRef } from 'react'
import { packingStatus, packingSource } from '../../../services/packingTypes'
import { createPortal } from 'react-dom'
import { useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import type { PackingVerify } from './PackingBarcodeForm'
import { useAuthStore } from '../../../stores/authStore'
import type { DamagedReturn } from '../../../services/damagedReturns'
import { DamageRepairOffers } from '../../Equipment/DamageRepairOffer'
import { projectPeriodText, spanText, type ProjectPeriod } from '../../../utils/berlinTime'
import { projectPacking } from '../../../services/projectPacking'
import { projectRental, rentalError } from '../../../services/projectRental'
import { PackingItemCard } from './PackingItemCard'
import { PackingBarcodeForm } from './PackingBarcodeForm'
import './PackingListTab.scss'
type PackingProject = { id: string; name: string } & ProjectPeriod

export function PackingListTab({ project, onPlanNeeded, onVerifyReady }: { project: PackingProject; onPlanNeeded?: () => void; onVerifyReady?: (verify: PackingVerify | null) => void }) {
  const tenant = useAuthStore(state => state.tenantId)
  const user = useAuthStore(state => state.user?.id)
  const sessionId = useAuthStore(state => state.sessionId)
  return <PackingContent key={`${sessionId}:${project.id}`} project={project} scope={`${tenant}:${user}:${sessionId}`} onPlanNeeded={onPlanNeeded} onVerifyReady={onVerifyReady} />
}

function PackingContent({ project, scope, onPlanNeeded, onVerifyReady }: { project: PackingProject; scope: string; onPlanNeeded?: () => void; onVerifyReady?: (verify: PackingVerify | null) => void }) {
  const queryClient = useQueryClient()
  const [selected, setSelected] = useState('')
  const [name, setName] = useState('')
  const [takeAll, setTakeAll] = useState(true)
  const [allocationId, setAllocationId] = useState('')
  const [busy, setBusy] = useState(false)
  const lock = useRef(false)
  const bindDetails = useRef<HTMLDetailsElement>(null)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [damages, setDamages] = useState<DamagedReturn[]>([])
  let pending = false
  let storageError = ''
  try { pending = !!projectPacking.pending(project.id) } catch (failure) { storageError = rentalError(failure) }
  const lists = useQuery({ queryKey: ['project-packing', scope, project.id], queryFn: () => projectPacking.list(project.id) })
  const packlist = lists.data?.find(row => row.id === selected) || lists.data?.[0]
  const items = useQuery({ queryKey: ['packing-items', scope, project.id, packlist?.id],
    queryFn: () => projectPacking.items(project.id, packlist!.id), enabled: !!packlist })
  const allocations = useQuery({ queryKey: ['packing-allocations', scope, project.id], queryFn: () => projectRental.list(project.id) })
  const ids = Array.from(new Set([...(items.data || []).map(row => row.equipment_id), ...(allocations.data || []).map(row => row.equipment_id)]))
  const details = useQueries({ queries: ids.map(id => ({ queryKey: ['packing-equipment', scope, id], queryFn: () => projectPacking.equipment(id), staleTime: 60_000 })) })
  const equipment = new Map(details.flatMap(result => result.data ? [[result.data.id, result.data] as const] : []))
  const loadError = lists.error || items.error || allocations.error || details.find(result => result.error)?.error
  const loading = lists.isLoading || allocations.isLoading || !!packlist && items.isLoading || details.some(result => result.isLoading)
  const disabled = busy || pending || !!storageError || !!loadError || loading
  const rows = [...(items.data || [])].sort((a, b) => {
    const first = equipment.get(a.equipment_id); const second = equipment.get(b.equipment_id)
    return (first?.location || '').localeCompare(second?.location || '') || (first?.name || a.equipment_id).localeCompare(second?.name || b.equipment_id)
  })
  const candidates = (allocations.data || []).filter(row => row.status !== 'released' && !(items.data || []).some(item => !item.reconciliation_required && item.allocation_id === row.id))
  // Jede Zuweisung darf nur auf einer Packliste stehen.
  const contents = useQueries({ queries: (lists.data || []).map(row => ({ queryKey: ['packing-items', scope, project.id, row.id], queryFn: () => projectPacking.items(project.id, row.id) })) })
  const listed = new Set(contents.flatMap(result => result.data || []).filter(item => !item.reconciliation_required).map(item => item.allocation_id))
  const free = contents.every(result => result.data) ? candidates.filter(row => !listed.has(row.id)) : []
  async function bindAll(packlistId: string) {
    try { for (const allocation of free) await projectPacking.bind(project.id, packlistId, allocation) }
    catch (failure) { await refresh(); throw failure }
  }
  async function refresh() {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['project-packing', scope, project.id] }),
      queryClient.invalidateQueries({ queryKey: ['packing-items', scope, project.id] }),
      queryClient.invalidateQueries({ queryKey: ['packing-allocations', scope, project.id] }),
      queryClient.invalidateQueries({ queryKey: ['project-equipment', project.id] }),
      queryClient.invalidateQueries({ queryKey: ['location-selector'] }),
      queryClient.invalidateQueries({ queryKey: ['located-stock'] }),
      queryClient.invalidateQueries({ queryKey: ['equipment-stock'] }),
    ])
  }
  async function run(operation: () => Promise<DamagedReturn | null | void>) {
    if (lock.current) return false
    lock.current = true; setBusy(true); setError(''); setSuccess('')
    try { const damage = await operation(); if (damage) setDamages(known => [...known, damage]); setSuccess('Packänderung bestätigt.'); await refresh(); return true }
    catch (failure) { setError(rentalError(failure)); return false }
    finally { lock.current = false; setBusy(false) }
  }
  return <section className="packingFlow" aria-label="Projektpacklisten">
    <header><h3>Packlisten</h3><Link to={`/warehouse/flightcases/dispatches?project=${project.id}`}>Case-Ausgaben dieses Projekts</Link><button className="btn btn--secondary" disabled={disabled || !rows.length} onClick={() => window.print()}>Packliste drucken</button></header>


    {(error || storageError) && <p role="alert">{error || storageError}</p>}
    {success && <p role="status">{success}</p>}
    <DamageRepairOffers damages={damages} />
    {loadError && <div role="alert">{rentalError(loadError)} <button onClick={() => { void refresh(); void queryClient.invalidateQueries({ queryKey: ['packing-equipment', scope] }) }}>Packdaten erneut laden</button></div>}
    {pending && <div role="alert"><p>Eine Packänderung ist unbestätigt. Weitere Änderungen sind bis zur Bestätigung gesperrt.</p>
      <button className="btn btn--primary" disabled={busy} onClick={() => void run(() => projectPacking.retry(project.id))}>Packänderung erneut senden</button></div>}

    {loading && <p>Packdaten werden geladen…</p>}
    <div className="packingToolbar">{packlist ? <>
      <label>Packliste <select aria-label="Packliste" disabled={busy} value={packlist.id} onChange={event => setSelected(event.target.value)}>
        {lists.data?.map(row => <option key={row.id} value={row.id}>{row.name} ({packingStatus(row.status)})</option>)}
      </select></label>


      <button className="btn btn--secondary" disabled={disabled} onClick={() => void run(() => projectPacking.status(project.id, packlist, packlist.status === 'complete' ? 'packing' : 'complete'))}>{packlist.status === 'complete' ? 'Wieder öffnen' : 'Packliste abschließen'}</button>
      <details ref={bindDetails}><summary>Material hinzufügen</summary><form onSubmit={event => { event.preventDefault(); const allocation = free.find(row => row.id === allocationId); if (allocation) void run(async () => { await projectPacking.bind(project.id, packlist.id, allocation); setAllocationId(''); if (bindDetails.current) bindDetails.current.open = false }) }}>
        <fieldset disabled={disabled || packlist.status === 'complete'}><legend>Zugewiesenes Material hinzufügen</legend>
          <label>Projektzuweisung <select aria-label="Projektzuweisung" required value={allocationId} onChange={event => setAllocationId(event.target.value)}>
            <option value="">Bitte auswählen</option>
            {free.map(row => <option key={row.id} value={row.id}>{equipment.get(row.equipment_id)?.name || row.equipment_id} · {row.quantity} Stück · {packingSource(row.source_kind)}{row.allocated_from && row.allocated_until ? ` · ${spanText(row.allocated_from, row.allocated_until)}` : ''}</option>)}
          </select></label>
          <p>Ein Gerät wird immer mit der ganzen Menge übernommen und steht nur auf einer Packliste.</p>
          <button className="btn btn--primary" disabled={!free.some(row => row.id === allocationId)}>Zuweisung zur Packliste hinzufügen</button>
          {free.length > 1 && <button type="button" className="btn btn--secondary" onClick={() => void run(async () => { await bindAll(packlist.id); if (bindDetails.current) bindDetails.current.open = false })}>Alle {free.length} übernehmen</button>}
        </fieldset>
      </form></details>
      <details open={!!onVerifyReady}><summary>Barcodeprüfung</summary><PackingBarcodeForm projectId={project.id} packlistId={packlist.id} items={rows} equipment={equipment} disabled={disabled || packlist.status === 'complete'} run={run} onVerifyReady={onVerifyReady} /></details>
      {!rows.length && !loading && <p>Diese Packliste enthält noch keine Positionen.</p>}

    </> : !loading && <p>Noch keine Packliste angelegt.</p>}
    <details open={!packlist}><summary>Neue Packliste</summary><form onSubmit={event => { event.preventDefault(); void run(async () => { const id = await projectPacking.create(project.id, name); setSelected(id); setName(''); if (takeAll) await bindAll(id) }) }}>
      <fieldset disabled={disabled}><legend>Benannte Packliste anlegen</legend>
        <label>Name der Packliste <input required value={name} onChange={event => setName(event.target.value)} /></label>
        {free.length > 0 && <label className="packingTakeAll"><input type="checkbox" checked={takeAll} onChange={event => setTakeAll(event.target.checked)} /> {free.length === 1 ? 'Zugewiesenes Gerät' : `Alle ${free.length} zugewiesenen Geräte`} gleich übernehmen</label>}
        <button className="btn btn--primary" disabled={!name.trim()}>Packliste anlegen</button>
      </fieldset>
    </form></details>
    {onPlanNeeded && <button className="btn btn--secondary" onClick={onPlanNeeded}>Bedarf planen</button>}
    </div>
      {rows.map((item, index) => <div key={item.id}>
        {(index === 0 || equipment.get(rows[index - 1].equipment_id)?.location !== equipment.get(item.equipment_id)?.location) && <h4 className="packingLocation">{equipment.get(item.equipment_id)?.location || 'Lagerort unbekannt'}</h4>}
        <PackingItemCard key={`${item.id}:${item.packing_revision}:${item.quantity_checked_out}:${item.outstanding}:${item.quantity_consumed}`} item={item} equipment={equipment.get(item.equipment_id)}
          projectId={project.id} allocations={candidates} disabled={disabled || packlist?.status === 'complete'} run={run} />
      </div>)}
    {createPortal(<div className="packingPrint"><h1>{packlist?.name || 'Packliste'}</h1><p>{project.name} · {projectPeriodText(project)}</p>
      <table><thead><tr><th>Lagerort / Equipment</th><th>Barcode</th><th>Geplant</th><th>Gepackt</th><th>Ausgegeben</th><th>Zurück OK / beschädigt</th><th>Ausstehend</th><th>Status</th></tr></thead>
        <tbody>{rows.map(item => <tr key={item.id}><td>{equipment.get(item.equipment_id)?.location}<br />{equipment.get(item.equipment_id)?.name || item.equipment_id}</td>
          <td>{equipment.get(item.equipment_id)?.barcode}</td><td>{item.quantity_planned}</td><td>{item.quantity_packed}</td><td>{item.quantity_checked_out}</td>
          <td>{item.quantity_returned - item.quantity_consumed} / {item.quantity_damaged}{item.quantity_consumed > 0 && `, ${item.quantity_consumed} verbraucht`}</td><td>{item.outstanding}</td><td>{packingStatus(item.status)}{item.reconciliation_required ? ' · Abgleich erforderlich' : ''}</td></tr>)}</tbody>
      </table></div>, document.body)}
  </section>
}
export default PackingListTab
