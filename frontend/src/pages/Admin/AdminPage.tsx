import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { backupApi } from '../../services/backups'
import { equipmentApi, projectApi } from '../../services/api'
import { userApi, type ManagedUser, type UserRole } from '../../services/auth'
import './Admin.scss'

const ROLE_LABELS: Record<UserRole, string> = {
  admin: 'Administrator',
  manager: 'Manager',
  user: 'Mitarbeiter',
  viewer: 'Nur Lesen',
}

function countValue(value: number | undefined, loading: boolean, failed: boolean): string {
  if (loading) return '…'
  if (failed || value === undefined) return '—'
  return value.toLocaleString('de-DE')
}

function formatDate(value: string): string {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? 'Ungültiges Datum' : date.toLocaleString('de-DE')
}

function endpointState(loading: boolean, failed: boolean): { label: string; color: string } {
  if (loading) return { label: 'Wird geprüft', color: 'var(--color-text-secondary)' }
  if (failed) return { label: 'Nicht erreichbar', color: 'var(--color-danger-text)' }
  return { label: 'Erreichbar', color: 'var(--color-success-text)' }
}

function AdminPage() {
  const equipmentQuery = useQuery({
    queryKey: ['admin', 'equipment-count'],
    queryFn: () => equipmentApi.list({ limit: 1, offset: 0 }),
    staleTime: 60_000,
  })
  const projectsQuery = useQuery({
    queryKey: ['admin', 'project-count'],
    queryFn: () => projectApi.list(1, 1),
    staleTime: 60_000,
  })
  const usersQuery = useQuery({
    queryKey: ['users'],
    queryFn: userApi.list,
    staleTime: 60_000,
  })
  const backupsQuery = useQuery({
    queryKey: ['system', 'backups'],
    queryFn: backupApi.list,
    staleTime: 30_000,
  })

  const users = (usersQuery.data ?? []).filter(user => !user.anonymized_at)
  const activeUsers = users.filter(user => user.is_active).length
  const backups = backupsQuery.data ?? []
  const lastBackup = backups[0]
  const isRefreshing = equipmentQuery.isFetching || projectsQuery.isFetching || usersQuery.isFetching || backupsQuery.isFetching
  const sources = [
    { name: 'Equipment', description: 'Inventar-Service', query: equipmentQuery },
    { name: 'Projekte', description: 'Projekt-Service', query: projectsQuery },
    { name: 'Benutzer', description: 'Auth-Service', query: usersQuery },
    { name: 'Backups', description: 'System-Sicherungen', query: backupsQuery },
  ]

  const refresh = () => {
    equipmentQuery.refetch()
    projectsQuery.refetch()
    usersQuery.refetch()
    backupsQuery.refetch()
  }

  return (
    <div className="adminPage">
      <div className="header">
        <div>
          <h1 className="title">Betrieb &amp; Verwaltung</h1>
          <p className="subtitle">Aktuelle Bestandsdaten und erreichbare Verwaltungsfunktionen.</p>
        </div>
        <button className="btn btn--sm btn--primary" onClick={refresh} disabled={isRefreshing}>
          {isRefreshing ? 'Wird aktualisiert…' : 'Daten aktualisieren'}
        </button>
      </div>

      <section className="section">
        <h2 className="sectionTitle">Übersicht</h2>
        <div className="statsCards">
          <div className="statCard">
            <div className="statLabel">Equipment</div>
            <div className="statValue">{countValue(equipmentQuery.data?.total, equipmentQuery.isLoading, equipmentQuery.isError)}</div>
            <p className="progressText">Datensätze im Inventar</p>
          </div>
          <div className="statCard">
            <div className="statLabel">Projekte</div>
            <div className="statValue">{countValue(projectsQuery.data?.total, projectsQuery.isLoading, projectsQuery.isError)}</div>
            <p className="progressText">Gesamt erfasst</p>
          </div>
          <div className="statCard">
            <div className="statLabel">Aktive Benutzer</div>
            <div className="statValue">{countValue(usersQuery.isSuccess ? activeUsers : undefined, usersQuery.isLoading, usersQuery.isError)}</div>
            <p className="progressText">von {usersQuery.isSuccess ? users.length : '—'} Konten</p>
          </div>
          <div className="statCard">
            <div className="statLabel">Backups</div>
            <div className="statValue">{countValue(backupsQuery.isSuccess ? backups.length : undefined, backupsQuery.isLoading, backupsQuery.isError)}</div>
            <p className="progressText">{lastBackup ? `Letztes: ${formatDate(lastBackup.created_at)}` : backupsQuery.isSuccess ? 'Noch keine Sicherung vorhanden' : 'Status nicht verfügbar'}</p>
          </div>
        </div>
      </section>

      <section className="section">
        <div className="sectionHeader">
          <h2 className="sectionTitle">Datenquellen</h2>
          <span style={{ color: 'var(--color-text-secondary)', fontSize: 'var(--font-size-sm)' }}>Status der tatsächlich abgefragten APIs</span>
        </div>
        <div className="servicesGrid">
          {sources.map(source => {
            const state = endpointState(source.query.isLoading, source.query.isError)
            return (
              <div key={source.name} className="serviceCard">
                <div className="serviceHeader">
                  <div className="serviceName">{source.name}</div>
                  <div className="statusIndicator" style={{ backgroundColor: state.color }} />
                </div>
                <div style={{ fontSize: 'var(--font-size-sm)', color: 'var(--color-text-secondary)' }}>{source.description}</div>
                <div className="serviceMetrics" style={{ marginTop: 'var(--spacing-3)' }}>
                  <div className="metric"><span className="metricLabel">Status:</span><span className="metricValue" style={{ color: state.color }}>{state.label}</span></div>
                </div>
              </div>
            )
          })}
        </div>
      </section>

      <section className="section">
        <div className="sectionHeader">
          <h2 className="sectionTitle">Benutzer ({usersQuery.isSuccess ? users.length : '—'})</h2>
          <Link className="btn btn--sm btn--primary" to="/settings/users">Benutzer verwalten</Link>
        </div>
        {usersQuery.isError ? (
          <p style={{ color: 'var(--color-danger-text)' }}>Die Benutzerliste konnte nicht geladen werden.</p>
        ) : usersQuery.isLoading ? (
          <p style={{ color: 'var(--color-text-secondary)' }}>Benutzer werden geladen…</p>
        ) : users.length === 0 ? (
          <p style={{ color: 'var(--color-text-secondary)' }}>Keine Benutzer vorhanden.</p>
        ) : (
          <div style={{ overflowX: 'auto' }}>
            <table style={{ width: '100%', borderCollapse: 'collapse' }}>
              <thead><tr style={{ borderBottom: '1px solid var(--color-border)' }}><th style={{ textAlign: 'left', padding: 'var(--spacing-3)' }}>Name</th><th style={{ textAlign: 'left', padding: 'var(--spacing-3)' }}>E-Mail</th><th style={{ textAlign: 'left', padding: 'var(--spacing-3)' }}>Rolle</th><th style={{ textAlign: 'left', padding: 'var(--spacing-3)' }}>Status</th></tr></thead>
              <tbody>{users.map((user: ManagedUser) => (
                <tr key={user.id} style={{ borderBottom: '1px solid var(--color-border)' }}>
                  <td style={{ padding: 'var(--spacing-3)' }}>{user.first_name} {user.last_name}</td>
                  <td style={{ padding: 'var(--spacing-3)', color: 'var(--color-text-secondary)' }}>{user.email}</td>
                  <td style={{ padding: 'var(--spacing-3)' }}>{ROLE_LABELS[user.role]}</td>
                  <td style={{ padding: 'var(--spacing-3)' }}><span className={user.is_active ? 'badge badge--success' : 'badge badge--danger'}>{user.is_active ? 'Aktiv' : 'Gesperrt'}</span></td>
                </tr>
              ))}</tbody>
            </table>
          </div>
        )}
      </section>

      <section className="section">
        <h2 className="sectionTitle">Verwaltung</h2>
        <div className="servicesGrid">
          <Link className="serviceCard" to="/settings/company"><div className="serviceName">Firmendaten</div><p className="progressText">Anschrift, Kontaktdaten und Unternehmensangaben</p></Link>
          <Link className="serviceCard" to="/settings/email"><div className="serviceName">E-Mail-Versand</div><p className="progressText">SMTP-Verbindung konfigurieren und prüfen</p></Link>
          <Link className="serviceCard" to="/settings/backups"><div className="serviceName">Sicherungen</div><p className="progressText">Backups erstellen, laden und herunterladen</p></Link>
          <Link className="serviceCard" to="/settings/modules"><div className="serviceName">Module</div><p className="progressText">Sichtbare Funktionsbereiche verwalten</p></Link>
        </div>
      </section>
    </div>
  )
}

export default AdminPage
