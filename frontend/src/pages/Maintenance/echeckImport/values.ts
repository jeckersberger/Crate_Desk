import type { ImportedTest } from '../../../services/echeckImport'
import { UNITS, unitIn, type Field, type ImportSettings, type Measured } from './columns'

const word = (value: string) => value.toLowerCase().replace(/[^a-zäöüß0-9]/g, '')
const GOOD = new Set(['bestanden', 'ok', 'io', 'inordnung', 'pass', 'passed', 'gut', 'ja', 'j', 'yes', 'y', 'true', '1', 'x', 'positiv', 'erfolgreich', 'fehlerfrei'])
const BAD = new Set(['nichtbestanden', 'nio', 'nichtok', 'nok', 'nichtinordnung', 'fail', 'failed', 'durchgefallen', 'nein', 'n', 'no', 'false', '0', 'negativ', 'mangelhaft', 'defekt', 'fehler', 'fehlerhaft'])
const PARTLY = new Set(['bedingtbestanden', 'bedingt', 'mitauflagen', 'conditional'])

export class ValueError extends Error {}

export function parseResult(raw: string): 'passed' | 'failed' | 'conditional' | '' {
  const value = word(raw)
  if (!value) return ''
  if (GOOD.has(value)) return 'passed'
  if (BAD.has(value)) return 'failed'
  if (PARTLY.has(value)) return 'conditional'
  throw new ValueError(`Ergebnis „${raw}“ ist unbekannt.`)
}

/** Leer oder „nicht geprüft“: keine Angabe. */
function parseCheck(raw: string, label: string): boolean | undefined {
  const value = word(raw)
  if (!value || ['na', 'nichtgeprüft', 'entfällt', 'nichtanwendbar'].includes(value)) return undefined
  if (GOOD.has(value)) return true
  if (BAD.has(value)) return false
  throw new ValueError(`${label} „${raw}“ ist unbekannt.`)
}

const LABELS: Record<Measured, string> = { conductor: 'Schutzleiterwiderstand', insulation: 'Isolationswiderstand', leakage: 'Ableitstrom', limit: 'Grenzwert' }

/** Deutsche und englische Schreibweise: „1.234,5“, „1,234.5“, „0,25“. */
function decimal(text: string): number {
  const comma = text.lastIndexOf(','), dot = text.lastIndexOf('.')
  if (comma >= 0 && dot >= 0) return Number(comma > dot ? text.replace(/\./g, '').replace(',', '.') : text.replace(/,/g, ''))
  return Number(text.replace(',', '.'))
}

/**
 * Liest einen Messwert in der Grundeinheit. Prüfgeräte schreiben am Ende des Messbereichs
 * „>20 MΩ“ oder „<0,1 mA“. Das ist eindeutig, solange die Grenze auf der sicheren Seite liegt.
 */
export function parseMeasurement(raw: string, field: Measured, unit: string): number | undefined {
  const text = raw.trim()
  if (!text || /^(-+|–|—|n\.?\s?a\.?|entfällt|nicht gemessen|n\/a)$/i.test(text)) return undefined
  const match = /^([<>≤≥]=?)?\s*(-?\d[\d.,]*(?:e[+-]?\d+)?)\s*([^\d\s].*)?$/i.exec(text)
  const cell = match?.[3] ? unitIn(match[3]) : unit
  const factor = cell === undefined ? undefined : UNITS[field][cell], value = match ? decimal(match[2]) : NaN
  if (!match || factor === undefined || !Number.isFinite(value) || value < 0) throw new ValueError(`${LABELS[field]} „${raw}“ ist nicht lesbar.`)
  const above = /[>≥]/.test(match[1] ?? ''), below = /[<≤]/.test(match[1] ?? '')
  if (field === 'insulation' ? below : above) throw new ValueError(`${LABELS[field]} „${raw}“ ist kein genauer Wert.`)
  return Math.round(value * factor * 10_000) / 10_000
}

export interface Moment { day: string; time: string }
export type DayOrder = 'dmy' | 'mdy'

/** „03/14/2026“ gibt es nur in amerikanischer Schreibweise; das gilt dann für die ganze Spalte. */
export function dayOrder(values: string[]): DayOrder {
  let american = false
  for (const value of values) {
    const match = /^(\d{1,2})\/(\d{1,2})\/\d{2,4}/.exec(value.trim())
    if (match && Number(match[1]) > 12) return 'dmy'
    if (match && Number(match[2]) > 12) american = true
  }
  return american ? 'mdy' : 'dmy'
}

