import type { TimeAction, TimeEntry, TimeEntryEvent, TimeEntryInput, TimeEntryStatus, TimeFilter, TimeSummary, TimeTotal, TimeValues } from '../types/crew'
import { api } from './api'
import { saveBlobResponse } from './download'
import { wireReader, wireRequest } from './moduleWire'
import { dateWords } from '../i18n/runtime'

const TIMES = '/api/v1/crew/time-tracking'

export const TIME_STATUS: Record<TimeEntryStatus, string> = { active: 'Läuft', completed: 'Erfasst', cancelled: 'Storniert' }
export const TIME_ACTIONS: Record<TimeAction, string> = {
  started: 'Gestartet', break_started: 'Pause begonnen', break_ended: 'Pause beendet', stopped: 'Gestoppt',
  added: 'Nachgetragen', corrected: 'Korrigiert', cancelled: 'Storniert',
}
/** Vorschläge; das Feld nimmt jeden Text bis 100 Zeichen. */
export const ACTIVITIES = ['Aufbau', 'Abbau', 'Betreuung vor Ort', 'Lagerarbeit', 'Planung', 'Transport', 'Vorbereitung', 'Wartung']
/** Länger laufende Einträge beendet der Dienst nur mit der tatsächlichen Endzeit. */
export const MAX_ENTRY_MS = 24 * 60 * 60 * 1000

function parseValues(raw: unknown): TimeValues {
  const r = wireReader(raw, 'Zeiteintrag')
  return {
    assignment_id: r.optional('assignment_id', r.id), project_id: r.optional('project_id', r.id), activity: r.text('activity'),
    check_in_time: r.time('check_in_time'), check_out_time: r.optional('check_out_time', r.time), break_minutes: r.number('break_minutes'),
    notes: r.text('notes'), status: r.oneOf('status', TIME_STATUS),
  }
}

function parseEntry(raw: unknown): TimeEntry {
  const r = wireReader(raw, 'Zeiteintrag')
  return {
    ...parseValues(raw), id: r.id('id'), crew_member_id: r.id('crew_member_id'), crew_member_name: r.text('crew_member_name'),
    duration_minutes: r.optional('duration_minutes', r.number), break_seconds: r.number('break_seconds'), break_started_at: r.optional('break_started_at', r.time),
  }
}

function parseEvent(raw: unknown): TimeEntryEvent {
  const r = wireReader(raw, 'Verlauf'), row = raw as Record<string, unknown>
  return {
    id: r.number('id'), action: r.oneOf('action', TIME_ACTIONS), reason: r.text('reason'), actor_email: r.text('actor_email'), created_at: r.time('created_at'),
    old: row.old == null ? null : parseValues(row.old), new: row.new == null ? null : parseValues(row.new),
  }
}

function parseTotal(raw: unknown): TimeTotal {
  const r = wireReader(raw, 'Summen')
  return { id: r.optional('id', r.id), name: r.text('name'), minutes: r.number('minutes'), entries: r.number('entries') }
}

function parseSummary(raw: unknown): TimeSummary {
  const r = wireReader(raw, 'Summen')
  return {
    minutes: r.number('minutes'), break_minutes: r.number('break_minutes'), entries: r.number('entries'), running: r.number('running'),
    by_member: r.list('by_member', parseTotal), by_project: r.list('by_project', parseTotal),
    by_activity: r.list('by_activity', parseTotal), by_day: r.list('by_day', parseTotal),
  }
}

const list = <T>(what: string, parse: (raw: unknown) => T) => (raw: unknown): T[] => {
  if (!Array.isArray(raw)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
  return raw.map(parse)
}

const entryPath = (id: string, suffix = '') => `${TIMES}/entries/${encodeURIComponent(id)}${suffix}`

export interface StartInput { crew_member_id: string; assignment_id: string | null; project_id: string | null; activity: string; notes: string }

export const timeApi = {
  active: (memberId: string) => wireRequest('get', `${TIMES}/active/${encodeURIComponent(memberId)}`, raw => raw == null ? null : parseEntry(raw)),
  list: async (params: TimeFilter) => list('Zeiteinträge', parseEntry)((await api.get<unknown>(`${TIMES}/entries`, { params })).data),
  summary: async (params: TimeFilter) => parseSummary((await api.get<unknown>(`${TIMES}/summary`, { params })).data),
  history: (id: string) => wireRequest('get', entryPath(id, '/events'), list('Verlauf', parseEvent)),

  start: (input: StartInput) => wireRequest('post', `${TIMES}/check-in`, parseEntry, input),
  startBreak: (crew_member_id: string) => wireRequest('post', `${TIMES}/break-start`, parseEntry, { crew_member_id }),
  endBreak: (crew_member_id: string) => wireRequest('post', `${TIMES}/break-end`, parseEntry, { crew_member_id }),
  /** Ohne Angaben endet die Zeit jetzt mit den erfassten Pausen. */
  stop: (crew_member_id: string, forgotten?: { check_out_time: string; break_minutes: number }) =>
    wireRequest('post', `${TIMES}/check-out`, parseEntry, { crew_member_id, ...forgotten }),
  create: (crew_member_id: string, input: TimeEntryInput) => wireRequest('post', `${TIMES}/entries`, parseEntry, { crew_member_id, ...input }),
  correct: (id: string, input: TimeEntryInput, reason: string) => wireRequest('put', entryPath(id), parseEntry, { ...input, reason }),
  cancel: (id: string, reason: string) => wireRequest('post', entryPath(id, '/cancel'), parseEntry, { reason }),

  exportCsv: async (params: TimeFilter) =>
    saveBlobResponse(await api.get<Blob>(`${TIMES}/export`, { params, responseType: 'blob' }), `Zeiterfassung_${params.from}_${params.to}.csv`),
}

/** Bisherige Arbeitszeit eines laufenden Eintrags in Sekunden, ohne Pausen. */
export function elapsedSeconds(entry: TimeEntry, now: number): number {
  const until = entry.break_started_at ? Date.parse(entry.break_started_at) : now
  return Math.max(0, Math.floor((until - Date.parse(entry.check_in_time)) / 1000) - entry.break_seconds)
}
export function formatClock(seconds: number): string {
  const pad = (value: number) => String(value).padStart(2, '0')
  return `${pad(Math.floor(seconds / 3600))}:${pad(Math.floor(seconds / 60) % 60)}:${pad(seconds % 60)}`
}
export const formatMinutes = (minutes: number) => `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, '0')} h`

const dateFormat = new Intl.DateTimeFormat(dateWords(), { weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric' })
const timeFormat = new Intl.DateTimeFormat('de-DE', { hour: '2-digit', minute: '2-digit' })
export const formatDay = (iso: string) => dateFormat.format(new Date(iso))
export const formatTime = (iso: string) => timeFormat.format(new Date(iso))
/** Uhrzeiten eines Eintrags; das Ende trägt das Datum, wenn es ein anderer Tag ist. */
export function formatSpan(entry: Pick<TimeValues, 'check_in_time' | 'check_out_time'>): string {
  const { check_in_time: start, check_out_time: end } = entry
  if (!end) return `seit ${formatTime(start)}`
  return `${formatTime(start)} – ${formatDay(start) === formatDay(end) ? '' : `${formatDay(end)} `}${formatTime(end)}`
}
