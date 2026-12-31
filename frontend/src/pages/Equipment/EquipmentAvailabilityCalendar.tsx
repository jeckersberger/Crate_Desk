import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { AvailabilityProjectLink } from './AvailabilityProjectLink'
import { useAuthStore } from '../../stores/authStore'
import { equipmentAvailability } from '../../services/equipmentAvailability'
import { rentalError } from '../../services/projectRental'
import { availabilityRange, displayDate, displayMoment, monthRange, moveMonth, shiftDate } from '../../types/availabilityDates'
import { freeWindows, type EquipmentAvailability } from '../../types/equipmentAvailability'
import { berlinClock, berlinInstant, endText, spanText, startText } from '../../utils/berlinTime'
import { HoldList } from './HoldList'
import { dateWords } from '../../i18n/runtime'
import './EquipmentAvailability.scss'
const bookingStatus = (v: string) => ({ planned: 'Zugewiesen', checked_out: 'Ausgegeben', partial_return: 'Teilweise zurückgegeben', returned: 'Zurückgegeben', cancelled: 'Storniert', reserved: 'Reserviert' }[v] || 'Verbindliche Zuweisung')
const sourceLabel = (v: string) => ({ own: 'Eigenbestand', project_ad_hoc: 'Direkte Projektzuweisung', reservation: 'Reservierung', manual: 'Manuelle Zuweisung', packlist: 'Packliste', equipment: 'Equipmentzuweisung', requirement: 'Projektbedarf' }[v] || 'Projektzuweisung')
const holdStatus = (v: string) => ({ in_maintenance: 'in Wartung', retired: 'ausgemustert', available: 'Lagerbestand', checked_out: 'ausgegeben', in_transit: 'im Transport', damaged: 'beschädigt' }[v] || 'nicht freigegeben')
const conditionLabel = (v: string) => ({ good: 'gut', operational: 'einsatzbereit', fair: 'gebraucht', damaged: 'beschädigt', decommissioned: 'ausgemustert' }[v] || 'Zustand ungeklärt')
const weekdays = ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So']
export function AvailabilityCalendar({ equipmentId }: { equipmentId: string }) { const session = useAuthStore(s => s.sessionId); return <Calendar key={`${session}:${equipmentId}`} equipmentId={equipmentId} session={session} /> }
function Calendar({ equipmentId, session }: { equipmentId: string; session: string }) {
  const [range, setRange] = useState(() => monthRange(berlinClock(Date.now()).date)), [draft, setDraft] = useState(range), [requested, setRequested] = useState('1'), [selected, setSelected] = useState(''), [error, setError] = useState('')
  const query = useQuery({ queryKey: ['equipment-availability', session, equipmentId, range.from, range.to], queryFn: () => equipmentAvailability.load(equipmentId, range.from, range.to), retry: false })
  const data = !query.error && !query.isFetching ? query.data : undefined
  const needed = /^\d+$/.test(requested) && Number.isSafeInteger(Number(requested)) && Number(requested) > 0 && Number(requested) <= 2147483647 ? Number(requested) : null
  function apply(next: typeof range) { try { availabilityRange(next.from, next.to); setRange(next); setDraft(next); setSelected(''); setError('') } catch (e) { setError(rentalError(e)) } }
  return <section className="detail-card equipmentAvailability" aria-label="Terminverfügbarkeit"><header><div><h2>Verfügbarkeit nach Termin</h2><p>Freie Mengen im gewählten Zeitraum auf Basis aktueller Bestände und verbindlicher Zuweisungen.</p></div><button type="button" disabled={query.isFetching} onClick={() => void query.refetch()}>Verfügbarkeit neu laden</button></header>
    <form className="availabilityControls" onSubmit={e => { e.preventDefault(); apply(draft) }}><label>Von (einschließlich)<input type="date" required value={draft.from} onChange={e => setDraft({ ...draft, from: e.target.value })} /></label><label>Bis (einschließlich)<input type="date" required value={draft.to} onChange={e => setDraft({ ...draft, to: e.target.value })} /></label><label>Benötigte Menge<input type="number" min={1} step={1} value={requested} onChange={e => setRequested(e.target.value)} /></label><button type="submit">Zeitraum prüfen</button></form>
    <p className="availabilityNote">Alle Zeiten sind deutsche Zeit. Die Endtage sind eingeschlossen. Eine positive Anzeige reserviert keine Menge; beim Buchen wird erneut geprüft.</p>
    <nav className="availabilityNavigation" aria-label="Verfügbarkeitsmonate"><button type="button" onClick={() => apply(moveMonth(range.from, -1))}>Voriger Monat</button><strong>{displayDate(range.from)} – {displayDate(range.to)}</strong><button type="button" onClick={() => apply(moveMonth(range.from, 1))}>Nächster Monat</button></nav>
    {error && <p role="alert">{error}</p>}{query.isFetching && <p role="status">Verfügbarkeit wird geprüft. Freie Mengen sind noch nicht bestätigt.</p>}{query.error && <p role="alert">{rentalError(query.error)} Keine bestätigte Verfügbarkeit. Bitte erneut laden.</p>}
    {data && <><div className={`availabilitySummary ${data.reconciliation_required || needed === null ? 'isUnknown' : data.available >= needed ? 'isEnough' : 'isShort'}`} role="status"><strong>{data.available} von {data.total_qty} im gesamten Zeitraum verfügbar</strong><span>{needed === null ? 'Bitte eine gültige benötigte Menge eingeben.' : data.available >= needed ? `Benötigte Menge ${needed} ist nach aktuellem Stand gedeckt.` : `Benötigt: ${needed}. Es fehlen ${needed - data.available}.`}</span>{needed !== null && !data.reconciliation_required && data.available < needed && <FreeText data={data} needed={needed} />}</div>
      <dl className="availabilityFigures">{[['Für Buchungen nutzbar', data.capacity], ['Gleichzeitig gebunden (Maximum)', data.reserved], ['Gesperrt', data.blocked], ...(data.held ? [['Mit Verleihsperre', data.held]] : []), ['In Wartung gehalten', data.in_maintenance], ['Im Transport', data.in_transit], ['Noch vorbereitet', data.prepared_remaining], ['Ausgegeben', data.quantity_outstanding]].map(([label, n]) => <div key={label}><dt>{label}</dt><dd>{n}</dd></div>)}</dl>
      <p className="availabilityNote">Vorbereitete und ausgegebene Mengen sind bereits in den Zuweisungen berücksichtigt. Sie werden nicht nochmals abgezogen. Transportbestand ist nicht buchbar.</p>
      {(!data.is_active || ['in_maintenance', 'retired'].includes(data.status) || !['operational', 'good', 'fair'].includes(data.condition)) && <p role="alert">Equipment ist derzeit nicht für neue Buchungen freigegeben ({holdStatus(data.status)}, {conditionLabel(data.condition)}{!data.is_active && ', inaktiv'}).</p>}{data.reconciliation_required && <p role="alert">Bestandsabgleich erforderlich. Es wird keine buchbare Kapazität freigegeben.</p>}
      <HoldList holds={data.holds} />
      {data.buffer_hours > 0 && <p className="availabilityNote">Rüst- und Pufferzeit dieser Kategorie: {data.buffer_hours} Stunden nach jeder Rückgabe. Sie ist in den freien Mengen berücksichtigt.</p>}
      {data.turnarounds.length > 0 && <ul aria-label="Laufende Rüstzeiten">{data.turnarounds.map(t => <li key={`${t.returned_at}:${t.available_from}`}>{t.quantity} Stück zurück am {displayMoment(t.returned_at)}, wieder verfügbar ab {displayMoment(t.available_from)}</li>)}</ul>}
      <DayGrid data={data} range={range} needed={needed} selected={selected} select={setSelected} />
      <BookingList data={data} selected={selected} clear={() => setSelected('')} />
      <p className="availabilityNote">Berechnet am {displayMoment(data.as_of)} · Bestandsstand {data.stock_revision}. Auch für vergangene Termine gelten die heutigen Bestands- und Sperrwerte; diese Ansicht ist kein historischer Bestandsbeleg.</p>
    </>}
  </section>
}
const maxWindows = 4
/** Nennt, wann die Menge trotzdem frei ist, zum Beispiel „ab 24.06.2026, 12:30 Uhr“. */
function FreeText({ data, needed }: { data: EquipmentAvailability; needed: number }) {
  const windows = freeWindows(data, data.from, data.to, needed)
  if (!windows.length) return null
  const text = (window: { from: string; to: string }) => window.to === data.to ? `ab ${startText(window.from)}`
    : window.from === data.from ? `bis ${endText(window.to)}` : spanText(window.from, window.to, ' bis ')
  return <span>{needed === 1 ? 'Frei' : 'Diese Menge ist frei'}: {windows.slice(0, maxWindows).map(text).join('; ')}{windows.length > maxWindows && ' und weitere Zeiten'}.</span>
}
/** Uhrzeiten eines Tages, an dem die Menge nur zeitweise frei ist. */
function dayText(data: EquipmentAvailability, from: string, to: string, needed: number): string {
  const windows = freeWindows(data, from, to, needed)
  if (!windows.length) return ''
  const [first] = windows, start = berlinClock(first.from).time, end = berlinClock(first.to).time
  const text = first.to === to ? `ab ${start}` : first.from === from ? `bis ${end}` : `${start}–${end}`
  return windows.length > 1 ? `${text} …` : text
}
function DayGrid({ data, range, needed, selected, select }: { data: EquipmentAvailability; range: { from: string; to: string }; needed: number | null; selected: string; select: (date: string) => void }) {
  const months = new Map<string, { date: string; available: number; partly: string }[]>()
  for (let date = range.from; date <= range.to; date = shiftDate(date, 1)) {
    const from = berlinInstant(date), to = berlinInstant(shiftDate(date, 1))
    const intervals = data.intervals.filter(i => Date.parse(i.from) < Date.parse(to) && Date.parse(i.to) > Date.parse(from))
    const available = Math.min(...intervals.map(i => i.available)), month = date.slice(0, 7)
    months.set(month, [...(months.get(month) || []), { date, available, partly: needed !== null && available < needed ? dayText(data, from, to, needed) : '' }])
  }
  return <div className="availabilityMonths">{[...months].map(([month, days]) => <section key={month}><h3>{new Intl.DateTimeFormat(dateWords(), { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(new Date(`${month}-01T00:00:00Z`))}</h3><div className="availabilityDayGrid">{weekdays.map(d => <span key={d} className="availabilityWeekday">{d}</span>)}{Array.from({ length: (new Date(`${days[0].date}T00:00:00Z`).getUTCDay() + 6) % 7 }, (_, i) => <span key={`blank${i}`} />)}{days.map(d => <button type="button" key={d.date} aria-label={`${displayDate(d.date)}: ${d.available} von ${data.total_qty} verfügbar${d.partly && `, frei ${d.partly} Uhr`}`} aria-pressed={selected === d.date} className={needed === null || data.reconciliation_required ? 'isUnknown' : d.available >= needed ? 'isEnough' : d.partly ? 'isPartly' : 'isShort'} onClick={() => select(selected === d.date ? '' : d.date)}><span>{Number(d.date.slice(8))}</span><strong>{d.available} / {data.total_qty}</strong><small>{d.partly && !data.reconciliation_required ? `frei ${d.partly}` : 'frei'}</small></button>)}</div></section>)}</div>
}
function BookingList({ data, selected, clear }: { data: EquipmentAvailability; selected: string; clear: () => void }) {
  const from = selected ? Date.parse(berlinInstant(selected)) : Date.parse(data.from), to = selected ? Date.parse(berlinInstant(shiftDate(selected, 1))) : Date.parse(data.to)
  const bookings = data.bookings.filter(b => (b.effective_start === null || Date.parse(b.effective_start) < to) && (b.effective_end === null || Date.parse(b.effective_end) > from))
  return <section><header><h3>{selected ? `Zuweisungen am ${displayDate(selected)}` : 'Zuweisungen im Zeitraum'}</h3>{selected && <button onClick={clear}>Gesamten Zeitraum zeigen</button>}</header>{bookings.length === 0 ? <p>Keine verbindlichen Zuweisungen in diesem Ausschnitt. Aktuelle Sperren und Transportmengen gelten weiterhin.</p> : <div className="availabilityBookings"><table><thead><tr><th>Projekt / Zuweisung</th><th>Belegt</th><th>Noch gebunden</th><th>Davon ausgegeben</th><th>Hinweis</th></tr></thead><tbody>{bookings.map(b => <tr key={b.allocation_id}><td><AvailabilityProjectLink projectId={b.project_id} /><br /><small>{b.allocation_id}</small></td><td>{b.effective_start ? startText(b.effective_start) : 'Offener Beginn'}<br />bis {b.effective_end ? endText(b.effective_end) : 'ohne bestätigtes Ende'}</td><td>{b.quantity}</td><td>{b.quantity_outstanding}</td><td>{b.overdue ? 'Rückgabe überfällig – Bindung bleibt bestehen' : bookingStatus(b.status)}<br /><small>{sourceLabel(b.source_kind)}</small></td></tr>)}</tbody></table></div>}</section>
}
