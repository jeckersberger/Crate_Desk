import axios from 'axios'
import { api } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { canManageStock } from './equipmentStock'
import { object, rawTimestamp, uuid } from './equipmentWire'
import { localCalendarDate, validCalendarDate } from './projectReads'
import {
  claimStatusLabels,
  type ClaimEvent, type ClaimInput, type ClaimStatus, type ClaimTransition,
  type InsuranceClaim, type InsurancePolicy, type InsuranceSummary, type InsuredEquipment, type PolicyInput,
} from '../types/insurance'

const POLICIES = '/api/v1/insurance-policies'
const CLAIMS = '/api/v1/insurance-claims'
const MAX_CENTS = 10_000_000_000_000 // wie domain.MaxAmount im Dienst

/** Schreibrechte wie im Dienst: Administratoren und Manager. */
export const canManageInsurance = canManageStock

// ---------------------------------------------------------------------------
// Umrechnung zwischen Eingabe, Anzeige und Cent
// ---------------------------------------------------------------------------

/** Wandelt den Wert eines Zahlenfelds ohne Gleitkommarechnung in Cent um. Leer ergibt 0. */
export function euroToCents(value: string, field: string): number {
  if (!value.trim()) return 0
  const match = /^(\d+)(?:[.,](\d{1,2}))?$/.exec(value.trim())
  const cents = match ? Number(match[1]) * 100 + Number((match[2] || '').padEnd(2, '0')) : NaN
  if (!Number.isSafeInteger(cents) || cents > MAX_CENTS) throw new Error(`${field}: Bitte einen gültigen Betrag mit höchstens zwei Nachkommastellen eingeben.`)
  return cents
}
export const centsToInput = (cents: number) => cents === 0 ? '' : `${Math.floor(cents / 100)}.${String(cents % 100).padStart(2, '0')}`
const currency = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' })
export const formatCents = (cents: number) => currency.format(cents / 100)

/** Kalendertage von heute bis zum Datum, unabhängig von Uhrzeit und Sommerzeit. */
export const daysUntil = (date: string) => Math.round((Date.parse(date) - Date.parse(localCalendarDate(new Date()))) / 86_400_000)

export type PolicyState = 'active' | 'expiring' | 'expired' | 'upcoming' | 'ended'
export const EXPIRY_WARNING_DAYS = 90 // wie domain.ExpiryWarningDays im Dienst
export function policyState(policy: Pick<InsurancePolicy, 'is_active' | 'start_date' | 'end_date'>): PolicyState {
  if (!policy.is_active) return 'ended'
  if (policy.end_date && daysUntil(policy.end_date) < 0) return 'expired'
  if (policy.start_date && daysUntil(policy.start_date) > 0) return 'upcoming'
  return policy.end_date && daysUntil(policy.end_date) <= EXPIRY_WARNING_DAYS ? 'expiring' : 'active'
}

export function insuranceError(error: unknown): string {
  if (axios.isAxiosError(error)) {
    const body: unknown = error.response?.data
    if (error.response?.status === 403) return 'Dafür fehlt die Berechtigung.'
    const message = object(body) && object(body.error) ? body.error.message : undefined
    // 503 nennt den nicht erreichbaren Nachbardienst; andere Serverfehler haben nur technische Texte.
    if (error.response && typeof message === 'string' && (error.response.status < 500 || error.response.status === 503)) return message
    return error.response ? 'Der Server hat die Anfrage nicht verarbeitet. Bitte später erneut versuchen.' : 'Der Server ist nicht erreichbar.'
  }
  return error instanceof Error ? error.message : 'Unbekannter Fehler'
}

// ---------------------------------------------------------------------------
// Prüfung der Antworten
// ---------------------------------------------------------------------------

