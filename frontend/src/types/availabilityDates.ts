import { endInstant, momentText, startInstant } from '../utils/berlinTime'

const day = 86400000
export function calendarDate(value: unknown): value is string {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false
  const milliseconds = Date.parse(`${value}T00:00:00Z`)
  return Number.isFinite(milliseconds) && new Date(milliseconds).toISOString().slice(0, 10) === value
}
export function shiftDate(value: string, days: number): string { return new Date(Date.parse(`${value}T00:00:00Z`) + days * day).toISOString().slice(0, 10) }
/** Zeitraum aus Tagen (Endtag eingeschlossen) oder genauen Zeitpunkten. */
export function availabilityRange(from: string, to: string) {
  const valid = (value: string) => value.includes('T') ? Number.isFinite(Date.parse(value)) : calendarDate(value)
  const start = valid(from) ? startInstant(from) : '', end = valid(to) ? endInstant(to) : ''
  if (!start || !end || Date.parse(end) <= Date.parse(start)) throw new Error('Bitte einen gültigen Zeitraum einschließlich Anfangs- und Endtag wählen.')
  const days = Math.ceil((Date.parse(end) - Date.parse(start)) / day - 1 / 12)
  if (days > 366) throw new Error('Höchstens 366 Kalendertage auf einmal prüfen.')
  return { from: start, to: end, days }
}
export function monthRange(value: string) { const from = `${value.slice(0, 7)}-01`; const d = new Date(`${from}T00:00:00Z`); d.setUTCMonth(d.getUTCMonth() + 1); return { from, to: shiftDate(d.toISOString().slice(0, 10), -1) } }
export function moveMonth(value: string, amount: number) { const d = new Date(`${value.slice(0, 7)}-01T00:00:00Z`); d.setUTCMonth(d.getUTCMonth() + amount); return monthRange(d.toISOString().slice(0, 10)) }
export const displayDate = (value: string) => value.slice(0, 10).split('-').reverse().join('.')
export const displayMoment = momentText
