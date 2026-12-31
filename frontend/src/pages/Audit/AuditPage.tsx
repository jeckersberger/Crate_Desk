import { useState } from 'react'
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { useUserNames } from '../../hooks/useUserNames'
import { auditLog, type AuditFilter } from '../../services/audit'
import { AUDIT_ACTION_LABELS, AUDIT_ENTITY_LABELS } from '../../services/auditLabels'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { toast } from '../../utils/toasts'
import { Loaded, Pager } from '../Invoices/financeViews'
import { AuditTable } from './AuditTable'
import { ChainResult } from './ChainResult'

const PER_PAGE = 25
const options = (labels: Record<string, string>) => Object.entries(labels).map(([value, label]) => ({ value, label })).sort((a, b) => a.label.localeCompare(b.label, 'de'))
const ACTIONS = options(AUDIT_ACTION_LABELS)
const ENTITIES = options(AUDIT_ENTITY_LABELS)

function AuditPage() {
  const { manage } = usePermissions()
  if (!manage) return <ErrorState title="Kein Zugriff" description="Das Protokoll können nur Administratoren und Manager einsehen." />
  return <AuditLogView />
}

function AuditLogView() {
  const [filter, setFilter] = useState<AuditFilter>({})
  const [page, setPage] = useState(1)
  const { users, nameOf } = useUserNames()
  const reversed = !!filter.fromDay && !!filter.toDay && filter.fromDay > filter.toDay
  const entries = useQuery({
    queryKey: ['audit', filter, page],
    queryFn: () => auditLog.list(filter, page, PER_PAGE),
    placeholderData: keepPreviousData,
    enabled: !reversed,
  })
  const check = useMutation({ mutationFn: auditLog.verify })
  const download = useMutation({
    mutationFn: () => auditLog.export(filter),
    onError: error => { toast.error('Protokoll konnte nicht heruntergeladen werden', wireError(error)) },
  })
  const change = (values: AuditFilter) => { setFilter(current => ({ ...current, ...values })); setPage(1) }
  const filtered = Object.values(filter).some(Boolean)

  return (
    <div className="module-ui finance-ui">
      <header className="module-head">
        <div>
          <h1>Protokoll</h1>
          <p className="module-hint">Wer hat wann etwas angelegt, geändert oder gelöscht. Einträge lassen sich nachträglich weder ändern noch löschen.</p>
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={() => check.mutate()} disabled={check.isPending}>{check.isPending ? 'Wird geprüft…' : 'Auf Lücken prüfen'}</button>
          <button type="button" className="btn btn--primary" onClick={() => download.mutate()} disabled={download.isPending || reversed}>{download.isPending ? 'Wird erstellt…' : 'Als CSV herunterladen'}</button>
        </div>
      </header>

      {check.error && <ErrorState compact title="Prüfung konnte nicht durchgeführt werden" description={wireError(check.error)} onRetry={() => check.mutate()} />}
      {check.data && <ChainResult result={check.data} onClose={check.reset} />}

      <section className="module-filters" aria-label="Filter">
        <Select id="audit-action" label="Vorgang" placeholder="Alle Vorgänge" options={ACTIONS} value={filter.action ?? ''} onChange={event => change({ action: event.target.value })} />
        <Select id="audit-entity" label="Bereich" placeholder="Alle Bereiche" options={ENTITIES} value={filter.entityType ?? ''} onChange={event => change({ entityType: event.target.value })} />
        <Select id="audit-user" label="Benutzer" placeholder="Alle Benutzer" options={users.map(user => ({ value: user.id, label: nameOf(user.id) }))} value={filter.userId ?? ''} onChange={event => change({ userId: event.target.value })} />
        <Input id="audit-from" label="Von" type="date" value={filter.fromDay ?? ''} onChange={event => change({ fromDay: event.target.value })} />
        <Input id="audit-to" label="Bis" type="date" value={filter.toDay ?? ''} error={reversed ? 'Das Ende liegt vor dem Anfang.' : undefined} onChange={event => change({ toDay: event.target.value })} />
      </section>

      {!reversed && (
        <Loaded query={entries} failed="Protokoll konnte nicht geladen werden">
          {data => data.items.length === 0
            ? <p className="module-hint">{filtered ? 'Keine Einträge für diese Auswahl.' : 'Noch keine Einträge. Ab jetzt wird jede Änderung hier festgehalten.'}</p>
            : <><AuditTable entries={data.items} nameOf={nameOf} /><Pager page={page} perPage={PER_PAGE} total={data.total} onChange={setPage} /></>}
        </Loaded>
      )}
    </div>
  )
}

export default AuditPage