const invalid = (what: string) => new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
function reader(value: unknown, what: string) {
  if (!object(value)) throw invalid(what)
  const optional = <T>(key: string, parse: (key: string) => T) => value[key] == null ? undefined : parse(key)
  const text = (key: string) => { if (typeof value[key] !== 'string') throw invalid(what); return value[key] as string }
  const id = (key: string) => { if (!uuid(value[key])) throw invalid(what); return value[key] as string }
  const number = (key: string) => { if (!Number.isSafeInteger(value[key])) throw invalid(what); return value[key] as number }
  const date = (key: string) => { if (!validCalendarDate(value[key])) throw invalid(what); return value[key] as string }
  const time = (key: string) => { try { return rawTimestamp(value[key]) } catch { throw invalid(what) } }
  const flag = (key: string) => { if (typeof value[key] !== 'boolean') throw invalid(what); return value[key] as boolean }
  const status = (key: string) => { if (!(text(key) in claimStatusLabels)) throw invalid(what); return value[key] as ClaimStatus }
  return { optional, text, id, number, date, time, flag, status }
}
const unwrap = (value: unknown) => object(value) && 'data' in value ? value.data : value

function parsePolicy(raw: unknown): InsurancePolicy {
  const r = reader(raw, 'Police')
  return {
    id: r.id('id'), name: r.text('name'), provider: r.text('provider'), policy_number: r.text('policy_number'),
    coverage_type: r.text('coverage_type'), coverage_amount: r.number('coverage_amount'), deductible: r.number('deductible'), premium: r.number('premium'),
    start_date: r.optional('start_date', r.date), end_date: r.optional('end_date', r.date), is_active: r.flag('is_active'), notes: r.text('notes'),
  }
}
function parseInsured(raw: unknown): InsuredEquipment {
  const r = reader(raw, 'Versichertes Gerät')
  return {
    id: r.id('id'), policy_id: r.id('policy_id'), equipment_id: r.id('equipment_id'), equipment_name: r.text('equipment_name'),
    insured_value: r.number('insured_value'), added_at: r.time('added_at'),
  }
}
function parseClaim(raw: unknown): InsuranceClaim {
  const r = reader(raw, 'Schadensfall')
  return {
    id: r.id('id'), policy_id: r.id('policy_id'), equipment_id: r.optional('equipment_id', r.id), equipment_name: r.text('equipment_name'),
    project_id: r.optional('project_id', r.id), project_name: r.text('project_name'), claim_number: r.text('claim_number'),
    description: r.text('description'), damage_type: r.text('damage_type'), damage_amount: r.number('damage_amount'), claim_amount: r.number('claim_amount'),
    approved_amount: r.optional('approved_amount', r.number), paid_amount: r.optional('paid_amount', r.number), status: r.status('status'),
    incident_date: r.optional('incident_date', r.date), filed_at: r.time('filed_at'), resolved_at: r.optional('resolved_at', r.time),
    notes: r.text('notes'), insurer_notes: r.text('insurer_notes'), rejection_reason: r.text('rejection_reason'),
  }
}
function parseEvent(raw: unknown): ClaimEvent {
  const r = reader(raw, 'Statusverlauf')
  return {
    id: r.id('id'), from_status: r.text('from_status') === '' ? '' : r.status('from_status'), to_status: r.status('to_status'),
    amount: r.optional('amount', r.number), notes: r.text('notes'), changed_by_email: r.text('changed_by_email'), changed_at: r.time('changed_at'),
  }
}
function parseSummary(raw: unknown): InsuranceSummary {
  const r = reader(raw, 'Übersicht')
  return {
    policies_total: r.number('policies_total'), policies_active: r.number('policies_active'), policies_expiring: r.number('policies_expiring'),
    policies_expired: r.number('policies_expired'), annual_premium: r.number('annual_premium'), insured_equipment: r.number('insured_equipment'),
    claims_open: r.number('claims_open'), claims_reported: r.number('claims_reported'), claims_this_year: r.number('claims_this_year'),
    damage_this_year: r.number('damage_this_year'), approved_outstanding: r.number('approved_outstanding'), paid_this_year: r.number('paid_this_year'),
  }
}