export function parseMoment(raw: string, order: DayOrder): Moment | null {
  const text = raw.trim(), two = (value: number | string) => String(value).padStart(2, '0')
  if (!text) return null
  const fail = () => new ValueError(`Datum „${raw}“ ist nicht lesbar.`)
  let year: number, month: number, day: number, rest = ''
  if (/^\d{5}([.,]\d+)?$/.test(text)) { // Excel zählt die Tage seit 1900
    const serial = Number(text.replace(',', '.')), date = new Date(Math.round((serial - 25_569) * 86_400) * 1000)
    if (serial < 20_000 || serial > 80_000) throw fail()
    return { day: date.toISOString().slice(0, 10), time: serial % 1 ? date.toISOString().slice(11, 16) : '' }
  }
  const iso = /^(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})(.*)$/.exec(text), local = /^(\d{1,2})([./-])(\d{1,2})\2(\d{4}|\d{2})(.*)$/.exec(text)
  if (iso) { [year, month, day] = [Number(iso[1]), Number(iso[2]), Number(iso[3])]; rest = iso[4] }
  else if (local) {
    const swap = local[2] === '/' && order === 'mdy'
    day = Number(local[swap ? 3 : 1]); month = Number(local[swap ? 1 : 3]); year = Number(local[4].length === 2 ? `20${local[4]}` : local[4]); rest = local[5]
  } else throw fail()
  const date = new Date(Date.UTC(year, month - 1, day))
  if (date.getUTCMonth() !== month - 1 || date.getUTCDate() !== day) throw fail()
  const clock = /(\d{1,2}):(\d{2})(?::\d{2}(?:\.\d+)?)?\s*(am|pm)?/i.exec(rest)
  const hour = clock ? Number(clock[1]) % (clock[3] ? 12 : 24) + (clock[3]?.toLowerCase() === 'pm' ? 12 : 0) : 0
  return { day: date.toISOString().slice(0, 10), time: clock ? `${two(hour)}:${clock[2]}` : '' }
}

/** Gleicher Tag einige Monate später; der 31. wird zum letzten Tag eines kürzeren Monats. */
export function addMonths(day: string, months: number): string {
  const [year, month, date] = day.split('-').map(Number)
  const last = new Date(Date.UTC(year, month - 1 + months + 1, 0)).getUTCDate()
  return new Date(Date.UTC(year, month - 1 + months, Math.min(date, last))).toISOString().slice(0, 10)
}

export interface ParsedRow {
  /** Zeile in der Datei, ab 1. */
  line: number
  code: string
  serial: string
  day: string
  time: string
  /** Ohne Gerät; das wird erst über die Nummer gefunden. */
  test: Omit<ImportedTest, 'equipment_id'> | null
  problem: string
}

export function parseRows(rows: string[][], settings: ImportSettings): ParsedRow[] {
  const { mapping } = settings, data = rows.slice(settings.header + 1)
  const cell = (row: string[], field: Field) => mapping[field] === undefined ? '' : row[mapping[field]!] ?? ''
  const order = dayOrder(data.map(row => cell(row, 'date'))), nextOrder = dayOrder(data.map(row => cell(row, 'next')))
  return data.flatMap((row, index) => {
    if (!row.some(Boolean)) return []
    const parsed: ParsedRow = { line: settings.header + index + 2, code: cell(row, 'code'), serial: cell(row, 'serial'), day: '', time: '', test: null, problem: '' }
    try {
      if (!parsed.code && !parsed.serial) throw new ValueError('Gerätenummer fehlt.')
      const moment = parseMoment(cell(row, 'date'), order)
      if (!moment) throw new ValueError('Prüfdatum fehlt.')
      Object.assign(parsed, moment)
      const result = parseResult(cell(row, 'result'))
      if (!result) throw new ValueError('Ergebnis fehlt.')
      const inspector = cell(row, 'inspector') || settings.inspector.trim()
      if (!inspector) throw new ValueError('Prüfer fehlt.')
      const value = (field: Measured) => parseMeasurement(cell(row, field), field, settings.units[field])
      const conductor = value('conductor'), limit = value('limit'), assumed = settings.inspected && result !== 'failed' ? true : undefined
      const next = parseMoment(cell(row, 'next'), nextOrder)?.day || (settings.months ? addMonths(moment.day, settings.months) : undefined)
      const needsLimit = settings.ownLimit && result !== 'failed' && conductor !== undefined && conductor > 0.3
      parsed.test = {
        check_date: moment.day, check_time: moment.time, next_check_date: next, result, test_standard: settings.standard,
        performed_by: inspector, measuring_device: cell(row, 'device') || settings.device.trim(),
        visual_inspection_ok: parseCheck(cell(row, 'visual'), 'Sichtprüfung') ?? assumed,
        functional_test_ok: parseCheck(cell(row, 'functional'), 'Funktionsprüfung') ?? assumed,
        protection_conductor_resistance: conductor, insulation_resistance: value('insulation'), leakage_current: value('leakage'),
        ...(needsLimit ? { protection_conductor_limit: limit ?? 1, limit_reason: settings.limitReason.trim() } : {}),
        notes: cell(row, 'notes'),
      }
    } catch (failure) {
      if (!(failure instanceof ValueError)) throw failure
      parsed.problem = failure.message
    }
    return [parsed]
  })
}
