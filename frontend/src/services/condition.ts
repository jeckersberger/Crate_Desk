import type { ReadingKind } from '../config/industryProfiles'
import { api } from './api'
import { wireReader, wireRequest } from './moduleWire'

// Zählerstände und offene Reinigungen nach der Rückgabe.

export const READING_KINDS: Record<ReadingKind, string> = { hours: 'Betriebsstunden', km: 'Kilometerstand', fuel: 'Tankfüllung (%)', count: 'Zählerstand' }
const MOMENTS = { checkout: 'Bei Ausgabe', checkin: 'Bei Rückgabe', manual: 'Von Hand' }
export type ReadingMoment = keyof typeof MOMENTS
export const READING_MOMENTS: Record<ReadingMoment, string> = MOMENTS

export interface Reading { id: string; equipment_id: string; kind: ReadingKind; value: number; moment: ReadingMoment; project_id: string | null; note: string; recorded_at: string }
export interface EquipmentReadings { kinds: ReadingKind[]; readings: Reading[] }
export interface ReadingDevice { equipment_id: string; name: string; kinds: ReadingKind[]; checked_out: boolean; returned: boolean; last: Partial<Record<ReadingKind, number>>; readings: Reading[] }
export interface ReadingInput { kind: ReadingKind; value: number; moment: ReadingMoment; project_id?: string; note?: string; lower?: boolean }
export interface Cleaning { id: string; equipment_id: string; equipment_name: string; barcode: string; unit: string; project_id: string | null; quantity: number; cleaned: number; returned_at: string }

const READINGS = 'Zählerstände', CLEANING = 'Reinigung'
const isKind = (raw: unknown): raw is ReadingKind => typeof raw === 'string' && raw in READING_KINDS
const amount = (raw: unknown): number => { if (typeof raw !== 'number' || !Number.isFinite(raw)) throw new Error('Ein Zählerstand ist unlesbar. Bitte neu laden.'); return raw }

function parseReading(raw: unknown): Reading {
  const v = wireReader(raw, READINGS)
  return {
    id: v.id('id'), equipment_id: v.id('equipment_id'), kind: v.oneOf('kind', READING_KINDS), value: amount((raw as Record<string, unknown>).value),
    moment: v.oneOf('moment', MOMENTS), project_id: v.optional('project_id', v.id), note: v.text('note'), recorded_at: v.time('recorded_at'),
  }
}
const kindsOf = (raw: unknown) => (Array.isArray(raw) ? raw : []).filter(isKind)

function parseDevice(raw: unknown): ReadingDevice {
  const v = wireReader(raw, READINGS), last = (raw as Record<string, unknown>).last
  return {
    equipment_id: v.id('equipment_id'), name: v.text('name'), kinds: kindsOf((raw as Record<string, unknown>).kinds), checked_out: v.flag('checked_out'), returned: v.flag('returned'),
    last: Object.fromEntries(Object.entries(last && typeof last === 'object' ? last : {}).filter(([kind]) => isKind(kind)).map(([kind, value]) => [kind, amount(value)])),
    readings: v.list('readings', parseReading),
  }
}

function parseCleaning(raw: unknown): Cleaning {
  const v = wireReader(raw, CLEANING)
  return {
    id: v.id('id'), equipment_id: v.id('equipment_id'), equipment_name: v.text('equipment_name'), barcode: v.text('barcode'), unit: v.text('unit'),
    project_id: v.optional('project_id', v.id), quantity: v.number('quantity'), cleaned: v.number('cleaned'), returned_at: v.time('returned_at'),
  }
}

const listOf = <T,>(raw: unknown, parse: (raw: unknown) => T): T[] => (Array.isArray(raw) ? raw : []).map(parse)

export const conditionApi = {
  readings: async (equipmentId: string): Promise<EquipmentReadings> => {
    const { data } = await api.get<unknown>(`/api/v1/equipment/${equipmentId}/readings`)
    return { kinds: kindsOf((data as { kinds?: unknown } | null)?.kinds), readings: wireReader(data, READINGS).list('readings', parseReading) }
  },
  projectReadings: async (projectId: string): Promise<ReadingDevice[]> => listOf((await api.get<unknown>(`/api/v1/rental/projects/${projectId}/readings`)).data, parseDevice),
  /** Die Kennung macht eine wiederholte Anfrage unschädlich. */
  addReading: (equipmentId: string, input: ReadingInput, id: string) => wireRequest('post', `/api/v1/equipment/${equipmentId}/readings`, parseReading, { id, note: '', lower: false, ...input }),
  cleaning: async (equipmentId?: string): Promise<Cleaning[]> => listOf((await api.get<unknown>('/api/v1/equipment-cleaning', { params: equipmentId ? { equipment_id: equipmentId } : undefined })).data, parseCleaning),
  setCleaned: (id: string, cleaned: number) => wireRequest('put', `/api/v1/equipment-cleaning/${id}`, parseCleaning, { cleaned }),
}

export const formatReading = (value: number, kind: ReadingKind) => `${value.toLocaleString('de-DE', { maximumFractionDigits: 1 })}${kind === 'hours' ? ' h' : kind === 'km' ? ' km' : kind === 'fuel' ? ' %' : ''}`

/** „1.234,5“, „1234,5“ und „1234.5“ sind erlaubt; null bei allem anderen. */
export function readingValue(input: string, kind: ReadingKind): number | null {
  const text = input.trim()
  const plain = /^\d{1,3}(\.\d{3})+(,\d)?$/.test(text) ? text.replace(/\./g, '') : text
  if (!/^\d{1,8}([.,]\d)?$/.test(plain)) return null
  const value = Number(plain.replace(',', '.'))
  return kind === 'fuel' && value > 100 ? null : value
}
export const readingProblem = (kind: ReadingKind) => kind === 'fuel' ? 'Bitte eine Zahl von 0 bis 100 eingeben.' : 'Bitte eine Zahl mit höchstens einer Nachkommastelle eingeben.'
