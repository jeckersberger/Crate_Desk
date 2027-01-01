import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useDebounced } from '../../hooks/useDebounced'
import { projectApi } from '../../services/api'
import { assertDispatchOwner, type DispatchOwner } from '../../services/caseDispatchStorage'
import { rentalError } from '../../services/projectRental'
import { displayCalendarDate } from '../../services/projectReads'
import { projectPeriodText } from '../../utils/berlinTime'
import type { Project } from '../../types/project'
export interface DispatchProjectChoice { id: string; name: string }
export function CaseDispatchProjectPicker({ scope, disabled, selected, choose }: { scope: DispatchOwner; disabled: boolean; selected: DispatchProjectChoice | null; choose: (project: DispatchProjectChoice) => void }) {
  const [search, setSearch] = useState(''), [page, setPage] = useState(1)
  const term = useDebounced(search)
  const projects = useQuery({ queryKey: ['case-dispatch-projects', scope, term, page], retry: false, gcTime: 0, queryFn: async ({ signal }) => {
    assertDispatchOwner(scope); const result = await projectApi.list(page, 20, { search: term, signal }); assertDispatchOwner(scope); return result
  } })
  return <div><p>Projekt: <strong>{selected?.name || 'Noch nicht ausgewählt'}</strong></p><details><summary>Projekt auswählen</summary>
    <label>Projekt suchen<input disabled={disabled} value={search} maxLength={200} placeholder="Name oder Beschreibung" onChange={e => { setSearch(e.target.value); setPage(1) }} /></label>
    {projects.isFetching ? <p>Projekte werden geladen…</p> : projects.error ? <p role="alert">{rentalError(projects.error)} <button type="button" onClick={() => void projects.refetch()}>Erneut laden</button></p> : projects.data && <><p>{projects.data.total} Projekte · Seite {page}</p><div className="countScope">{(projects.data.items as Project[]).map(project => <div className="countActions" key={project.id}><span>{project.name}<small className="countArticleCode">{!project.start_date ? 'Kein Startdatum' : project.end_date ? projectPeriodText(project) : displayCalendarDate(project.start_date)}</small></span><button type="button" disabled={disabled || selected?.id === project.id} onClick={() => choose({ id: project.id, name: project.name })}>{selected?.id === project.id ? 'Ausgewählt' : `${project.name} auswählen`}</button></div>)}</div>
      <nav className="countActions" aria-label="Projektseiten"><button type="button" disabled={disabled || page === 1} onClick={() => setPage(p => p - 1)}>Vorige Projekte</button><button type="button" disabled={disabled || page * 20 >= projects.data.total} onClick={() => setPage(p => p + 1)}>Weitere Projekte</button></nav></>}
  </details></div>
}
