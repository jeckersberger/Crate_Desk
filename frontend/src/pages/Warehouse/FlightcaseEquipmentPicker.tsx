import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useDebounced } from '../../hooks/useDebounced'
import { captureCountSelection, countEquipmentPage, type CountEquipmentChoice } from '../../services/countEquipment'
import { rentalError } from '../../services/projectRental'
export function FlightcaseEquipmentPicker({ disabled, selected, add }: { disabled: boolean; selected: string[]; add: (row: CountEquipmentChoice) => void }) {
  const [owner] = useState(captureCountSelection), [search, setSearch] = useState(''), [page, setPage] = useState(1)
  const term = useDebounced(search)
  const choices = useQuery({ queryKey: ['flightcase-equipment', owner, term, page], queryFn: ({ signal }) => countEquipmentPage(owner, term, page, signal), retry: false, gcTime: 0 })
  return <details><summary>Artikel hinzufügen</summary><label>Artikel suchen<input disabled={disabled} value={search} maxLength={200} onChange={event => { setSearch(event.target.value); setPage(1) }} placeholder="Name, Barcode oder Seriennummer" /></label>
    {choices.isFetching ? <p>Artikel werden geladen…</p> : choices.error ? <p role="alert">{rentalError(choices.error)} <button type="button" onClick={() => void choices.refetch()}>Erneut laden</button></p> : choices.data && <><p>{choices.data.total} Treffer. Seite {page} von {Math.max(1, Math.ceil(choices.data.total / choices.data.perPage))}.</p><div className="countScope">{choices.data.items.map(row => <div className="countActions" key={row.id}><span>{row.name}<small className="countArticleCode">{row.barcode || row.sku || row.id.slice(0, 8)}</small></span><button type="button" disabled={disabled || selected.includes(row.id) || selected.length >= 500} onClick={() => add(row)}>{selected.includes(row.id) ? 'Bereits enthalten' : `${row.name} hinzufügen`}</button></div>)}</div><nav className="countActions" aria-label="Artikelseiten"><button type="button" disabled={disabled || page === 1} onClick={() => setPage(page - 1)}>Vorige Artikelseite</button><button type="button" disabled={disabled || page * choices.data.perPage >= choices.data.total} onClick={() => setPage(page + 1)}>Nächste Artikelseite</button></nav></>}
  </details>
}
