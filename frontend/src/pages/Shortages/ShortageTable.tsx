import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { PackageCheck } from 'lucide-react'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Input } from '../../components/Form/Input'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { coverage, federationService, type Coverage } from '../../services/federation'
import { loadShortages, type EquipmentShortage } from '../../services/equipment'
import { wireError } from '../../services/moduleWire'
import { displayCalendarDate, localCalendarDate } from '../../services/projectReads'
import { loadProjectRefs } from '../../services/projects'
import { useAuthStore } from '../../stores/authStore'
import type { ProjectRef } from '../../types/projectCreation'
import { spanText } from '../../utils/berlinTime'
import type { PartnerSearchPreset } from '../Federation/loans/PartnerSearch'

export interface SubRentalPreset { item_description: string; quantity: number; equipment_id: string; start_date: string; end_date: string; project: ProjectRef | null }

const inDays = (days: number) => { const date = new Date(); return localCalendarDate(new Date(date.getFullYear(), date.getMonth(), date.getDate() + days)) }

function Covered({ pending, failed, cover, missing }: { pending: boolean; failed: boolean; cover: Coverage; missing: number }) {
  if (pending) return <>Wird geladen…</>
  if (failed) return <>Nicht verfügbar</>
  return <>
    {cover.rentals.length === 0 && '—'}
    {cover.rentals.map(rental => <div key={rental.id}>{rental.quantity} {rental.status === 'pending' ? 'angefragt' : 'zugesagt'}<small>{rental.partner_name}</small></div>)}
    {cover.confirmed > 0 && <strong className={missing > 0 ? 'is-warning' : undefined}>{missing > 0 ? `Noch ${missing} offen` : 'Gedeckt'}</strong>}
  </>
}

