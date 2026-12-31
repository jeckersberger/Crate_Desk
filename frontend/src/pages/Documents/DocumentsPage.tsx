import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { SkeletonKPI, SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { apiErrorMessage } from '../../services/apiError'
import { DOCUMENT_STATUSES, DOCUMENT_STATUS_LABELS, DOCUMENT_TYPE_LABELS, documentApi, type BusinessDocument, type DocumentStatus } from '../../services/document'
import { usePermissions } from '../../services/roles'
import { useNotificationStore } from '../../stores/notificationStore'
import { dateWords } from '../../i18n/runtime'
import './Documents.scss'

const NEW_DOCUMENT_ACTIONS = [
  { type: 'delivery_note', label: 'Lieferschein', hint: 'Übergabe von Geräten an den Kunden' },
  { type: 'return_note', label: 'Rückgabeschein', hint: 'Rücknahme von Geräten' },
  { type: 'packing_list', label: 'Packliste', hint: 'Freie Packliste als Text' },
  { type: 'contract', label: 'Vertrag', hint: 'Vertragstext mit Anhängen' },
  { type: 'other', label: 'Sonstiges Dokument', hint: 'Freier Text oder Ablage für Dateien' },
]
const statusLabel = (status: string) => DOCUMENT_STATUS_LABELS[status as DocumentStatus] ?? status

function DocumentsPage() {
  const navigate = useNavigate()
  const { write } = usePermissions()
  const notify = useNotificationStore(state => state.addNotification)
  const [search, setSearch] = useState('')
  const [type, setType] = useState('')
  const [status, setStatus] = useState('')
  const [menuOpen, setMenuOpen] = useState(false)
  const menu = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const close = (event: MouseEvent) => { if (!menu.current?.contains(event.target as Node)) setMenuOpen(false) }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [])

  const { data: documents = [], isLoading, error, refetch } = useQuery({ queryKey: ['documents'], queryFn: documentApi.list })
  const download = useMutation({
    mutationFn: (item: BusinessDocument) => documentApi.download(item.id, `${item.document_number}.txt`),
    onError: () => notify('Das Dokument konnte nicht heruntergeladen werden.', 'error'),
  })

  const title = <h1 className="page-title">Dokumente</h1>
  if (isLoading) return <div className="documents-page"><div className="page-header">{title}</div><SkeletonKPI count={3} /><SkeletonTable rows={5} columns={5} /></div>
  if (error) return (
    <div className="documents-page">
      <div className="page-header">{title}</div>
      <div className="empty-state" role="alert">
        <h3 className="empty-state__title">Dokumente konnten nicht geladen werden</h3>
        <p className="empty-state__description">{apiErrorMessage(error, 'Bitte versuchen Sie es erneut.')}</p>
        <button className="btn btn--primary btn--sm" onClick={() => void refetch()}>Erneut versuchen</button>
      </div>
    </div>
  )

  const now = new Date()
  const thisMonth = documents.filter(item => { const created = new Date(item.created_at); return created.getMonth() === now.getMonth() && created.getFullYear() === now.getFullYear() })
  const count = (value: DocumentStatus) => documents.filter(item => item.status === value).length
  const term = search.trim().toLocaleLowerCase('de')
  const visible = documents.filter(item => (!type || item.type === type) && (!status || item.status === status) && (!term || `${item.title} ${item.document_number}`.toLocaleLowerCase('de').includes(term)))
  const filtered = !!(term || type || status)
  const types = [...new Set(documents.map(item => item.type))].sort()
  const stats: Array<[string, number]> = [['Dokumente gesamt', documents.length], ['Entwürfe', count('draft')], ['Versendet, ohne Unterschrift', count('sent')], [`Neu im ${now.toLocaleDateString(dateWords(), { month: 'long' })}`, thisMonth.length]]

  return (
    <div className="documents-page">
      <div className="page-header">
        <div>{title}<p className="page-subtitle">Lieferscheine, Verträge und weitere Unterlagen mit Dateianhängen</p></div>
        {write && (
          <div className="header-actions" ref={menu}>
            <button className="btn btn--primary" aria-expanded={menuOpen} onClick={() => setMenuOpen(open => !open)}>+ Neues Dokument</button>
            {menuOpen && (
              <div className="dropdown-menu">
                {NEW_DOCUMENT_ACTIONS.map(action => (
                  <button key={action.type} className="dropdown-menu__item" onClick={() => navigate(`/documents/new?type=${action.type}`)}>
                    <span className="dropdown-menu__content">
                      <span className="dropdown-menu__label">{action.label}</span>
                      <span className="dropdown-menu__hint">{action.hint}</span>
                    </span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
      </div>

      <div className="stats-grid">
        {stats.map(([label, value]) => <div className="stat-card" key={label}><div className="stat-card__label">{label}</div><div className="stat-card__value">{value}</div></div>)}
      </div>

      <div className="filters">
        <div className="filter-group">
          <label htmlFor="document-search" className="filter-label">Suche:</label>
          <input id="document-search" className="filter-select" type="search" value={search} onChange={event => setSearch(event.target.value)} placeholder="Titel oder Nummer" />
        </div>
        <div className="filter-group">
          <label htmlFor="type-filter" className="filter-label">Typ:</label>
          <select id="type-filter" className="filter-select" value={type} onChange={event => setType(event.target.value)}>
            <option value="">Alle Typen</option>
            {types.map(value => <option key={value} value={value}>{DOCUMENT_TYPE_LABELS[value] ?? value}</option>)}
          </select>
        </div>
        <div className="filter-group">
          <label htmlFor="status-filter" className="filter-label">Status:</label>
          <select id="status-filter" className="filter-select" value={status} onChange={event => setStatus(event.target.value)}>
            <option value="">Alle Status</option>
            {DOCUMENT_STATUSES.map(value => <option key={value} value={value}>{DOCUMENT_STATUS_LABELS[value]}</option>)}
          </select>
        </div>
      </div>

      {visible.length === 0 ? (
        <div className="empty-state">
          <h3 className="empty-state__title">{filtered ? 'Keine Dokumente gefunden' : 'Noch keine Dokumente'}</h3>
          <p className="empty-state__description">{filtered ? 'Kein Dokument entspricht der Auswahl.' : 'Legen Sie einen Lieferschein, einen Vertrag oder eine Ablage für Dateien an.'}</p>
          {filtered
            ? <button className="btn btn--sm btn--secondary" onClick={() => { setSearch(''); setType(''); setStatus('') }}>Filter zurücksetzen</button>
            : write && <button className="btn btn--primary btn--sm" onClick={() => navigate('/documents/new')}>Erstes Dokument anlegen</button>}
        </div>
      ) : (
        <>
          <div className="documents-count">{visible.length} {visible.length === 1 ? 'Dokument' : 'Dokumente'}{filtered && ' (gefiltert)'}</div>
          <div className="documents-table">
            <div className="table-header">
              {['Typ', 'Nummer', 'Titel', 'Status', 'Erstellt', 'Aktionen'].map(label => <div className="table-header__cell" key={label}>{label}</div>)}
            </div>
            <div className="table-body">
              {visible.map(item => (
                <div key={item.id} className="table-row" onClick={() => navigate(`/documents/${item.id}`)}>
                  <div className="table-cell" data-label="Typ">{DOCUMENT_TYPE_LABELS[item.type] ?? item.type}</div>
                  <div className="table-cell" data-label="Nummer"><span className="doc-number">{item.document_number}</span></div>
                  <div className="table-cell" data-label="Titel"><span className="doc-title">{item.title}</span></div>
                  <div className="table-cell" data-label="Status"><StatusBadge status={item.status} label={statusLabel(item.status)} /></div>
                  <div className="table-cell" data-label="Erstellt">{new Date(item.created_at).toLocaleDateString('de-DE')}</div>
                  <div className="table-cell" data-label="Aktionen">
                    <div className="action-group" onClick={event => event.stopPropagation()}>
                      {item.content && <button className="btn btn--sm btn--secondary" disabled={download.isPending} aria-label={`${item.document_number} herunterladen`} onClick={() => download.mutate(item)}>Download</button>}
                      <button className="btn btn--sm btn--primary" aria-label={`${item.document_number} ansehen`} onClick={() => navigate(`/documents/${item.id}`)}>Ansehen</button>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </div>
        </>
      )}
    </div>
  )
}

export default DocumentsPage
