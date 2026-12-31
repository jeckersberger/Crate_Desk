import axios, { type AxiosInstance } from 'axios'
import { assertAuthSession, captureAuthSession } from './authSession'
import type { Project, ProjectStatus } from '../types/project'

/** Was mit den Projekten zu tun ist; die Zuordnung trifft der Dienst. */
export type ProjectView = 'current' | 'due' | 'done' | 'all'
export type ProjectCounts = Record<ProjectView, number>
export interface ProjectListOptions { search?: string; status?: ProjectStatus | ''; view?: ProjectView; signal?: AbortSignal }
export interface ProjectPage { data: Project[]; items: Project[]; total: number; page: number; limit: number }
export interface ProjectCalendarEvent { id: string; title: string; start_date: string; end_date: string; status: string; color: string; customer: string; customer_id?: string | null; venue_name: string; start_at?: string | null; end_at?: string | null; occupied_from?: string | null; occupied_until?: string | null }
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)
const natural = (v: unknown): v is number => Number.isSafeInteger(v) && Number(v) >= 0
const defaultTransforms = axios.defaults.transformResponse
const keepPage = [...(Array.isArray(defaultTransforms) ? defaultTransforms : defaultTransforms ? [defaultTransforms] : []), (v: unknown) => object(v) && !v.error ? { data: v.data, meta: v.meta } : v]
const server = (api: AxiosInstance) => new URL(api.defaults.baseURL || '/', window.location.origin).href
export function localCalendarDate(date: Date): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}
export function validCalendarDate(value: unknown): value is string {
  return typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value) && Number.isFinite(Date.parse(value)) && new Date(value).toISOString().slice(0, 10) === value
}
export function displayCalendarDate(value: string): string {
  const day = value.slice(0, 10)
  return validCalendarDate(day) ? `${day.slice(8, 10)}.${day.slice(5, 7)}.${day.slice(0, 4)}` : '—'
}

// Preserve the public logical page size, including existing 200/1000-row callers.
// Each HTTP page stays within the server's 100-row bound. Unaligned logical ranges
// (e.g. page 2 of 150) slice the covered server pages rather than repeat page 1.
export async function readProjectPage(api: AxiosInstance, page = 1, limit = 50, options: ProjectListOptions = {}): Promise<ProjectPage> {
  if (!natural(page) || page < 1 || !natural(limit) || limit < 1 || !Number.isSafeInteger(page * limit)) throw new Error('Ungültige Projektseite.')
  const scope = captureAuthSession(), origin = server(api), start = (page - 1) * limit, end = start + limit, size = Math.min(limit, 100)
  const firstPage = Math.floor(start / size) + 1, rows: Project[] = [], seen = new Set<string>()
  let total: number | undefined
  const assertOwner = () => { assertAuthSession(scope); if (server(api) !== origin) throw new Error('Der Server wurde gewechselt. Projektliste erneut laden.') }
  for (let current = firstPage; (current - 1) * size < end; current++) {
    assertOwner()
    const raw: unknown = (await api.get('/api/v1/projects', { authSession: scope, signal: options.signal, transformResponse: keepPage,
      params: { page: current, per_page: size, ...(options.search?.trim() ? { search: options.search.trim() } : {}), ...(options.status ? { status: options.status } : {}), ...(options.view ? { view: options.view } : {}) },
    })).data
    assertOwner()
    if (!object(raw) || !Array.isArray(raw.data) || !object(raw.meta) || raw.meta.page !== current || raw.meta.per_page !== size || !(natural(raw.meta.total) || raw.meta.total === undefined && raw.data.length === 0)) throw new Error('Projektliste ist unvollständig oder gehört zu einer anderen Seite.')
    const reported = Number(raw.meta.total || 0)
    if (total !== undefined && reported !== total) throw new Error('Die Projektliste wurde während des Ladens geändert. Bitte erneut laden.')
    total = reported
    if (raw.data.length !== Math.min(size, Math.max(0, total - (current - 1) * size))) throw new Error('Projektseite enthält nicht die angekündigten Einträge.')
    for (const row of raw.data) {
      if (!object(row) || typeof row.id !== 'string' || !row.id || typeof row.name !== 'string' || !row.name.trim() || row.tenant_id !== undefined && row.tenant_id !== scope.tenantId || row.budget != null && (typeof row.budget !== 'number' || !Number.isFinite(row.budget)) || seen.has(row.id)) throw new Error('Projektliste enthält ungültige, fremde oder doppelte Einträge.')
      seen.add(row.id)
      rows.push({ ...row, budget: row.budget == null ? null : Number(row.budget) / 100 } as unknown as Project)
    }
    if (current * size >= total) break
  }
  const data = rows.slice(start - (firstPage - 1) * size, start - (firstPage - 1) * size + limit)
  return { data, items: data, total: total || 0, page, limit }
}