/** Echte Fehlmengen: Bedarf aller Projekte gegen den vermietbaren Bestand im gewählten Zeitraum. */
export function ShortageTable({ onSubRent, onAsk }: { onSubRent?: (preset: SubRentalPreset) => void; onAsk?: (preset: PartnerSearchPreset) => void }) {
  const session = useAuthStore(state => state.sessionId)
  const [from, setFrom] = useState(() => inDays(0))
  const [to, setTo] = useState(() => inDays(89))
  const [search, setSearch] = useState('')
  const shortages = useQuery({ queryKey: ['equipment-shortages', session, from, to], queryFn: () => loadShortages(from, to), retry: false })
  const rentals = useQuery({ queryKey: ['federation', 'rentals'], queryFn: federationService.subRentals })
  const rows = shortages.data ?? []
  const covered = (row: EquipmentShortage) => coverage(rentals.data ?? [], row.equipment_id, row.first_day, row.last_day)
  const stillMissing = (row: EquipmentShortage) => Math.max(0, row.missing - covered(row).confirmed)
  const projectIds = [...new Set(rows.flatMap(row => row.projects.map(project => project.project_id)))].sort()
  const projects = useQuery({ queryKey: ['project-refs', session, projectIds], queryFn: () => loadProjectRefs(projectIds), enabled: projectIds.length > 0 })
  const projectName = (id: string) => projects.data?.[id]?.name ?? (projects.isFetching ? 'Projekt wird geladen…' : projects.error ? 'Name nicht verfügbar' : 'Gelöschtes Projekt')

  const term = search.trim().toLocaleLowerCase('de')
  const visible = rows.filter(row => [row.equipment_name, ...row.projects.map(project => projects.data?.[project.project_id]?.name ?? '')].join(' ').toLocaleLowerCase('de').includes(term))
  const needed = (row: EquipmentShortage) => Math.max(1, stillMissing(row) - covered(row).requested)
  // Nur bei genau einem betroffenen Projekt ist die Zuordnung eindeutig.
  const onlyProject = (row: EquipmentShortage) => row.projects.length === 1 ? projects.data?.[row.projects[0].project_id] ?? null : null
  const subRent = (row: EquipmentShortage) => onSubRent?.({
    item_description: row.equipment_name, quantity: needed(row), equipment_id: row.equipment_id, start_date: row.first_day, end_date: row.last_day, project: onlyProject(row),
  })
  const ask = (row: EquipmentShortage) => onAsk?.({ search: row.equipment_name, quantity: needed(row), project: onlyProject(row), from: row.from, until: row.to })

  return (
    <>
      <div className="module-filters">
        <Input id="shortage-from" type="date" label="Von" value={from} onChange={event => setFrom(event.target.value)} />
        <Input id="shortage-to" type="date" label="Bis" value={to} onChange={event => setTo(event.target.value)} />
        <Input id="shortage-search" type="search" label="Gerät oder Projekt suchen" value={search} onChange={event => setSearch(event.target.value)} />
      </div>
      {shortages.isPending ? <SkeletonTable rows={5} columns={6} />
        : shortages.error ? <ErrorState title="Engpässe konnten nicht berechnet werden" description={wireError(shortages.error)} onRetry={() => void shortages.refetch()} />
        : rows.length === 0 ? <EmptyState icon={PackageCheck} title="Keine Engpässe" description={`Vom ${displayCalendarDate(from)} bis ${displayCalendarDate(to)} deckt der Bestand den Bedarf aller Projekte.`} />
        : <>
            <div className="module-stats">
              {([['Betroffene Geräte', rows.length], ['Fehlmenge gesamt', rows.reduce((sum, row) => sum + row.missing, 0)], ['Noch zu beschaffen', rentals.data ? rows.reduce((sum, row) => sum + stillMissing(row), 0) : '—'], ['Betroffene Projekte', projectIds.length]] as const)
                .map(([label, value]) => <div key={label} className="module-card"><span className="module-hint">{label}</span><strong>{value}</strong></div>)}
            </div>
            <p className="module-hint">Gerechnet wird mit Reservierungen, offenem Bedarf, gesperrtem Bestand sowie Rüst- und Pufferzeit. Benötigt ist die höchste gleichzeitige Menge im Zeitraum. Zumietungen zählen, wenn der Partner zugesagt hat und sie den ganzen Zeitraum abdecken. Leihgeräte verbundener Partner stehen als eigene Geräte im Projekt; verringern Sie dort die Menge des fehlenden Geräts, dann verschwindet der Engpass.</p>
            {rentals.error && <div className="module-alert" role="alert">Die Zumietungen konnten nicht geladen werden. Bereits zugemietete Mengen fehlen in der Liste. {wireError(rentals.error)}</div>}
            {visible.length === 0 ? <p className="module-hint">Kein Engpass passt zur Suche.</p> : (
              <div className="module-table-wrap">
                <table className="module-table">
                  <thead><tr><th>Gerät</th><th>Zeitraum</th><th className="is-number">Benötigt</th><th className="is-number">Vermietbar</th><th className="is-number">Fehlmenge</th><th>Zugemietet</th><th>Projekte</th>{onSubRent && <th>Aktion</th>}</tr></thead>
                  <tbody>
                    {visible.map(row => (
                      <tr key={row.equipment_id}>
                        <td><Link to={`/equipment/${row.equipment_id}`}>{row.equipment_name}</Link></td>
                        <td>{spanText(row.from, row.to)}</td>
                        <td className="is-number">{row.required}</td>
                        <td className="is-number">{row.capacity}</td>
                        <td className="is-number"><strong className="is-warning">{row.missing}</strong></td>
                        <td><Covered pending={rentals.isPending} failed={!!rentals.error} cover={covered(row)} missing={stillMissing(row)} /></td>
                        <td>{row.projects.length === 0 ? '—' : row.projects.map(project => (
                          <div key={project.project_id}>
                            <Link to={`/projects/${project.project_id}?tab=equipment`}>{projectName(project.project_id)}</Link>
                            <small>{[project.confirmed > 0 && `${project.confirmed} zugesagt`, project.open > 0 && `${project.open} offen`].filter(Boolean).join(', ')}</small>
                          </div>
                        ))}</td>
                        {onSubRent && <td><button type="button" className="btn btn--secondary btn--sm" aria-label={`${row.equipment_name} zumieten`} disabled={projects.isFetching} onClick={() => subRent(row)}>Zumieten</button>
                          {onAsk && <button type="button" className="btn btn--secondary btn--sm" aria-label={`${row.equipment_name} beim Partner suchen`} disabled={projects.isFetching} onClick={() => ask(row)}>Beim Partner suchen</button>}</td>}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </>}
    </>
  )
}
