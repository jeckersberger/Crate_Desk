// i18n: aus – diese Texte stehen auf Belegen
import { moneyInput, percentInput, quantityInput } from '../../services/finance'
import { projectRental as allocationsApi } from '../../services/projectRental'
import { projectReservations } from '../../services/projectReservations'
import { dayRate, priceRentals, type PricedRental, type RentalRequest } from '../../services/rentalPrices'
import { endInstant, startInstant } from '../../utils/berlinTime'
import { billedPeriod, type RentedProject } from './billedPeriod'
import type { DraftLine } from './documentDraft'
import { rentalText } from './documentLanguage'

/** Herkunft eines berechneten Preises; nur während der Eingabe bekannt, gespeichert wird die fertige Zeile. */
export interface LineRental {
  kind: RentalRequest['kind']
  id: string
  start: string
  end: string
  /** Vorgeschlagener Kundenrabatt, um Änderungen von Hand zu erkennen. */
  discount: string
  explanation: string[]
}

export const discountInput = (basisPoints: number) => basisPoints ? percentInput(basisPoints) : ''

/** Der Kundenrabatt steht auf dem Beleg in einem eigenen Feld und gehört nicht zum Einzelpreis; der Server nennt ihn zuletzt. */
export const explainPrice = (priced: PricedRental) => priced.price ? priced.price.explanation.slice(0, priced.price.discount_bp > 0 ? -1 : undefined) : [priced.message]

/** Preisfeld einer Mietzeile: je Tag, wenn der Preis glatt aufgeht, sonst für die ganze Dauer. */
export function rentalPriceFields(priced: PricedRental): Pick<DraftLine, 'price' | 'priceFor' | 'duration' | 'durationUnit'> {
  const rate = dayRate(priced), amount = priced.price ? rate || priced.price.unit_price : null
  return {
    price: amount === null ? '' : moneyInput(amount), priceFor: priced.price && !rate ? 'total' : 'unit',
    duration: priced.price && !priced.consumable ? String(priced.price.days) : '', durationUnit: 'Tage',
  }
}

/** Mietzeile eines Belegs mit Dauer; Verbrauchsmaterial steht ohne Mietzeitraum da. */
export function rentalLine(blank: DraftLine, request: RentalRequest, priced: PricedRental, discount: number, language: string): DraftLine {
  const suggested = discountInput(discount)
  return {
    ...blank, ...rentalPriceFields(priced), section: priced.consumable ? 'consumable' : 'rental', category: priced.consumable ? '' : priced.category, contents: priced.contents,
    description: priced.consumable ? priced.name : rentalText(language, priced.name, request.start, request.end), quantity: quantityInput(request.quantity),
    unit: priced.unit || (request.kind === 'bundle' ? 'Set' : 'Stück'), discount: suggested,
    equipmentId: request.kind === 'equipment' ? request.id : null,
    rental: { kind: request.kind, id: request.id, start: request.start, end: request.end, discount: suggested, explanation: explainPrice(priced) },
  }
}

export interface ProjectRentalLine { request: RentalRequest; priced: PricedRental }
export interface ProjectRental { discount: number; lines: ProjectRentalLine[] }

/** Alle Geräte eines Projekts mit berechnetem Mietpreis: Reservierungen und alles, was ohne Reservierung zugewiesen ist. */
export async function projectRental(project: RentedProject): Promise<ProjectRental> {
  const [reserved, allocated] = await Promise.all([projectReservations.list(project.id), allocationsApi.list(project.id)])
  const requests: RentalRequest[] = [
    ...reserved.filter(entry => entry.status !== 'cancelled')
      .map(entry => ({ kind: 'equipment' as const, id: entry.equipment_id, quantity: entry.quantity, ...billedPeriod(project, entry.starts_at ?? startInstant(entry.start_date), entry.ends_at ?? endInstant(entry.end_date)) })),
    // Bestätigte Reservierungen stehen auch in den Zuweisungen und dürfen nicht doppelt zählen.
    ...allocated.filter(entry => entry.source_kind !== 'reservation' && entry.status !== 'released' && entry.quantity > 0 && entry.allocated_from && entry.allocated_until)
      .map(entry => ({ kind: 'equipment' as const, id: entry.equipment_id, quantity: entry.quantity, ...billedPeriod(project, entry.allocated_from!, entry.allocated_until!) })),
  ]
  const priced = await priceRentals(requests, project.customer_id)
  return { discount: priced.discount, lines: requests.map((request, index) => ({ request, priced: priced.lines[index] })) }
}
