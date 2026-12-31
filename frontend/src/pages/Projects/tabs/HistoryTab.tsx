import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { Project } from '../../../types/project'
import { useUserNames } from '../../../hooks/useUserNames'
import { auditLog } from '../../../services/audit'
import { auditActionLabel, auditStepLabel } from '../../../services/auditLabels'
import { formatDateTime } from '../../../services/moduleWire'
import { usePermissions } from '../../../services/roles'
import { projectStatusLabel } from '../../../utils/statusLabels'
import { Loaded, Pager } from '../../Invoices/financeViews'

const PER_PAGE = 25

export function HistoryTab({ project }: { project: Project }) {
  const { manage } = usePermissions()
  const [page, setPage] = useState(1)
  const { nameOf } = useUserNames(manage)
  const history = useQuery({
    queryKey: ['audit', 'project', project.id, page],
    queryFn: () => auditLog.list({ entityType: 'project', entityId: project.id }, page, PER_PAGE),
    enabled: manage,
  })
  if (!manage) return <p className="module-hint">Den Verlauf können nur Administratoren und Manager einsehen.</p>
  return (
    <div className="module-ui finance-ui">
      <h3>Verlauf</h3>
      <Loaded query={history} failed="Verlauf konnte nicht geladen werden">
        {data => data.items.length === 0 ? <p className="module-hint">Für dieses Projekt ist noch nichts protokolliert.</p> : (
          <>
            <ol className="module-history">
              {data.items.map(entry => {
                const step = auditStepLabel('project', entry.step)
                return (
                  <li key={entry.id}>
                    <strong>{auditActionLabel(entry.action)}{step && `: ${step}`}{entry.details.status && ` (${projectStatusLabel(entry.details.status)})`}</strong>
                    <span>{formatDateTime(entry.createdAt)} · {nameOf(entry.userId)}</span>
                  </li>
                )
              })}
            </ol>
            <Pager page={page} perPage={PER_PAGE} total={data.total} onChange={setPage} />
          </>
        )}
      </Loaded>
    </div>
  )
}
