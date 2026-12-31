import { wireList, wireReader, wireRequest } from './moduleWire'
import { localCalendarDate } from './projectReads'
import {
  partnerStatusLabels, subRentalStatusLabels,
  type Partner, type PartnerInput, type SubRental, type SubRentalEvent, type SubRentalInput, type SubRentalStatus,
} from '../types/federation'

const PARTNERS = '/api/v1/federation-partners'
const REQUESTS = '/api/v1/federation-requests'
const MAX_CENTS = 10_000_000_000_000

function parsePartner(raw: unknown): Partner {
  const r = wireReader(raw, 'Partnerfirma')
  return {
    id: r.id('id'), partner_name: r.text('partner_name'), contact_name: r.text('contact_name'), email: r.text('email'), phone: r.text('phone'),
    address: r.text('address'), partner_url: r.text('partner_url'), status: r.oneOf('status', partnerStatusLabels), notes: r.text('notes'),
  }
}
function parseEvent(raw: unknown): SubRentalEvent {
  const r = wireReader(raw, 'Verlauf')
  return {
    id: r.id('id'), from_status: r.text('from_status') === '' ? '' : r.oneOf('from_status', subRentalStatusLabels), to_status: r.oneOf('to_status', subRentalStatusLabels),
    note: r.text('note'), actor_name: r.text('actor_name'), created_at: r.time('created_at'),
  }
}
function parseSubRental(raw: unknown): SubRental {
  const r = wireReader(raw, 'Zumietung')
  return {
    id: r.id('id'), partner_id: r.optional('partner_id', r.id), partner_name: r.text('partner_name'), item_description: r.text('item_description'),
    quantity: r.number('quantity'), equipment_id: r.optional('equipment_id', r.id), project_id: r.optional('project_id', r.id), project_name: r.text('project_name'), status: r.oneOf('status', subRentalStatusLabels),
    start_date: r.day('start_date'), end_date: r.day('end_date'), total_cost: r.optional('total_cost', r.number), notes: r.text('notes'),
    revision: r.number('revision'), events: r.list('events', parseEvent),
  }
}

export const federationService = {
  partners: () => wireList(PARTNERS, 'Partnerfirmen', parsePartner),
  savePartner: (input: PartnerInput, id?: string) => id
    ? wireRequest('put', `${PARTNERS}/${id}`, parsePartner, input)
    : wireRequest('post', PARTNERS, parsePartner, input),

  subRentals: () => wireList(REQUESTS, 'Zumietungen', parseSubRental),
  subRental: (id: string) => wireRequest('get', `${REQUESTS}/${id}`, parseSubRental),
  createSubRental: (input: SubRentalInput) => wireRequest('post', REQUESTS, parseSubRental, input),
  updateSubRental: (current: SubRental, input: SubRentalInput) =>
    wireRequest('put', `${REQUESTS}/${current.id}`, parseSubRental, { ...input, expected_revision: current.revision }),
  changeStatus: (current: SubRental, status: SubRentalStatus, note: string) =>
    wireRequest('patch', `${REQUESTS}/${current.id}/status`, parseSubRental, { status, note: note.trim(), expected_revision: current.revision }),
}

/** Wandelt eine Euro-Eingabe ohne Gleitkommarechnung in Cent um. Leer bedeutet "Preis offen". */
export function priceToCents(value: string): number | null {
  const text = value.trim()
  if (!text) return null
  const match = /^(\d+)(?:[.,](\d{1,2}))?$/.exec(text)
  const cents = match ? Number(match[1]) * 100 + Number((match[2] || '').padEnd(2, '0')) : NaN
  if (!Number.isSafeInteger(cents) || cents > MAX_CENTS) throw new Error('Bitte einen gültigen Preis eingeben, z. B. 249,50.')
  return cents
}
export const centsToPrice = (cents: number | null) => cents === null ? '' : `${Math.floor(cents / 100)},${String(cents % 100).padStart(2, '0')}`
const currency = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' })
export const formatPrice = (cents: number | null) => cents === null ? 'Preis offen' : currency.format(cents / 100)

export const isOverdue = (rental: SubRental) => rental.status === 'received' && rental.end_date !== '' && rental.end_date < localCalendarDate(new Date())
export interface Coverage { rentals: SubRental[]; confirmed: number; requested: number }

/** Zumietungen, die einen Engpass über den ganzen Zeitraum decken. Zugesagt zählt nur, was der Partner bestätigt hat. */
export function coverage(rentals: SubRental[], equipmentId: string, firstDay: string, lastDay: string): Coverage {
  const matching = rentals.filter(rental => rental.equipment_id === equipmentId && !isClosed(rental.status) && rental.start_date <= firstDay && rental.end_date >= lastDay)
  const sum = (pending: boolean) => matching.reduce((total, rental) => total + ((rental.status === 'pending') === pending ? rental.quantity : 0), 0)
  return { rentals: matching, confirmed: sum(false), requested: sum(true) }
}

export const isClosed = (status: SubRentalStatus) => status === 'returned' || status === 'rejected' || status === 'canceled'
