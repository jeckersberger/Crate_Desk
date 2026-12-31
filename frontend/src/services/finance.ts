import axios from 'axios'
import { api, configApi } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { object } from './equipmentWire'
import { localCalendarDate } from './projectReads'

// Gemeinsames für Angebote, Rechnungen, Ausgaben und Berichte. Beträge bleiben
// überall ganze Cent; nur hier wird in Eurotext und zurück umgerechnet.

const money = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' })
/** Anzahl mit passender Ein- oder Mehrzahl. */
export const counted = (count: number, one: string, many: string) => `${count.toLocaleString('de-DE')} ${count === 1 ? one : many}`

export const formatMoney = (cents: number) => money.format(cents / 100)
/** Gerätepreise liegen in Euro vor, Belege in Cent. */
export const formatEuro = (euro: number) => money.format(euro)

/** Liest einen Eurobetrag wie "1.234,50" oder "12.5" als Cent; null bei ungültiger Eingabe. */
export function parseMoney(input: string): number | null {
  const value = input.replace(/[\s€]/g, '')
  const plain = value.includes(',') ? value.replace(/\./g, '').replace(',', '.') : /^-?\d{1,3}(\.\d{3})+$/.test(value) ? value.replace(/\./g, '') : value
  const match = plain.match(/^(-?)(\d{1,10})(?:\.(\d{1,2}))?$/)
  if (!match) return null
  const cents = Number(match[2]) * 100 + Number((match[3] ?? '').padEnd(2, '0'))
  return match[1] ? -cents : cents
}
export const moneyInput = (cents: number) => (cents / 100).toLocaleString('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 2, useGrouping: false })

/** Mengen haben höchstens drei Nachkommastellen: "2,5" oder "1.200"; null bei ungültiger Eingabe. */
export function parseQuantity(input: string): number | null {
  const value = input.trim()
  const plain = value.includes(',') ? value.replace(/\./g, '').replace(',', '.') : /^\d{1,3}(\.\d{3})+$/.test(value) ? value.replace(/\./g, '') : value
  return /^\d{1,6}(\.\d{1,3})?$/.test(plain) ? Number(plain) : null
}
export const formatQuantity = (quantity: number) => quantity.toLocaleString('de-DE', { maximumFractionDigits: 3 })
export const quantityInput = (quantity: number) => quantity.toLocaleString('de-DE', { maximumFractionDigits: 3, useGrouping: false })

/** Prozentwerte sind im Dienst Hundertstel Prozent (1900 = 19 %). */
export const formatPercent = (basisPoints: number) => `${(basisPoints / 100).toLocaleString('de-DE', { maximumFractionDigits: 2 })} %`
export const percentInput = (basisPoints: number) => (basisPoints / 100).toLocaleString('de-DE', { maximumFractionDigits: 2 })
export function parsePercent(input: string): number | null {
  const value = parseMoney(input.replace('%', '') || '0')
  return value === null || value < 0 || value > 10000 ? null : value
}

export const today = () => localCalendarDate(new Date())
export function addDays(day: string, days: number): string {
  const [year, month, date] = day.split('-').map(Number)
  return localCalendarDate(new Date(year, month - 1, date + days))
}

export interface Page<T> { items: T[]; total: number }

const defaultTransforms = axios.defaults.transformResponse
// Behält die Seitenangaben, die der gemeinsame Client sonst mit dem Umschlag entfernt.
const keepPage = [
  ...(Array.isArray(defaultTransforms) ? defaultTransforms : defaultTransforms ? [defaultTransforms] : []),
  (value: unknown) => object(value) && !value.error ? { rows: value.data, meta: value.meta } : value,
]

/** Lädt eine Seite; Go lässt total=0 in der Antwort weg. */
export async function fetchPage<T>(url: string, params: object, what: string, parse: (raw: unknown) => T): Promise<Page<T>> {
  const session = captureAuthSession()
  const { data } = await api.get<unknown>(url, { params, authSession: session, transformResponse: keepPage })
  assertAuthSession(session)
  if (!object(data) || !(Array.isArray(data.rows) || data.rows === null) || !object(data.meta)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
  const total = data.meta.total ?? 0
  if (!Number.isSafeInteger(total)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
  return { items: (data.rows ?? []).map(parse), total: Number(total) }
}

export function listOf<T>(parse: (raw: unknown) => T, what: string) {
  return (raw: unknown): T[] => {
    if (raw === null) return []
    if (!Array.isArray(raw)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
    return raw.map(parse)
  }
}

export interface FinanceDefaults { termDays: number; taxFree: boolean; cashPct: number; cashDays: number }

/** Zahlungsziel und Kleinunternehmer-Regel aus den Einstellungen; 0 Tage heißt sofort fällig. */
export async function financeDefaults(): Promise<FinanceDefaults> {
  const [terms, taxFree]: unknown[] = await Promise.all([configApi.get('finance.payment_terms'), configApi.get('finance.kleinunternehmer')])
  const count = (key: string) => { const value = object(terms) ? terms[key] : undefined; return typeof value === 'number' && Number.isInteger(value) && value >= 0 ? value : null }
  const cashPct = count('cash_discount_pct') ?? 0, cashDays = count('cash_discount_days') ?? 0, agreed = cashPct > 0 && cashDays > 0
  return { termDays: count('days') ?? 14, cashPct: agreed ? cashPct : 0, cashDays: agreed ? cashDays : 0, taxFree: object(taxFree) && taxFree.enabled === true }
}

const FILE_ERRORS = 'Die Datei konnte nicht geladen werden.'

/** Bei Dateianfragen steckt auch die Fehlermeldung in einem Blob. */
export async function fetchFile(url: string, params?: object) {
  try {
    return await api.get<Blob>(url, { responseType: 'blob', params })
  } catch (error) {
    if (!axios.isAxiosError(error) || !(error.response?.data instanceof Blob)) throw error
    let message = FILE_ERRORS
    try {
      const body: unknown = JSON.parse(await error.response.data.text())
      if (object(body) && object(body.error) && typeof body.error.message === 'string') message = body.error.message
    } catch { /* keine lesbare Meldung */ }
    throw new Error(message)
  }
}

export interface TotalLine { quantity: number; unit_price: number; discount_pct: number; vat_rate: number }
export interface DocumentTotals { net: number; vat: number; gross: number; groups: { rate: number; net: number; vat: number }[] }

const roundDiv = (value: bigint, divisor: bigint) => value < 0n ? -((-value + divisor / 2n) / divisor) : (value + divisor / 2n) / divisor
const reduce = (cents: bigint, discount: number) => roundDiv(cents * BigInt(10000 - discount), 10000n)
/** Anteil in Hundertstel Prozent, kaufmännisch gerundet. */
export const percentOf = (cents: number, share: number) => Number(roundDiv(BigInt(cents) * BigInt(share), 10000n))
/** Menge in Tausendsteln x Cent x Rabatt, einmal gerundet. */
export const lineNet = (line: TotalLine) => Number(roundDiv(BigInt(Math.round(line.quantity * 1000)) * BigInt(line.unit_price) * BigInt(10000 - line.discount_pct), 10_000_000n))

/** Gleiche Rechnung wie im Dienst (domain/calc.go): je Steuersatz summieren, Rabatt abziehen, runden. */
export function documentTotals(lines: TotalLine[], discount: number, taxFree: boolean): DocumentTotals {
  const nets = new Map<number, bigint>()
  for (const line of lines) {
    const rate = taxFree ? 0 : line.vat_rate
    nets.set(rate, (nets.get(rate) ?? 0n) + BigInt(lineNet(line)))
  }
  const groups = [...nets].sort(([a], [b]) => b - a).map(([rate, sum]) => {
    const net = reduce(sum, discount)
    return { rate, net: Number(net), vat: Number(roundDiv(net * BigInt(rate), 10000n)) }
  })
  const net = groups.reduce((sum, group) => sum + group.net, 0), vat = groups.reduce((sum, group) => sum + group.vat, 0)
  return { net, vat, gross: net + vat, groups }
}
