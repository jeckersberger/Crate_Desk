import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useAuthStore } from '../../../stores/authStore'
import { handoverProtocols } from '../../../services/handoverProtocols'
import { handoverType } from '../../../types/handoverProtocol'
import { rentalError } from '../../../services/projectRental'
import { HandoverReport } from './HandoverReport'
import './HandoverTab.scss'
export function HandoverTab({ project }: { project: { id: string; name: string } }) { const session = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}:${!!s.token}`); return <Content key={`${session}:${project.id}`} project={project} session={session} /> }
function Content({ project, session }: { project: { id: string; name: string }; session: string }) {
  const [page, setPage] = useState(1), [type, setType] = useState(''), [id, setId] = useState('')
  const list = useQuery({ queryKey: ['handover-list', session, project.id, page, type], queryFn: ({ signal }) => handoverProtocols.list(project.id, page, type || undefined, signal), retry: false, gcTime: 0 })
  const detail = useQuery({ queryKey: ['handover-detail', session, project.id, id], queryFn: ({ signal }) => handoverProtocols.detail(project.id, id, signal), enabled: !!id, retry: false, gcTime: 0 })
  const rows = !list.error && !list.isFetching ? list.data : undefined, protocol = !detail.error && !detail.isFetching ? detail.data : undefined
  return <section className="handoverTab" aria-label="Projektübergaben"><header className="protocolNoPrint"><div><h2>Übergaben</h2><p>Gespeicherte Ausgaben und Rücknahmen mit bestätigten Mengen, Unterschrift und Fotoanhang.</p></div><button disabled={list.isFetching || detail.isFetching} onClick={() => { void list.refetch(); if (id) void detail.refetch() }}>Übergaben neu laden</button></header>
    <label className="protocolNoPrint">Protokollart<select value={type} onChange={e => { setType(e.target.value); setPage(1) }}><option value="">Alle Sitzungen</option><option value="checkout">Ausgabe</option><option value="checkin">Rücknahme</option></select></label>
    {list.isFetching && <p role="status">Übergaben werden geladen…</p>}{list.error && <p role="alert">{rentalError(list.error)}</p>}
    {rows && <div className="protocolNoPrint">{rows.rows.length === 0 ? <p>Keine Übergabesitzungen für diese Auswahl gespeichert.</p> : <div className="protocolTable"><table><thead><tr><th>Beginn / Art</th><th>Belegstand</th><th>Positionen / Menge</th><th>Fotos / Unterschrift</th><th /></tr></thead><tbody>{rows.rows.map(row => <tr key={row.id}><td>{new Date(row.started_at).toLocaleString('de-DE')}<br />{handoverType(row.session_type)}</td><td>{row.finalized_at ? 'Abschlussbeleg vorhanden' : 'Nicht verifiziert abgeschlossen'}</td><td>{row.event_count} / {row.items_count}</td><td>{row.photo_count} / {row.has_signature ? 'vorhanden' : 'keine'}</td><td><button onClick={() => setId(row.id)}>Protokoll öffnen</button></td></tr>)}</tbody></table></div>}<nav aria-label="Protokollseiten"><button disabled={page === 1} onClick={() => setPage(page - 1)}>Vorige Protokollseite</button><span>Seite {page} · {rows.total} Sitzungen</span><button disabled={page * rows.perPage >= rows.total} onClick={() => setPage(page + 1)}>Nächste Protokollseite</button></nav></div>}
    {id && <section>{detail.isFetching && <p role="status">Protokoll und Prüfsummen werden geprüft…</p>}{detail.error && <p role="alert">{rentalError(detail.error)} Keine bestätigte Protokollansicht. Bitte erneut laden.</p>}{protocol && <HandoverReport key={`${id}:${detail.dataUpdatedAt}`} protocol={protocol} projectName={project.name} sessionKey={session} />}</section>}
  </section>
}
