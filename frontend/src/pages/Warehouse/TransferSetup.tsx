import { EquipmentChoiceHint } from '../../components/EquipmentChoiceHint'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useDebounced } from '../../hooks/useDebounced'
import { projectRental, rentalError } from '../../services/projectRental'
import { bucket, locationStock, type StockLocation } from '../../services/locationStock'
import { useAuthStore } from '../../stores/authStore'
import type { TransferPlanLine } from '../../types/stockTransfers'
export function TransferSetup({ catalog, disabled, create }: { catalog: StockLocation[]; disabled: boolean; create: (notes: string, items: TransferPlanLine[]) => Promise<boolean> }) {
  const session = useAuthStore(s => s.sessionId), [search, setSearch] = useState(''), [equipment, setEquipment] = useState(''), [from, setFrom] = useState(''), [to, setTo] = useState(''), [kind, setKind] = useState<'available' | 'blocked'>('available'), [quantity, setQuantity] = useState(''), [notes, setNotes] = useState('')
  const [items, setItems] = useState<(TransferPlanLine & { name: string })[]>([])
  const term = useDebounced(search)
  const choices = useQuery({ queryKey: ['transfer-equipment', session, term], queryFn: () => projectRental.choices(term), retry: false })
  const stock = useQuery({ queryKey: ['transfer-setup-stock', session, equipment], queryFn: () => locationStock.snapshot(equipment), enabled: !!equipment, retry: false })
  const maximum = stock.data && from ? bucket(stock.data, from, kind) - items.filter(i => i.equipment_id === equipment && i.from_location_id === from && i.stock_class === kind).reduce((n, i) => n + i.quantity, 0) : 0
  const valid = /^\d+$/.test(quantity) && Number(quantity) > 0 && Number(quantity) <= maximum && from && to && from !== to && catalog.some(l => l.id === to && l.is_active) && !stock.data?.reconciliation_required
  const location = (id: string) => catalog.find(l => l.id === id)?.code || id
  return <details className="countPanel countNoPrint"><summary>Neuen Lagertransfer planen</summary><p>Ein Plan reserviert keinen Bestand. Beim Versand werden die aktuellen Mengen und Bestandsstände nochmals geprüft.</p>
    <fieldset disabled={disabled}><div className="countFields"><label>Transferbezeichnung<input value={notes} onChange={e => setNotes(e.target.value)} placeholder="Zum Beispiel: Material für Außenlager" /></label><label>Equipment suchen<input value={search} onChange={e => setSearch(e.target.value)} /></label><label>Equipment auswählen<select aria-label="Equipment auswählen" value={equipment} onChange={e => { setEquipment(e.target.value); setFrom(''); setQuantity('') }}><option value="">Bitte auswählen</option>{choices.data?.map(e => <option value={e.id} key={e.id}>{e.name}</option>)}</select></label><label>Bestandsart<select value={kind} onChange={e => setKind(e.target.value as 'available' | 'blocked')}><option value="available">Einsatzbereit</option><option value="blocked">Gesperrt</option></select></label><label>Quelllagerort<select value={from} onChange={e => setFrom(e.target.value)}><option value="">Bitte auswählen</option>{catalog.map(l => <option value={l.id} key={l.id}>{l.code}{!l.is_active && ' (inaktiv)'}</option>)}</select></label><label>Ziellagerort<select value={to} onChange={e => setTo(e.target.value)}><option value="">Bitte auswählen</option>{catalog.filter(l => l.is_active && l.id !== from).map(l => <option value={l.id} key={l.id}>{l.code}</option>)}</select></label><label>Transfermenge<input type="number" min={1} max={maximum} value={quantity} onChange={e => setQuantity(e.target.value)} /></label></div>
      <EquipmentChoiceHint count={choices.data?.length} />
      {stock.isLoading && <p>Quellbestand wird geladen…</p>}{(stock.error || choices.error) && <p role="alert">{rentalError(stock.error || choices.error)}</p>}{stock.data && !stock.error && <p>Am Quelllagerort für weitere Planpositionen vorhanden: {maximum}. Vorbereitete Mengen sind enthalten; Versand prüft ihre Bindung.</p>}
      <button disabled={!valid || stock.isFetching || !!stock.error || items.length >= 200} onClick={() => { setItems([...items, { equipment_id: equipment, name: choices.data?.find(e => e.id === equipment)?.name || equipment, from_location_id: from, to_location_id: to, stock_class: kind, quantity: Number(quantity) }]); setQuantity('') }}>Position hinzufügen</button>
      {items.length > 0 && <div className="countTable"><table><thead><tr><th>Equipment</th><th>Von</th><th>Nach</th><th>Bestandsart</th><th>Menge</th><th /></tr></thead><tbody>{items.map((i, index) => <tr key={index}><td>{i.name}</td><td>{location(i.from_location_id)}</td><td>{location(i.to_location_id)}</td><td>{i.stock_class === 'available' ? 'Einsatzbereit' : 'Gesperrt'}</td><td>{i.quantity}</td><td><button onClick={() => setItems(items.filter((_, n) => n !== index))}>Entfernen</button></td></tr>)}</tbody></table></div>}
      <button className="countPrimary" disabled={!items.length || !notes.trim()} onClick={() => void create(notes.trim(), items.map(({ name: _name, ...i }) => { void _name; return i })).then(ok => { if (ok) { setItems([]); setNotes('') } })}>Transferplan speichern</button>
    </fieldset></details>
}