// ---------------------------------------------------------------------------
// Aufrufe
// ---------------------------------------------------------------------------

const defaultTransforms = axios.defaults.transformResponse
// Behält die Seitenangaben, die der gemeinsame Client sonst zusammen mit dem Umschlag entfernt.
const keepPage = [
  ...(Array.isArray(defaultTransforms) ? defaultTransforms : defaultTransforms ? [defaultTransforms] : []),
  (value: unknown) => object(value) && !value.error ? { rows: value.data, meta: value.meta } : value,
]

/** Lädt alle Seiten; der Dienst liefert höchstens 100 Einträge je Anfrage und lässt total=0 weg. */
async function listAll<T extends { id: string }>(url: string, what: string, parse: (raw: unknown) => T, params: Record<string, string> = {}): Promise<T[]> {
  const session = captureAuthSession()
  const items = new Map<string, T>()
  for (let page = 1; ; page++) {
    const { data } = await api.get<unknown>(url, { params: { ...params, page, per_page: 100 }, authSession: session, transformResponse: keepPage })
    assertAuthSession(session)
    if (!object(data) || !Array.isArray(data.rows) || !object(data.meta)) throw invalid(what)
    const total = data.meta.total ?? 0
    if (!Number.isSafeInteger(total)) throw invalid(what)
    data.rows.map(parse).forEach(item => items.set(item.id, item))
    if (items.size >= Number(total)) return [...items.values()]
    if (data.rows.length === 0) throw new Error(`${what}: Die Liste wurde während des Ladens geändert. Bitte neu laden.`)
  }
}
const read = <T>(url: string, parse: (raw: unknown) => T) => api.get<unknown>(url).then(response => parse(unwrap(response.data)))

export const insuranceApi = {
  summary: () => read('/api/v1/insurance-summary', parseSummary),

  listPolicies: () => listAll(POLICIES, 'Policen', parsePolicy),
  getPolicy: (id: string) => read(`${POLICIES}/${id}`, parsePolicy),
  createPolicy: (input: PolicyInput) => api.post<unknown>(POLICIES, input).then(response => parsePolicy(unwrap(response.data))),
  updatePolicy: (id: string, input: PolicyInput) => api.put<unknown>(`${POLICIES}/${id}`, input).then(response => parsePolicy(unwrap(response.data))),

  listEquipment: (policyId: string) => listAll(`${POLICIES}/${policyId}/equipment`, 'Versicherte Geräte', parseInsured),
  addEquipment: (policyId: string, equipmentId: string, insuredValue: number) =>
    api.post<unknown>(`${POLICIES}/${policyId}/equipment`, { equipment_id: equipmentId, insured_value: insuredValue }).then(response => parseInsured(unwrap(response.data))),
  removeEquipment: (policyId: string, assignmentId: string) => api.delete(`${POLICIES}/${policyId}/equipment/${assignmentId}`).then(() => undefined),

  listClaims: (policyId?: string) => listAll(CLAIMS, 'Schadensfälle', parseClaim, policyId ? { policy_id: policyId } : {}),
  getClaim: (id: string) => read(`${CLAIMS}/${id}`, parseClaim),
  createClaim: (policyId: string, input: ClaimInput) =>
    api.post<unknown>(CLAIMS, { policy_id: policyId, ...input }).then(response => parseClaim(unwrap(response.data))),
  updateClaim: (id: string, input: Partial<ClaimInput & { insurer_notes: string }>) =>
    api.put<unknown>(`${CLAIMS}/${id}`, input).then(response => parseClaim(unwrap(response.data))),
  changeStatus: (id: string, transition: ClaimTransition) =>
    api.patch<unknown>(`${CLAIMS}/${id}/status`, transition).then(response => parseClaim(unwrap(response.data))),
  claimHistory: (id: string) => read(`${CLAIMS}/${id}/history`, raw => {
    if (!Array.isArray(raw)) throw invalid('Statusverlauf')
    return raw.map(parseEvent)
  }),
}
