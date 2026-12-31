import { endDay, endInstant, startDay, startInstant } from '../src/utils/berlinTime'
import { tenantId } from './platform.fixture'

// Antworten wie services/inventory sie für Mietpreise, Sets und Verfügbarkeit liefert.
type Row = Record<string, unknown>
const now = '2026-03-10T09:00:00.123456Z'
const digits = (digit: string) => `${digit.repeat(8)}-${digit.repeat(4)}-4${digit.repeat(3)}-8${digit.repeat(3)}-${digit.repeat(12)}`
export const rentalIds = { device: digits('e'), bundle: digits('9').replace(/^9/, 'b'), type: digits('9').replace(/^9/, 'c'), unpriced: digits('9').replace(/^9/, 'd'), tape: digits('9').replace(/^9/, 'a') }

/** Ohne Staffel kostet jeder Miettag gleich viel; ab 10 Stück 10 % Mengenrabatt. */
export function rentalPrice(day: number, days: number, quantity: number, discount: number): Row {
  const cut = quantity >= 10 ? 1_000 : 0, unit = Math.round(day * days * (10_000 - cut) / 10_000), gross = unit * quantity, total = Math.round(gross * (10_000 - discount) / 10_000)
  return {
    base_price_per_day: day, days, quantity, unit_price: unit, subtotal_base: day * days * quantity, tier_discount: 0, qty_discount: (day * days - unit) * quantity, season_surcharge: 0, season_days: 0,
    discount_bp: discount, customer_discount: gross - total, total_net: total, applied_rule: 'equipment_default',
    explanation: ['Tages- und Wochenpreis des Geräts', `${days} Tage zum Tagespreis`, ...(cut ? ['Mengenrabatt ab 10 Stück: 10 %'] : []), ...(discount ? [`Kundenrabatt: ${discount / 100} %`] : [])],
  }
}

function priceLines(body: Row, customerDiscount: number): Row {
  const discount = body.customer_id ? customerDiscount : 0
  // Kalendertage wie in der Voreinstellung der Firma.
  const days = (line: Row) => (Date.parse(endDay(String(line.end_date))) - Date.parse(startDay(String(line.start_date)))) / 86_400_000 + 1
  return {
    customer_discount_bp: discount,
    lines: (body.lines as Row[]).map(line => {
      const usage = { unit: line.bundle_id ? 'Set' : 'Stück', category: 'Tontechnik', contents: line.bundle_id ? '2 × Lautsprecher' : '', consumable: false }
      // Verbrauchsmaterial kostet je Rolle, egal wie lange die Miete dauert.
      if (line.equipment_id === rentalIds.tape) return { ...line, ...usage, name: 'Gewebeband', unit: 'Rolle', category: '', consumable: true, priced: true, price: rentalPrice(990, 1, Number(line.quantity), discount) }
      if (line.equipment_id !== rentalIds.device && line.bundle_id !== rentalIds.bundle) return { ...line, ...usage, name: 'Altgerät', priced: false, message: 'Es ist kein Mietpreis hinterlegt. Bitte den Preis von Hand eintragen.' }
      return { ...line, ...usage, name: line.bundle_id ? 'Tonset' : 'Lautsprecher', priced: true, price: rentalPrice(line.bundle_id ? 9_000 : 4_550, days(line), Number(line.quantity), discount) }
    }),
  }
}

/** Vier Lautsprecher, keiner gebucht. */
function availability(from: string, to: string): Row {
  const start = startInstant(from), end = endInstant(to)
  return {
    equipment_id: rentalIds.device, equipment_name: 'Lautsprecher', from: start, to: end, as_of: now, stock_revision: 1, total_qty: 4, capacity: 4, available: 4, reserved: 0, blocked: 0, in_maintenance: 0, in_transit: 0,
    prepared_remaining: 0, quantity_outstanding: 0, is_active: true, condition: 'good', status: 'available', reconciliation_required: false, provenance: 'rental_allocations_and_current_stock', bookings: [], intervals: [{ from: start, to: end, reserved: 0, available: 4 }],
  }
}

export function rentalReply(at: string, url: URL, body: Row, discount: number): unknown {
  const bundle = { id: rentalIds.bundle, tenant_id: tenantId, name: 'Tonset', description: 'Zwei Lautsprecher', is_active: true, created_at: now, updated_at: now }
  if (at === '/price-rules/calculate') return priceLines(body, discount)
  if (at === '/equipment') {
    const row = (id: string, name: string) => ({ id, tenant_id: tenantId, name, sku: name.toUpperCase(), status: 'available', condition: 'good', quantity_total: 4, quantity_available: 4, quantity_blocked: 0, is_active: true, created_at: now, updated_at: now })
    if (url.searchParams.get('type_id')) return [row(rentalIds.device, 'Lautsprecher')]
    return [row(rentalIds.device, 'Lautsprecher'), row(rentalIds.unpriced, 'Altgerät'), row(rentalIds.tape, 'Gewebeband')].filter(item => item.name.toLowerCase().includes((url.searchParams.get('search') ?? '').toLowerCase()))
  }
  if (at === '/equipment-bundles') return [bundle]
  if (at === `/equipment-bundles/${rentalIds.bundle}`) return { ...bundle, items: [{ id: digits('8'), bundle_id: rentalIds.bundle, equipment_type_id: rentalIds.type, equipment_type_name: 'Lautsprecher', quantity: 2, is_optional: false, sort_order: 0 }] }
  if (at === `/equipment/${rentalIds.device}/availability`) return availability(url.searchParams.get('from')!, url.searchParams.get('to')!)
  if (at === '/equipment/batch-availability') return (body.items as Row[]).map(item => availability(String(item.start_date), String(item.end_date)))
  return undefined
}
