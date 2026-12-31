import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { projectApi } from '../../services/api'
import { businessDocuments } from '../../services/documentLayout'
import { formatDateTime } from '../../services/moduleWire'
import { confirmProject } from '../../services/projects'
import { PROJECT_STATUS_LABELS } from '../../types/project'
import type { Quote } from '../../types/invoice'
import { BusinessDocumentsCard } from '../Documents/BusinessDocumentsCard'
import { useCreateDocument, useSendDocument } from '../Documents/useDocumentActions'
import { Card, Loaded } from '../Invoices/financeViews'
import { useFinanceAction } from '../Invoices/useFinanceAction'

function Step({ title, done, children, action }: { title: string; done: boolean; children?: ReactNode; action?: ReactNode }) {
  return (
    <li>
      <div><strong>{title}</strong> {done && <StatusBadge status="confirmed" label="Erledigt" />}{children && <p className="module-hint">{children}</p>}</div>
      {action && <div className="module-actions">{action}</div>}
    </li>
  )
}

function ProjectStep({ projectId }: { projectId: string }) {
  const project = useQuery({ queryKey: ['finance', 'quote-linked-project', projectId], queryFn: () => projectApi.getById(projectId) })
  const confirm = useFinanceAction({
    run: () => confirmProject(projectId, project.data!.status),
    done: 'Projekt bestätigt', failed: 'Projekt konnte nicht bestätigt werden', refresh: ['project', 'project-list', 'projects-calendar', 'overview'],
  })
  return (
    <Loaded query={project} failed="Projekt konnte nicht geladen werden">
      {({ name, status }) => {
        const open = status === 'inquiry' || status === 'offer_sent'
        return (
          <Step title="Projekt bestätigen" done={!open && status !== 'cancelled'}
            action={open && <button type="button" className="btn btn--primary btn--sm" disabled={confirm.isPending} onClick={() => confirm.mutate()}>Projekt bestätigen</button>}>
            <Link to={`/projects/${projectId}`}>{name}</Link>: {PROJECT_STATUS_LABELS[status]}
          </Step>
        )
      }}
    </Loaded>
  )
}

/** Was nach der Zusage des Kunden zu tun ist. Nichts davon geschieht ohne Klick. */
export function QuoteNextSteps({ quote, onCreateProject }: { quote: Quote; onCreateProject: () => void }) {
  const source = { quote_id: quote.id }
  const documents = useQuery({ queryKey: ['finance', 'documents', source], queryFn: () => businessDocuments.list(source) })
  const create = useCreateDocument(source)
  const send = useSendDocument()
  return (
    <>
      <Card title="Nächste Schritte">
        <ol className="finance-steps">
          <Loaded query={documents} failed="Belege konnten nicht geladen werden">
            {rows => {
              const [latest] = rows.filter(row => row.kind === 'order_confirmation')
              return (
                <>
                  <Step title="Auftragsbestätigung erstellen" done={!!latest}
                    action={!latest && <button type="button" className="btn btn--primary btn--sm" disabled={create.isPending} onClick={() => create.mutate({ kind: 'order_confirmation' })}>Auftragsbestätigung erstellen</button>}>
                    {latest ? latest.number : 'Mit den Positionen und Preisen aus diesem Angebot.'}
                  </Step>
                  <Step title="Auftragsbestätigung senden" done={!!latest?.sent_at}
                    action={latest && !latest.sent_at && quote.customer_email && <button type="button" className="btn btn--primary btn--sm" disabled={send.isPending} onClick={() => send.mutate(latest.id)}>{send.isPending ? 'Wird gesendet…' : 'Per E-Mail senden'}</button>}>
                    {latest?.sent_at ? `Am ${formatDateTime(latest.sent_at)} an ${latest.sent_to}` : quote.customer_email ? `Als PDF an ${quote.customer_email}` : 'Im Angebot ist keine E-Mail-Adresse hinterlegt. Laden Sie das PDF unten herunter.'}
                  </Step>
                </>
              )
            }}
          </Loaded>
          {quote.project_id ? <ProjectStep projectId={quote.project_id} />
            : <Step title="Projekt anlegen" done={false} action={<button type="button" className="btn btn--primary btn--sm" onClick={onCreateProject}>Projekt anlegen</button>}>Übernimmt Kunde, Zeitraum und Geräte aus dem Angebot.</Step>}
        </ol>
      </Card>
      {!!documents.data?.length && <BusinessDocumentsCard kinds={['order_confirmation']} quoteId={quote.id} />}
    </>
  )
}
