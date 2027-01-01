import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { FolderOpen } from 'lucide-react'
import { projectApi } from '../../services/api'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { displayCalendarDate, type ProjectView } from '../../services/projectReads'
import { momentText } from '../../utils/berlinTime'
import { useCustomers } from './useCustomers'
import { Project, ProjectStatus, PROJECT_STATUS_OPTIONS, PROJECT_STATUS_LABELS } from '../../types/project'
import { generateCSV, downloadCSV, formatDateForExport } from '../../utils/csvExport'
import { ProjectTable } from './ProjectTable'
import '../../styles/modulePage.scss'
import './ProjectList.scss'

const OPEN: ProjectStatus[] = ['inquiry', 'offer_sent', 'confirmed', 'in_preparation', 'active']
const VIEWS: { id: ProjectView; label: string; hint: string; empty: string; statuses: ProjectStatus[] }[] = [
  { id: 'current', label: 'Aktuell', hint: 'Laufende und kommende Projekte, das nächste zuerst.', empty: 'Gerade steht nichts an', statuses: OPEN },
  { id: 'due', label: 'Abschließen & abrechnen', hint: 'Diese Projekte sind vorbei, aber noch nicht abgeschlossen oder abgerechnet.', empty: 'Alles abgeschlossen und abgerechnet', statuses: [...OPEN, 'completed'] },
  { id: 'done', label: 'Erledigt', hint: 'Abgerechnete, archivierte und stornierte Projekte.', empty: 'Noch keine erledigten Projekte', statuses: ['invoiced', 'archived', 'cancelled'] },
  { id: 'all', label: 'Alle', hint: 'Alle Projekte, das späteste zuerst.', empty: 'Noch keine Projekte', statuses: PROJECT_STATUS_OPTIONS.map(option => option.value) },
]
const LIMIT = 20
const HEADERS = [
  { key: 'name', label: 'Projektname' }, { key: 'contact_name', label: 'Kunde' }, { key: 'status', label: 'Status' }, { key: 'start_date', label: 'Startdatum' },
  { key: 'end_date', label: 'Enddatum' }, { key: 'budget', label: 'Budget' }, { key: 'location', label: 'Ort' }, { key: 'description', label: 'Beschreibung' },
]

