import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { businessDocuments } from '../../services/documentLayout'
import { formatDateTime } from '../../services/moduleWire'
import { projectPacking } from '../../services/projectPacking'
import { usePermissions } from '../../services/roles'
import { BUSINESS_DOCUMENT_LABELS, type BusinessDocumentKind } from '../../types/documentLayout'
import { DOCUMENT_LANGUAGES } from '../Invoices/documentLanguage'
import { Card, Loaded, showDay } from '../Invoices/financeViews'
import { useDownload } from '../Invoices/useFinanceAction'
import { useCreateDocument, useSendDocument } from './useDocumentActions'

type Source = { quoteId: string; projectId?: never } | { projectId: string; quoteId?: never }

/** Belege ohne Preise; sie darf auch das Lager erstellen. */
const STAFF_KINDS: BusinessDocumentKind[] = ['delivery_note', 'return_note']

/** Auftragsbestätigung, Liefer- und Rückgabeschein zu einem Angebot oder Projekt. Jeder Klick erstellt einen neuen, nummerierten Beleg. */
export function BusinessDocumentsCard({ kinds, quoteId, projectId }: { kinds: BusinessDocumentKind[] } & Source) {
  const { manage, write } = usePermissions()
  const offered = kinds.filter(kind => manage || write && STAFF_KINDS.includes(kind))
  const mayCreate = offered.length > 0
  const source = quoteId !== undefined ? { quote_id: quoteId } : { project_id: projectId }
  const [packlist, setPacklist] = useState(''), [language, setLanguage] = useState('')
  const documents = useQuery({ queryKey: ['finance', 'documents', source], queryFn: () => businessDocuments.list(source) })
  const packlists = useQuery({ queryKey: ['finance', 'document-packlists', projectId], queryFn: () => projectPacking.list(projectId ?? ''), enabled: mayCreate && projectId !== undefined })
  const download = useDownload('Der Beleg konnte nicht geladen werden')
  const create = useCreateDocument(source)
  const send = useSendDocument()
  const lists = packlists.data ?? []
  return (
    <Card title="Belege zum Auftrag" actions={offered.map(kind => <button key={kind} type="button" className="btn btn--secondary btn--sm" disabled={create.isPending} onClick={() => create.mutate({ kind, packlist: kind === 'order_confirmation' ? '' : packlist, language })}>{BUSINESS_DOCUMENT_LABELS[kind]} erstellen</button>)}>
      <Loaded query={documents} failed="Belege konnten nicht geladen werden">
        {rows => rows.length === 0 ? <p className="module-hint">Noch kein Beleg erstellt.</p> : (
          <div className="module-table-wrap"><table className="module-table">
            <thead><tr><th>Beleg</th><th>Nummer</th><th>Datum</th><th>Aktionen</th></tr></thead>
            <tbody>{rows.map(row => (
              <tr key={row.id}><td>{BUSINESS_DOCUMENT_LABELS[row.kind]}{row.sent_at && <small className="module-text">Gesendet am {formatDateTime(row.sent_at)}{row.sent_to && ` an ${row.sent_to}`}</small>}</td><td>{row.number}</td><td style={{ whiteSpace: 'nowrap' }}>{showDay(row.document_date)}</td>
                <td><div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" aria-label={`${row.number} herunterladen`} disabled={download.isPending} onClick={() => download.mutate({ load: () => businessDocuments.pdf(row.id), name: `${row.number}.pdf` })}>Herunterladen</button>
                  {manage && row.kind === 'order_confirmation' && row.quote_id && <button type="button" className="btn btn--secondary btn--sm" aria-label={`${row.number} ${row.sent_at ? 'erneut senden' : 'senden'}`} disabled={send.isPending} onClick={() => send.mutate(row.id)}>{row.sent_at ? 'Erneut senden' : 'Senden'}</button>}</div></td></tr>
            ))}</tbody>
          </table></div>
        )}
      </Loaded>
      {mayCreate && lists.length > 0 && (
        <div className="form-group"><label className="form-label" htmlFor="document-packlist">Geräte für Liefer- und Rückgabeschein</label>
          <select id="document-packlist" className="form-select" value={packlist} onChange={event => setPacklist(event.target.value)}>
            <option value="">Alle Geräte des Projekts</option>
            {lists.map(list => <option key={list.id} value={list.id}>Packliste „{list.name}“</option>)}
          </select></div>
      )}
      {mayCreate && projectId !== undefined && (
        <div className="form-group"><label className="form-label" htmlFor="document-language">Sprache neuer Belege</label>
          <select id="document-language" className="form-select" value={language} onChange={event => setLanguage(event.target.value)}>
            <option value="">Wie beim Kunden oder im Angebot</option>
            {DOCUMENT_LANGUAGES.map(entry => <option key={entry.value} value={entry.value}>{entry.label}</option>)}
          </select></div>
      )}
      {mayCreate && <p className="module-hint">Erstellte Belege bleiben unverändert. Hat sich etwas geändert, erstellen Sie einfach einen neuen.</p>}
    </Card>
  )
}
