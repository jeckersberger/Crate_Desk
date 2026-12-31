import { useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { projectApi } from '../../services/api'
import { canManageStock } from '../../services/equipmentStock'
import { wireError } from '../../services/moduleWire'
import ErrorState from '../../components/ErrorState/ErrorState'
import type { Project } from '../../types/project'
import { CopyProjectDialog } from './CopyProjectDialog'
import { ProjectNextStep } from './ProjectNextStep'
import { useCustomers } from './useCustomers'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { OverviewTab } from './tabs/OverviewTab'
import { TasksTab } from './tabs/TasksTab'
import { EquipmentTab } from './tabs/EquipmentTab'
import { CrewTab } from './tabs/CrewTab'
import { FinanceTab } from './tabs/FinanceTab'
import { TransportTab } from './tabs/TransportTab'
import { DocumentsTab } from './tabs/DocumentsTab'
import { HandoverTab } from './tabs/HandoverTab'
import { usePermissions } from '../../services/roles'
import { projectPeriodText } from '../../utils/berlinTime'
import { LateReturns } from './LateReturns'
import { useAuthStore } from '../../stores/authStore'
import { CommunicationTab } from './tabs/CommunicationTab'
import { HistoryTab } from './tabs/HistoryTab'
import './ProjectDetail.scss'

type TabId = 'overview' | 'tasks' | 'equipment' | 'crew' | 'finance' | 'transport' | 'documents' | 'handover' | 'communication' | 'history'

interface TabDef {
  id: TabId
  label: string
}

const TABS: TabDef[] = [
  { id: 'overview', label: 'Übersicht' },
  { id: 'tasks', label: 'Aufgaben' },
  { id: 'equipment', label: 'Equipment' },
  { id: 'crew', label: 'Crew' },
  { id: 'finance', label: 'Finanzen' },
  { id: 'transport', label: 'Transport' },
  { id: 'documents', label: 'Dokumente' },
  { id: 'handover', label: 'Übergaben' },
  { id: 'communication', label: 'Kommunikation' },
  { id: 'history', label: 'Verlauf' },
]

function ProjectDetailPage() {
  const navigate = useNavigate()
  const { id } = useParams<{ id: string }>()
  const [searchParams, setSearchParams] = useSearchParams()
  const requestedTab = searchParams.get('tab') === 'handovers' ? 'handover' : searchParams.get('tab')
  const { manage } = usePermissions()
  const tabs = TABS.filter(tab => manage || tab.id !== 'finance')
  const activeTab = tabs.find(tab => tab.id === requestedTab)?.id || 'overview'
  const setActiveTab = (tab: TabId) => setSearchParams(previous => { const next = new URLSearchParams(previous); next.set('tab', tab === 'handover' ? 'handovers' : tab); return next }, { replace: true })
  const session = useAuthStore(s => s.sessionId)

  const canManage = canManageStock(useAuthStore(s => s.token))
  const [copying, setCopying] = useState(false)

  const { data: loaded, isLoading, error, refetch } = useQuery<Project>({
    queryKey: ['project', session, id],
    queryFn: () => projectApi.getById(id!),
    enabled: !!id,
  })
  const customers = useCustomers(loaded ? [loaded] : [])
  const customer = loaded?.customer_id ? customers[loaded.customer_id] : undefined
  const project = loaded ? {
    ...loaded,
    client_name: customer?.name || loaded.contact_name || '',
    client_email: customer?.email || loaded.contact_email || '',
  } : null

  if (isLoading) {
    return <div className="loading">Wird geladen...</div>
  }

  if (error) {
    return <ErrorState title="Projekt konnte nicht geladen werden" description={wireError(error)} onRetry={() => void refetch()} />
  }

  if (!project) {
    return <div className="error">Projekt nicht gefunden</div>
  }

  const renderActiveTab = () => {
    switch (activeTab) {
      case 'overview': return <OverviewTab project={project} />
      case 'tasks': return <TasksTab project={project} />
      case 'equipment': return <EquipmentTab project={project} />
      case 'crew': return <CrewTab project={project} />
      case 'finance': return <FinanceTab project={project} />
      case 'transport': return <TransportTab project={project} />
      case 'documents': return <DocumentsTab project={project} />
      case 'handover': return <HandoverTab project={project} />
      case 'communication': return <CommunicationTab project={project} />
      case 'history': return <HistoryTab project={project} />
      default: return <OverviewTab project={project} />
    }
  }

  return (
    <div className="projectDetail">
      {/* Project Header */}
      <div className="header">
        <div className="headerLeft">
          <div className="headerInfo">
            {project.project_number && <p className="projectNumber">Projekt {project.project_number}</p>}
            <h1 className="projectName">{project.name}</h1>
            <div className="headerMeta">
              <StatusBadge status={project.status} />
              <span className="headerDates">
                {projectPeriodText(project)}
              </span>
              {project.client_name && (
                <span className="headerDates">
                  | {project.client_name}
                </span>
              )}
            </div>
          </div>
        </div>
        <div className="headerActions">
          <button
            className="btn btn--secondary"
            onClick={() => navigate('/projects')}
          >
            Zurück
          </button>
          {canManage && (
            <>
              <button type="button" className="btn btn--secondary" onClick={() => setCopying(true)}>Projekt kopieren</button>
              <button
                className="btn btn--secondary"
                onClick={() => navigate(`/projects/${id}/edit`)}
              >
                Bearbeiten
              </button>
              <ProjectNextStep project={project} />
            </>
          )}
        </div>
      </div>

      <LateReturns project={project} />

      {/* Tab Bar */}
      <div className="tabBar">
        {tabs.map((tab) => (
          <button
            key={tab.id}
            className={`tab ${activeTab === tab.id ? 'tabActive' : ''}`}
            aria-pressed={activeTab === tab.id}
            onClick={() => setActiveTab(tab.id)}
          >
            {tab.label}
          </button>
        ))}
      </div>

      {/* Tab Content */}
      <div className="tabContent">
        {renderActiveTab()}
      </div>
      {copying && <CopyProjectDialog project={project} onClose={() => setCopying(false)} onOpen={next => { setCopying(false); navigate(`/projects/${next}`) }} />}
    </div>
  )
}

export default ProjectDetailPage
