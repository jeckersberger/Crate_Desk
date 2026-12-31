import { create } from 'zustand'
import { validCalendarDate } from './projectReads'
import { berlinInstant, endInstant, germanDate, startInstant } from '../utils/berlinTime'
import { object, uuid } from './equipmentWire'
import { SHOP_KINDS, type ShopContact, type ShopInfo, type ShopKind, type ShopLine, type ShopOrderBody, type ShopRef } from './shop'

export const MAX_LINES = 50
export const MAX_QUANTITY = 1000

export interface Moment { date: string; time: string }
export interface ShopPeriod { start: Moment; end: Moment }
export interface CartLine extends ShopLine { name: string }

const KEY = 'cratedesk-shop', PENDING = 'cratedesk-shop-pending'
const blank = (): Moment => ({ date: '', time: '' })

const readMoment = (raw: unknown): Moment => {
  if (!object(raw) || !validCalendarDate(raw.date)) return blank()
  return { date: String(raw.date), time: typeof raw.time === 'string' && /^([01]\d|2[0-3]):[0-5]\d$/.test(raw.time) ? raw.time : '' }
}
const readLine = (raw: unknown): CartLine[] => object(raw) && typeof raw.kind === 'string' && raw.kind in SHOP_KINDS && uuid(raw.id) && Number.isSafeInteger(raw.quantity)
  && Number(raw.quantity) >= 1 && Number(raw.quantity) <= MAX_QUANTITY ? [{ kind: raw.kind as ShopKind, id: String(raw.id), quantity: Number(raw.quantity), name: typeof raw.name === 'string' ? raw.name.slice(0, 300) : '' }] : []

/** Fremde, kaputte oder gesperrte Ablagen ergeben einen leeren Warenkorb, nie einen Fehler. */
function load(): { period: ShopPeriod; lines: CartLine[] } {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(KEY) || 'null')
    if (object(raw)) return {
      period: { start: readMoment(object(raw.period) && raw.period.start), end: readMoment(object(raw.period) && raw.period.end) },
      lines: (Array.isArray(raw.lines) ? raw.lines : []).flatMap(readLine).slice(0, MAX_LINES),
    }
  } catch { /* wie leer */ }
  return { period: { start: blank(), end: blank() }, lines: [] }
}

const emptyContact: ShopContact = {
  name: '', company: '', email: '', phone: '', street: '', zip: '', city: '', country: 'DE', fulfilment: 'pickup', delivery_street: '', delivery_zip: '', delivery_city: '', remark: '',
}

interface ShopStore {
  period: ShopPeriod; lines: CartLine[]
  /** Nur im Speicher: Persönliche Angaben bleiben nicht auf einem fremden Rechner liegen. */
  contact: ShopContact
  setPeriod: (period: ShopPeriod) => void
  /** Falsch, wenn der Warenkorb dafür nicht mehr reicht. */
  add: (lines: CartLine[]) => boolean
  setQuantity: (ref: ShopRef, quantity: number) => void
  remove: (ref: ShopRef) => void
  setContact: (change: Partial<ShopContact>) => void
  ordered: () => void
}

const same = (a: ShopRef, b: ShopRef) => a.kind === b.kind && a.id === b.id
const within = (quantity: number) => Math.min(Math.max(Math.trunc(quantity) || 1, 1), MAX_QUANTITY)

export const useShop = create<ShopStore>((set, get) => {
  const save = (change: Partial<Pick<ShopStore, 'period' | 'lines'>>) => {
    set(change)
    const { period, lines } = get()
    try { localStorage.setItem(KEY, JSON.stringify({ period, lines })) } catch { /* dann gilt der Warenkorb nur für diese Seite */ }
  }
  return {
    ...load(), contact: emptyContact,
    setPeriod: period => save({ period }),
    add: added => {
      const lines = added.reduce((all, line) => all.some(item => same(item, line))
        ? all.map(item => same(item, line) ? { ...item, name: line.name, quantity: within(item.quantity + line.quantity) } : item)
        : [...all, { ...line, quantity: within(line.quantity) }], get().lines)
      if (lines.length > MAX_LINES) return false
      save({ lines })
      return true
    },
    setQuantity: (ref, quantity) => save({ lines: get().lines.map(item => same(item, ref) ? { ...item, quantity: within(quantity) } : item) }),
    remove: ref => save({ lines: get().lines.filter(item => !same(item, ref)) }),
    setContact: change => set({ contact: { ...get().contact, ...change } }),
    ordered: () => save({ lines: [] }),
  }
})

// Zwei offene Fenster zeigen denselben Warenkorb.
window.addEventListener('storage', event => { if (event.key === KEY) useShop.setState(load()) })

/** randomUUID gibt es nur über HTTPS; der Shop soll auch im Hausnetz ohne funktionieren. */
export function newOperation(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  bytes[6] = bytes[6] & 15 | 64
  bytes[8] = bytes[8] & 63 | 128
  return Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('').replace(/^(.{8})(.{4})(.{4})(.{4})/, '$1-$2-$3-$4-')
}

export interface Bounds { start: string; end: string }
const bound = ({ date, time }: Moment) => time ? berlinInstant(date, time) : date

/** Zeitraum für den Server, sobald er vollständig und möglich ist; sonst der Grund dagegen. */
export function periodBounds({ start, end }: ShopPeriod, info: Pick<ShopInfo, 'earliest_day' | 'max_days'>): { bounds: Bounds | null; problem: string } {
  if (!validCalendarDate(start.date) || !validCalendarDate(end.date)) return { bounds: null, problem: '' }
  try {
    const bounds = { start: bound(start), end: bound(end) }
    const from = Date.parse(startInstant(bounds.start)), until = Date.parse(endInstant(bounds.end))
    if (until <= from) return { bounds: null, problem: 'Das Mietende muss nach dem Mietbeginn liegen.' }
    if (start.date < info.earliest_day) return { bounds: null, problem: `Der früheste mögliche Mietbeginn ist der ${germanDate(info.earliest_day)}.` }
    // Eine Stunde Spielraum für die Umstellung auf Winterzeit; genau rechnet der Server.
    if (Math.ceil((until - from) / 3_600_000 - 1) > info.max_days * 24) return { bounds: null, problem: `Der Zeitraum ist zu lang. Möglich sind höchstens ${info.max_days} ${info.max_days === 1 ? 'Tag' : 'Tage'}; für längere Mieten melden Sie sich bitte direkt bei uns.` }
    return { bounds, problem: '' }
  } catch (error) { return { bounds: null, problem: error instanceof Error ? error.message : 'Bitte den Zeitraum prüfen.' } }
}

/** Eine abgeschickte Bestellung ohne Antwort. Sie wird unverändert wiederholt, damit nie zwei daraus werden. */
export const pendingOrder = {
  read(): ShopOrderBody | null {
    try {
      const raw: unknown = JSON.parse(sessionStorage.getItem(PENDING) || 'null')
      return object(raw) && uuid(raw.operation_id) && Array.isArray(raw.lines) ? raw as unknown as ShopOrderBody : null
    } catch { return null }
  },
  keep(body: ShopOrderBody) { try { sessionStorage.setItem(PENDING, JSON.stringify(body)) } catch { /* die offene Seite kennt sie noch */ } },
  drop() { try { sessionStorage.removeItem(PENDING) } catch { /* nichts abgelegt */ } },
}
