import { wireReader, wireRequest } from './moduleWire'

// Berechnete Mietpreise aus dem Lagerdienst. Alle Beträge sind Cent, Prozente
// Hundertstel Prozent; welche Regel gilt, entscheidet allein der Dienst.

export const RENTAL_PRICES = '/api/v1/price-rules'

export type PriceOrigin = 'equipment_rule' | 'category_rule' | 'company_factors' | 'equipment_default' | 'bundle'
export interface RentalPrice {
  base_price_per_day: number
  days: number
  quantity: number
  /** Preis je Stück für den ganzen Zeitraum. */
  unit_price: number
  subtotal_base: number
  tier_discount: number
  qty_discount: number
  season_surcharge: number
  discount_bp: number
  customer_discount: number
  total_net: number
  applied_rule: string
  explanation: string[]
}

const contradiction = () => new Error('Die Preisantwort ist unvollständig oder widersprüchlich. Bitte erneut berechnen.')

export function parseRentalPrice(raw: unknown): RentalPrice {
  const read = wireReader(raw, 'Mietpreis')
  const price: RentalPrice = {
    base_price_per_day: read.number('base_price_per_day'), days: read.number('days'), quantity: read.number('quantity'), unit_price: read.number('unit_price'),
    subtotal_base: read.number('subtotal_base'), tier_discount: read.number('tier_discount'), qty_discount: read.number('qty_discount'), season_surcharge: read.number('season_surcharge'),
    discount_bp: read.number('discount_bp'), customer_discount: read.number('customer_discount'), total_net: read.number('total_net'), applied_rule: read.text('applied_rule'),
    explanation: read.list('explanation', line => { if (typeof line !== 'string') throw contradiction(); return line }),
  }
  if (price.unit_price < 0 || price.total_net < 0 ||
      price.subtotal_base - price.tier_discount - price.qty_discount + price.season_surcharge - price.customer_discount !== price.total_net ||
      price.unit_price * price.quantity - price.customer_discount !== price.total_net) throw contradiction()
  return price
}

/** Beginn und Ende sind Tage oder genaue Zeitpunkte. */
export interface RentalRequest { kind: 'equipment' | 'bundle'; id: string; quantity: number; start: string; end: string }
export interface PricedRental {
  name: string
  price: RentalPrice | null
  message: string
  unit: string
  /** Oberste Kategorie, nach der ein Beleg gegliedert wird. */
  category: string
  /** Bestandteile eines Sets, eine Zeile je Teil. */
  contents: string
  /** Kostet je Einheit, egal wie lange der Auftrag dauert. */
  consumable: boolean
}
/** Preis je Tag in Cent, wenn sich der Gesamtpreis genau aus den Tagen ergibt; sonst 0. */
export const dayRate = ({ price, consumable }: PricedRental) => price && !consumable && price.base_price_per_day * price.days === price.unit_price ? price.base_price_per_day : 0
export interface PricedRentals { discount: number; lines: PricedRental[] }

const batchSize = 500

/** Berechnet alle Positionen eines Belegs mit einer Anfrage; Reihenfolge wie übergeben. */
export async function priceRentals(requests: RentalRequest[], customerId?: string | null): Promise<PricedRentals> {
  const result: PricedRentals = { discount: 0, lines: [] }
  for (let from = 0; from < requests.length; from += batchSize) {
    const part = requests.slice(from, from + batchSize)
    const answer = await wireRequest('post', `${RENTAL_PRICES}/calculate`, raw => {
      const read = wireReader(raw, 'Mietpreise')
      return {
        discount: read.number('customer_discount_bp'),
        lines: read.list('lines', (row): PricedRental => {
          const line = wireReader(row, 'Mietpreise')
          const priced = line.flag('priced')
          return {
            name: line.text('name'), unit: line.optional('unit', line.text) ?? '', category: line.optional('category', line.text) ?? '', contents: line.optional('contents', line.text) ?? '',
            consumable: line.optional('consumable', line.flag) ?? false, price: priced ? parseRentalPrice((row as { price?: unknown }).price) : null, message: priced ? '' : line.text('message'),
          }
        }),
      }
    }, {
      ...(customerId ? { customer_id: customerId } : {}),
      lines: part.map(({ kind, id, quantity, start, end }) => ({ [`${kind}_id`]: id, quantity, start_date: start, end_date: end })),
    })
    if (answer.lines.length !== part.length) throw contradiction()
    result.discount = answer.discount
    result.lines.push(...answer.lines)
  }
  return result
}