function ProjectListPage() {
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const [page, setPage] = useState(1)
  const search = params.get('q') ?? ''
  const [text, setText] = useState(search)
  const [status, setStatus] = useState<ProjectStatus | ''>('')
  const view = VIEWS.find(entry => entry.id === params.get('view')) ?? VIEWS[0]

  // Ansicht und Suchwort wechseln gemeinsam, sonst fragt die Liste kurz nach einer falschen Mischung.
  const openView = (id: ProjectView, term = search) => {
    setParams({ ...(id === 'current' ? {} : { view: id }), ...(term ? { q: term } : {}) }, { replace: true })
    setPage(1)
    if (status && !VIEWS.find(entry => entry.id === id)!.statuses.includes(status)) setStatus('')
  }
  // Wer sucht, meint alle Projekte, nicht nur die der geöffneten Ansicht.
  useEffect(() => {
    const term = text.trim()
    if (term === search) return
    const timer = setTimeout(() => openView(!search ? 'all' : !term ? 'current' : view.id, term), 300)
    return () => clearTimeout(timer)
  })

  const counts = useQuery({ queryKey: ['project-list', 'counts'], queryFn: projectApi.counts, staleTime: 60_000 })
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: ['project-list', view.id, page, search, status],
    queryFn: ({ signal }) => projectApi.list(page, LIMIT, { search, status, view: view.id, signal }),
    staleTime: 60_000,
    // Beim Blättern bleiben die Zeilen stehen, beim Wechsel der Ansicht wären es die falschen.
    placeholderData: (previous, query) => query?.queryKey[1] === view.id ? previous : undefined,
  })
  const projects = data?.items ?? [], pages = Math.max(1, Math.ceil((data?.total ?? 0) / LIMIT))
  const customers = useCustomers(projects)
  const clientName = (project: Project) => (project.customer_id && customers[project.customer_id]?.name) || project.contact_name || ''
  const filtered = !!search || !!status, first = !filtered && counts.data?.all === 0

  const exportProjects = () => downloadCSV(generateCSV(HEADERS, projects.map(p => ({
    name: p.name || '',
    contact_name: clientName(p),
    status: PROJECT_STATUS_LABELS[p.status] || p.status || '',
    start_date: p.start_at ? momentText(p.start_at) : p.start_date ? displayCalendarDate(p.start_date) : '',
    end_date: p.end_at ? momentText(p.end_at) : p.end_date ? displayCalendarDate(p.end_date) : '',
    budget: p.budget != null ? String(p.budget) : '',
    location: [p.venue_name, p.venue_address].filter(Boolean).join(', '),
    description: p.description || '',
  }))), `projekte_export_${formatDateForExport()}.csv`)

  return (
    <div className="project-list-page module-ui">
      <header className="module-head">
        <div><h1 className="page-title">Projekte</h1><p className="module-hint">{view.hint}</p></div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={() => navigate('/calendar')}>Kalender</button>
          <button type="button" className="btn btn--secondary" title="Speichert die angezeigten Projekte als Tabelle" onClick={exportProjects} disabled={projects.length === 0}>Exportieren</button>
          <button type="button" className="btn btn--primary" onClick={() => navigate('/projects/new')}>+ Neues Projekt</button>
        </div>
      </header>

      <div className="module-tabs" role="tablist" aria-label="Ansicht">
        {VIEWS.map(entry => (
          <button key={entry.id} type="button" role="tab" aria-selected={entry.id === view.id} onClick={() => openView(entry.id)}>
            {entry.label}{counts.data && <span className={`viewCount ${entry.id === 'due' && counts.data.due > 0 ? 'viewCount--due' : ''}`}>{counts.data[entry.id]}</span>}
          </button>
        ))}
      </div>

      <div className="projectFilters">
        <Input type="text" aria-label="Projekte suchen" placeholder="Nach Projektname oder Beschreibung suchen..." value={text} onChange={event => setText(event.target.value)} />
        <Select aria-label="Status" value={status} onChange={event => { setStatus(event.target.value as ProjectStatus | ''); setPage(1) }}
          options={[{ value: '', label: 'Jeder Status' }, ...PROJECT_STATUS_OPTIONS.filter(option => view.statuses.includes(option.value))]} />
      </div>

      {error ? (
        <ErrorState variant="generic" title="Fehler beim Laden der Projekte" description="Die Projektdaten konnten nicht geladen werden. Bitte versuchen Sie es erneut." onRetry={() => void refetch()} compact />
      ) : isLoading ? (
        <SkeletonTable rows={6} columns={5} />
      ) : projects.length === 0 ? (
        <EmptyState
          icon={FolderOpen}
          title={first ? 'Noch keine Projekte' : filtered ? 'Kein Projekt gefunden' : view.empty}
          description={first ? 'Erstelle dein erstes Projekt um Equipment, Crew und Rechnungen an einem Ort zu verwalten.' : filtered ? 'Bitte Suche oder Status ändern.' : view.hint}
          action={first ? { label: '+ Erstes Projekt erstellen', href: '/projects/new' } : undefined}
          tip={first ? 'Tipp: Nutze Ctrl+K → "Neues Projekt" für schnellen Zugriff.' : undefined}
        />
      ) : <>
        <ProjectTable projects={projects} view={view.id} clientName={clientName} />
        {pages > 1 && (
          <nav className="projectPager" aria-label="Seiten">
            <button type="button" className="btn btn--secondary btn--sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>Vorherige</button>
            <span>Seite {page} von {pages}</span>
            <button type="button" className="btn btn--secondary btn--sm" disabled={page >= pages} onClick={() => setPage(page + 1)}>Nächste</button>
          </nav>
        )}
      </>}
    </div>
  )
}

export default ProjectListPage
