import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useDebounced } from '../../hooks/useDebounced'
import { flightcases } from '../../services/flightcases'
import { assertDispatchOwner, type DispatchOwner } from '../../services/caseDispatchStorage'
import { rentalError } from '../../services/projectRental'
export function CaseDispatchCasePicker({ scope, choose }: { scope: DispatchOwner; choose: (id: string) => void }) {
  const [search, setSearch] = useState(''), [page, setPage] = useState(1), [barcode, setBarcode] = useState(''), [error, setError] = useState(''), [busy, setBusy] = useState(false)
  const term = useDebounced(search)
  const cases = useQuery({ queryKey: ['dispatch-case-picker', scope, term, page], queryFn: () => flightcases.list(scope, term, page, 'true'), retry: false, gcTime: 0 })
  return <section className="countPanel"><h2>Flightcase zuordnen</h2><form className="countActions" onSubmit={e => { e.preventDefault(); setBusy(true); setError(''); void flightcases.resolve(scope, barcode).then(value => { assertDispatchOwner(scope); choose(value.case.id); setBarcode('') }).catch(e => setError(rentalError(e))).finally(() => setBusy(false)) }}><label>Flightcase-Barcode<input maxLength={255} value={barcode} onChange={e => setBarcode(e.target.value)} /></label><button disabled={busy || !barcode.trim()}>Case exakt öffnen</button></form>{error && <p role="alert">{error}</p>}<label>Flightcases suchen<input value={search} maxLength={200} onChange={e => { setSearch(e.target.value); setPage(1) }} /></label>
    {cases.isFetching ? <p>Flightcases werden geladen…</p> : cases.error ? <p role="alert">{rentalError(cases.error)}</p> : cases.data && <><p>{cases.data.total} aktive Flightcases · Seite {page}</p><div className="countTable"><table><thead><tr><th>Bezeichnung</th><th>Barcode</th><th /></tr></thead><tbody>{cases.data.items.map(c => <tr key={c.id}><td>{c.name}</td><td>{c.barcode}</td><td><button onClick={() => choose(c.id)}>Case auswählen</button></td></tr>)}</tbody></table></div><div className="countActions"><button disabled={page === 1} onClick={() => setPage(page - 1)}>Vorige Case-Seite</button><button disabled={page * 20 >= cases.data.total} onClick={() => setPage(page + 1)}>Nächste Case-Seite</button></div></>}
  </section>
}
