import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useDebounced } from '../../hooks/useDebounced'
import { locationCatalog } from '../../services/locationStock'
import { rentalError } from '../../services/projectRental'
import { useAuthStore } from '../../stores/authStore'
import { assertCountSelection, captureCountSelection, countEquipmentPage, countScopeLimit, countSelectionServer, type CountSelectionOwner, type CountEquipmentChoice } from '../../services/countEquipment'
export interface CountScope { name: string; location_ids: (string | null)[]; equipment_ids?: string[]; selectionOwner: CountSelectionOwner }
type Props = { disabled: boolean; create: (scope: CountScope) => Promise<void> }
export function StockCountSetup(props: Props) {
  const identity = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}:${!!s.token}`)
  return <SetupForm key={`${identity}:${countSelectionServer()}`} {...props} />
}
function SetupForm({ disabled, create }: Props) {
  const [owner] = useState(captureCountSelection)
  const [name, setName] = useState(''), [selected, setSelected] = useState<string[]>([]), [unassigned, setUnassigned] = useState(false)
  const [subset, setSubset] = useState(false), [search, setSearch] = useState(''), [page, setPage] = useState(1), [equipment, setEquipment] = useState<Record<string, CountEquipmentChoice>>({}), [error, setError] = useState('')
  const catalog = useQuery({ queryKey: ['count-setup-locations', owner], queryFn: async () => { assertCountSelection(owner); const rows = await locationCatalog(); assertCountSelection(owner); return rows }, retry: false, gcTime: 0 })
  const term = useDebounced(search)
  const choices = useQuery({ queryKey: ['count-equipment-page', owner, subset ? term : '', subset ? page : 1], queryFn: ({ signal }) => countEquipmentPage(owner, subset ? term : '', subset ? page : 1, signal), retry: false, gcTime: 0 })
  const ids = Object.keys(equipment), locations = selected.length + Number(unassigned), articles = subset ? ids.length : choices.data?.total
  const limit = articles === undefined ? '' : countScopeLimit(articles, locations)
  const ready = !disabled && !catalog.isLoading && !catalog.error && !!name.trim() && locations > 0 && articles !== undefined && articles > 0 && !limit && (subset || !choices.isFetching && !choices.error)
  function choose(row: CountEquipmentChoice, checked: boolean) { setEquipment(previous => { const next = { ...previous }; if (checked) next[row.id] = row; else delete next[row.id]; return next }); setError('') }
  return <details className="countPanel countNoPrint"><summary>Neue Inventur starten</summary><form onSubmit={event => {
    event.preventDefault(); if (!ready) return
    try { assertCountSelection(owner); void create({ name: name.trim(), location_ids: [...selected, ...(unassigned ? [null] : [])], ...(subset ? { equipment_ids: ids } : {}), selectionOwner: owner }).catch(e => setError(rentalError(e))) } catch (e) { setName(''); setSelected([]); setUnassigned(false); setEquipment({}); setError(rentalError(e)) }
  }}><fieldset disabled={disabled || catalog.isLoading || !!catalog.error}><legend>Zählumfang festlegen</legend>
    <label>Bezeichnung<input required maxLength={200} value={name} onChange={e => setName(e.target.value)} placeholder="z. B. Monatsinventur September" /></label>
    {catalog.error && <p role="alert">{rentalError(catalog.error)}</p>}{catalog.isLoading && <p>Lagerorte werden geladen…</p>}
    <div className="countActions"><button type="button" onClick={() => { setSelected(catalog.data?.map(l => l.id) || []); setUnassigned(true) }}>Alle Lagerorte und nicht zugeordnet</button><button type="button" onClick={() => { setSelected([]); setUnassigned(false) }}>Auswahl leeren</button></div>
    <div className="countScope">{catalog.data?.map(l => <label className="countCheck" key={l.id}><input type="checkbox" checked={selected.includes(l.id)} onChange={e => setSelected(rows => e.target.checked ? [...rows, l.id] : rows.filter(id => id !== l.id))} />{l.code}{!l.is_active && ' · inaktiv'}</label>)}<label className="countCheck"><input type="checkbox" checked={unassigned} onChange={e => setUnassigned(e.target.checked)} />Nicht zugeordnet</label></div>
    <label>Equipmentumfang<select value={subset ? 'subset' : 'all'} onChange={e => { setSubset(e.target.value === 'subset'); setPage(1) }}><option value="all">Gesamtumfang: alle Artikel an den gewählten Orten</option><option value="subset">Teilinventur / Stichprobe: Artikel gezielt auswählen</option></select></label>
    {subset && <section aria-label="Artikelauswahl"><label>Artikel suchen – Name, Barcode oder Seriennummer<input maxLength={200} value={search} onChange={e => { setSearch(e.target.value); setPage(1) }} /></label>
      {choices.isFetching ? <p>Artikel werden geladen…</p> : choices.error ? <p role="alert">{rentalError(choices.error)} <button type="button" onClick={() => void choices.refetch()}>Artikelsuche erneut laden</button></p> : choices.data && <><p>{choices.data.total} Treffer · Seite {page} von {Math.max(1, Math.ceil(choices.data.total / choices.data.perPage))}</p><div className="countScope">{choices.data.items.map(row => <label className="countCheck" key={row.id}><input type="checkbox" checked={row.id in equipment} disabled={!(row.id in equipment) && ids.length >= 500} onChange={e => choose(row, e.target.checked)} /><span>{row.name}<small className="countArticleCode">{[row.sku, row.barcode, row.serial_number].filter(Boolean).join(' · ') || `Artikel ${row.id.slice(0, 8)}`}{!row.is_active && ' · inaktiv'}</small></span></label>)}{choices.data.total === 0 && <p>Keine Artikel zu dieser Suche gefunden.</p>}</div><nav className="countActions" aria-label="Artikelseiten"><button type="button" disabled={page === 1} onClick={() => setPage(page - 1)}>Vorige Artikelseite</button><button type="button" disabled={page * choices.data.perPage >= choices.data.total} onClick={() => setPage(page + 1)}>Nächste Artikelseite</button></nav></>}
      <h3>Ausgewählte Artikel ({ids.length} / 500)</h3><p>Die Auswahl bleibt beim Suchen und Blättern erhalten.</p><ul className="countSelectedArticles">{Object.values(equipment).map(row => <li key={row.id}><span>{row.name}<small className="countArticleCode">{row.barcode || row.sku || row.id.slice(0, 8)}</small></span><button type="button" aria-label={`${row.name} aus Auswahl entfernen`} onClick={() => choose(row, false)}>Entfernen</button></li>)}</ul>{ids.length === 0 && <p>Noch kein Artikel ausgewählt. Eine leere Auswahl startet keine Gesamtinventur.</p>}
    </section>}
    {!subset && (choices.isFetching ? <p>Gesamtumfang wird geprüft…</p> : choices.error ? <p role="alert">{rentalError(choices.error)}</p> : <p>{articles} Artikel im Gesamtbestand. Der Server friert den tatsächlichen Umfang beim Start ein.</p>)}
    <p>{locations} Lagerorte · {articles ?? '–'} Artikel · {articles === undefined ? '–' : articles * locations} Zählpositionen. Grenzen: 50 Orte, 500 Artikel, 5.000 Positionen.</p>{(limit || error) && <p role="alert">{limit || error}</p>}
    <p>Beim Start werden Sollmengen und Umfang gespeichert. Ausgegebenes Material wird nicht mitgezählt. Leere Zählfelder gelten als noch nicht gezählt.</p>
    <button className="countPrimary" disabled={!ready}>Zählung anlegen</button>
  </fieldset></form></details>
}