/** Anzahl der Projekte je Ansicht. */
export async function readProjectCounts(api: AxiosInstance): Promise<ProjectCounts> {
  const scope = captureAuthSession()
  const response: unknown = (await api.get('/api/v1/projects/counts', { authSession: scope })).data
  assertAuthSession(scope)
  const row = object(response) && object(response.data) ? response.data : response
  if (!object(row) || !natural(row.current) || !natural(row.due) || !natural(row.done) || !natural(row.all)) throw new Error('Die Anzahl der Projekte konnte nicht geladen werden.')
  return { current: row.current, due: row.due, done: row.done, all: row.all }
}

/** Ein Projekt in Anzeigewerten: Budget in Euro, reine Kalendertage. */
export async function readProject(api: AxiosInstance, id: string): Promise<Project> {
  const scope = captureAuthSession()
  const response: unknown = (await api.get(`/api/v1/projects/${id}`, { authSession: scope })).data
  assertAuthSession(scope)
  const row = object(response) && object(response.data) ? response.data : response
  if (!object(row) || row.id !== id || typeof row.name !== 'string' || typeof row.status !== 'string' || row.budget != null && !Number.isFinite(row.budget)) throw new Error('Projekt konnte nicht vollständig geladen werden.')
  const day = (value: unknown) => typeof value === 'string' ? value.slice(0, 10) : ''
  return {
    ...row, budget: Number(row.budget ?? 0) / 100, venue_address: typeof row.venue_address === 'string' ? row.venue_address : '',
    start_date: day(row.start_date), end_date: day(row.end_date), setup_date: day(row.setup_date), teardown_date: day(row.teardown_date),
  } as unknown as Project
}

export async function readProjectCalendar(api: AxiosInstance, from: string, to: string, signal?: AbortSignal): Promise<ProjectCalendarEvent[]> {
  if (!validCalendarDate(from) || !validCalendarDate(to) || to < from) throw new Error('Ungültiger Kalenderzeitraum.')
  const scope = captureAuthSession(), origin = server(api)
  const response: unknown = (await api.get('/api/v1/projects/calendar', { params: { from, to }, authSession: scope, signal })).data
  assertAuthSession(scope)
  if (server(api) !== origin) throw new Error('Der Server wurde gewechselt. Kalender erneut laden.')
  const raw = object(response) && 'data' in response ? response.data : response
  if (!Array.isArray(raw)) throw new Error('Kalenderdaten konnten nicht vollständig geladen werden.')
  const seen = new Set<string>()
  return raw.map(value => {
    if (!object(value) || typeof value.id !== 'string' || !value.id || seen.has(value.id) || typeof value.title !== 'string' || !value.title.trim() || !validCalendarDate(value.start_date) || !validCalendarDate(value.end_date) || value.end_date < value.start_date || value.start_date > to || value.end_date < from || typeof value.status !== 'string' || typeof value.color !== 'string' || typeof value.customer !== 'string' || typeof value.venue_name !== 'string') throw new Error('Kalenderdaten sind ungültig oder gehören nicht zum angefragten Zeitraum.')
    seen.add(value.id)
    return value as unknown as ProjectCalendarEvent
  })
}
