import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { usePermissions } from '../../services/roles'
import { transportApi, transportError } from '../../services/transport'
import { TourList } from './TourList'
import { formatCents, formatKm } from './transportFormat'
import { useCanManageTransport } from './useTransport'
import { VehicleTable } from './VehicleTable'
import './Transport.scss'

const TABS = ['mine', 'tours', 'vehicles'] as const
type Tab = typeof TABS[number]

function MonthSummary() {
  const now = new Date()
  const from = new Date(now.getFullYear(), now.getMonth(), 1), to = new Date(now.getFullYear(), now.getMonth() + 1, 1)
  const { data, error } = useQuery({ queryKey: ['transport', 'summary', from.toISOString()], queryFn: () => transportApi.summary(from, to) })
  if (error) return <p role="alert" className="transport-notice transport-notice--danger">Übersicht konnte nicht geladen werden: {transportError(error)}</p>
  const stats = [
    ['Offene Touren', data && String(data.open_orders)],
    ['Abgeschlossen diesen Monat', data && String(data.completed_orders)],
    ['Gefahren diesen Monat', data && formatKm(data.km_driven)],
    ['Kosten diesen Monat', data && formatCents(data.cost_cents)],
  ]
  return (
    <div className="stats-grid">
      {stats.map(([label, value]) => (
        <div key={label} className="stat-card"><div className="stat-card__label">{label}</div><p className="stat-card__value">{value ?? '…'}</p></div>
      ))}
    </div>
  )
}

function TransportPage() {
  const [params, setParams] = useSearchParams()
  const [showRetired, setShowRetired] = useState(false)
  const canManage = useCanManageTransport()
  const { role, write } = usePermissions()
  // Fahrer beginnen mit ihren eigenen Touren, die Disposition mit der Übersicht.
  const start: Tab = role === 'user' ? 'mine' : 'tours'
  const tab = (write ? TABS : TABS.filter(value => value !== 'mine')).find(value => value === params.get('tab')) ?? start
  const tabButton = (value: Tab, label: string) => (
    <button type="button" role="tab" aria-selected={tab === value} className={`tab-button ${tab === value ? 'tab-button--active' : ''}`}
      onClick={() => setParams(value === start ? {} : { tab: value }, { replace: true })}>{label}</button>
  )
  return (
    <div className="transport-module">
      <div className="page-header">
        <div>
          <h1 className="page-title">Transport</h1>
          <p className="page-subtitle">Touren planen und Fahrzeuge verwalten</p>
        </div>
        {canManage && (
          <div className="transport-actions">
            <Link className="btn btn--secondary" to="/transport/new-vehicle">Neues Fahrzeug</Link>
            <Link className="btn btn--primary" to="/transport/new-tour">Neue Tour</Link>
          </div>
        )}
      </div>
      {tab !== 'mine' && <MonthSummary />}
      <div className="tabs" role="tablist" aria-label="Transportbereiche">
        {write && tabButton('mine', 'Meine Touren')}
        {tabButton('tours', role === 'user' ? 'Alle Touren' : 'Touren')}
        {tabButton('vehicles', 'Fahrzeuge')}
      </div>
      {tab === 'mine'
        ? <TourList key="mine" id="my-tours" mine emptyText="Für diese Auswahl ist Ihnen keine Tour zugeordnet. Fehlt eine Tour, bitte bei der Disposition nachfragen, ob Ihr Benutzerkonto mit Ihrem Crew-Eintrag verknüpft ist." />
        : tab === 'tours'
        ? <TourList id="transport-tours" emptyText="Es wurde noch keine Tour geplant." />
        : (
          <>
            <label className="transport-check"><input type="checkbox" checked={showRetired} onChange={event => setShowRetired(event.target.checked)} /> Stillgelegte Fahrzeuge anzeigen</label>
            <VehicleTable showRetired={showRetired} />
          </>
        )}
    </div>
  )
}

export default TransportPage
