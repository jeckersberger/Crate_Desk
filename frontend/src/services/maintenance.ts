import axios from 'axios'
import { api } from './api'
import { equipmentPageTransform } from './equipmentPagination'
import { object } from './equipmentWire'
import { wireError, wireList, wireReader, wireRequest } from './moduleWire'
import { localCalendarDate } from './projectReads'
import type {
  ChecklistItem, ECheckLimits, ElectricalTest, ElectricalTestInput, EquipmentLock, HoldRequest, MaintenanceDashboard, MaintenancePlan,
  MaintenanceStats, MaintenanceTask, Page, PlanInput, TaskCompletion, TaskInput, TaskLog, TaskPriority, TaskStatus, TaskType,
  TestResult, TestStandard,
} from '../types/maintenance'

const TASKS = '/api/v1/maintenance-tasks'
const PLANS = '/api/v1/maintenance-schedules'
const ECHECKS = '/api/v1/maintenance/echeck'
const HOLDS = '/api/v1/maintenance/holds'
const PAGE_SIZE = 25

export const TASK_STATUS_LABELS: Record<TaskStatus, string> = { pending: 'Offen', in_progress: 'In Bearbeitung', completed: 'Abgeschlossen', cancelled: 'Abgebrochen' }
export const PRIORITY_LABELS: Record<TaskPriority, string> = { low: 'Niedrig', medium: 'Mittel', high: 'Hoch', critical: 'Kritisch' }
export const TASK_TYPE_LABELS: Record<TaskType, string> = { maintenance: 'Wartung', repair: 'Reparatur' }
export const RESULT_LABELS: Record<TestResult, string> = { passed: 'Bestanden', conditional: 'Bedingt bestanden', failed: 'Nicht bestanden', pending: 'Unvollständig' }
export const STANDARD_LABELS: Record<TestStandard, string> = { vde_0701: 'VDE 0701 (nach Reparatur)', vde_0702: 'VDE 0702 (Wiederholungsprüfung)' }
export const LOG_LABELS: Record<string, string> = {
  created: 'Angelegt', updated: 'Bearbeitet', started: 'Gestartet', paused: 'Pausiert', cancelled: 'Abgebrochen', reopened: 'Wieder geöffnet', completed: 'Abgeschlossen',
}

// --- Antworten prüfen -------------------------------------------------------

type Reader = ReturnType<typeof wireReader>
const text = (r: Reader, key: string) => r.optional(key, r.text) ?? ''
const day = (r: Reader, key: string) => r.optional(key, r.day) || null

function parseChecklistItem(value: unknown): ChecklistItem {
  const r = wireReader(value, 'Checkliste')
  return { text: r.text('text'), done: r.flag('done') }
}

function parseTask(value: unknown): MaintenanceTask {
  const r = wireReader(value, 'Aufgabe')
  return {
    id: r.id('id'), equipment_id: r.id('equipment_id'), schedule_id: r.optional('schedule_id', r.id),
    task_type: r.oneOf('task_type', TASK_TYPE_LABELS), title: r.text('title'), description: text(r, 'description'),
    status: r.oneOf('status', TASK_STATUS_LABELS), priority: r.oneOf('priority', PRIORITY_LABELS),
    assigned_to: r.optional('assigned_to', r.id), due_date: day(r, 'due_date'),
    started_at: r.optional('started_at', r.time), completed_at: r.optional('completed_at', r.time),
    cost: r.optional('cost', r.number) ?? 0, notes: text(r, 'notes'), checklist: r.list('checklist', parseChecklistItem),
    completion_notes: text(r, 'completion_notes'), schedule_due_on: day(r, 'schedule_due_on'),
    hold_active: r.optional('hold_active', r.flag) ?? false,
    created_at: r.time('created_at'), updated_at: r.time('updated_at'),
  }
}

function parsePlan(value: unknown): MaintenancePlan {
  const r = wireReader(value, 'Wartungsplan')
  return {
    id: r.id('id'), equipment_id: r.id('equipment_id'), name: r.text('name'), interval_days: r.number('interval_days'),
    last_performed_at: r.optional('last_performed_at', r.time), next_due_at: day(r, 'next_due_at'), is_active: r.flag('is_active'),
    notes: text(r, 'notes'), checklist: r.list('checklist', step => typeof step === 'string' ? step : String(step)),
    created_at: r.time('created_at'), updated_at: r.time('updated_at'),
  }
}

function parseLog(value: unknown): TaskLog {
  const r = wireReader(value, 'Verlauf')
  return { id: r.id('id'), action: r.text('action'), notes: text(r, 'notes'), created_at: r.time('created_at') }
}

function measurement(value: unknown, key: string): number | null {
  const raw = object(value) ? value[key] : undefined
  if (raw == null) return null
  if (typeof raw !== 'number' || !Number.isFinite(raw)) throw new Error('E-Check: Ein Messwert in der Serverantwort ist ungültig.')
  return raw
}

function parseTest(value: unknown): ElectricalTest {
  const r = wireReader(value, 'E-Check')
  return {
    id: r.id('id'), equipment_id: r.id('equipment_id'), check_date: r.day('check_date'), next_check_date: day(r, 'next_check_date'),
    result: r.oneOf('result', RESULT_LABELS), test_standard: r.optional('test_standard', key => r.oneOf(key, STANDARD_LABELS)),
    performed_by: text(r, 'performed_by'), measuring_device: text(r, 'measuring_device'),
    visual_inspection_ok: r.optional('visual_inspection_ok', r.flag), functional_test_ok: r.optional('functional_test_ok', r.flag),
    protection_conductor_resistance: measurement(value, 'protection_conductor_resistance'),
    insulation_resistance: measurement(value, 'insulation_resistance'), leakage_current: measurement(value, 'leakage_current'),
    protection_conductor_limit: measurement(value, 'protection_conductor_limit'), limit_reason: text(r, 'limit_reason'),
    notes: text(r, 'notes'), created_at: r.time('created_at'),
  }
}

function parseLimits(value: unknown): ECheckLimits {
  const read = (key: keyof ECheckLimits) => {
    const limit = measurement(value, key)
    if (!limit) throw new Error('Die Richtwerte für den E-Check konnten nicht geladen werden.')
    return limit
  }
  return {
    protection_conductor_max_ohm: read('protection_conductor_max_ohm'), protection_conductor_custom_max_ohm: read('protection_conductor_custom_max_ohm'),
    insulation_min_mohm: read('insulation_min_mohm'), leakage_current_max_ma: read('leakage_current_max_ma'),
  }
}

const LOCK_REASONS = { open_repair: 'Offene Reparatur', failed_echeck: 'E-Check nicht bestanden' }
export const lockLabel = (lock: EquipmentLock) => LOCK_REASONS[lock.reason]

function parseLock(value: unknown): EquipmentLock {
  const r = wireReader(value, 'Verleihsperren')
  return {
    equipment_id: r.id('equipment_id'), reason: r.oneOf('reason', LOCK_REASONS), reference_id: r.id('reference_id'),
    detail: text(r, 'detail'), needed: r.flag('needed'), active: r.flag('active'), quantity: r.number('quantity'), saved: r.flag('saved'),
  }
}

function parseDashboard(value: unknown): MaintenanceDashboard {
  const r = wireReader(value, 'Wartungsübersicht')
  const stats = wireReader(object(value) ? value.stats : null, 'Wartungsübersicht')
  const keys: (keyof MaintenanceStats)[] = ['total_plans', 'active_plans', 'plans_due', 'tasks_open', 'tasks_overdue',
    'repairs_pending', 'repairs_in_progress', 'tests_this_month', 'tests_total', 'tests_overdue']
  return {
    stats: Object.fromEntries(keys.map(key => [key, stats.number(key)])) as unknown as MaintenanceStats,
    locks: r.list('locks', parseLock), locks_verified: r.flag('locks_verified'),
  }
}

// --- Anfragen ---------------------------------------------------------------

const defaultTransforms = axios.defaults.transformResponse
// Behält die Seitenangaben, die der gemeinsame Client sonst zusammen mit dem Umschlag entfernt.
const keepPage = [
  ...(Array.isArray(defaultTransforms) ? defaultTransforms : defaultTransforms ? [defaultTransforms] : []),
  (value: unknown) => object(value) && !value.error ? { rows: value.data, meta: value.meta } : value,
]

/** Lädt eine einzelne Seite; der Dienst lässt total=0 weg. */
async function page<T>(url: string, number: number, params: object, parse: (raw: unknown) => T, signal?: AbortSignal): Promise<Page<T>> {
  const { data } = await api.get<unknown>(url, { params: { ...params, page: number, per_page: PAGE_SIZE }, signal, transformResponse: keepPage })
  const total = object(data) && object(data.meta) ? data.meta.total ?? 0 : undefined
  if (!object(data) || !Array.isArray(data.rows) || !Number.isSafeInteger(total)) throw new Error('Unvollständige Liste. Bitte neu laden.')
  return { items: data.rows.map(parse), total: Number(total), page: number, perPage: PAGE_SIZE }
}

const taskFields = (input: TaskInput) => ({
  task_type: input.task_type, title: input.title.trim(), description: input.description.trim(), priority: input.priority,
  due_date: input.due_date, checklist: input.checklist,
})
const planFields = (input: PlanInput) => ({
  name: input.name.trim(), interval_days: input.interval_days, next_due_at: input.next_due_at, is_active: input.is_active,
  notes: input.notes.trim(), checklist: input.checklist,
})

export const maintenanceApi = {
  getDashboard: () => wireRequest('get', '/api/v1/maintenance/dashboard', parseDashboard),

  /** Alle offenen und laufenden Aufgaben, die nächste Fälligkeit zuerst. */
  listOpenTasks: () => wireList(`${TASKS}?state=open`, 'Aufgaben', parseTask),
  listClosedTasks: (number: number, filter: { type?: TaskType; equipmentId?: string }, signal?: AbortSignal) =>
    page(TASKS, number, { state: 'closed', task_type: filter.type, equipment_id: filter.equipmentId || undefined }, parseTask, signal),
  listPlanTasks: (planId: string, number: number, signal?: AbortSignal) => page(TASKS, number, { schedule_id: planId }, parseTask, signal),
  getTask: (id: string) => wireRequest('get', `${TASKS}/${id}`, parseTask),
  listTaskLogs: (id: string) => wireList(`${TASKS}/${id}/logs`, 'Verlauf', parseLog),
  createTask: (input: TaskInput, hold: HoldRequest) =>
    wireRequest('post', TASKS, parseTask, { ...hold, ...taskFields(input), equipment_id: input.equipment_id, assigned_to: input.assigned_to || undefined }),
  updateTask: (task: MaintenanceTask, input: TaskInput) =>
    wireRequest('put', `${TASKS}/${task.id}`, parseTask, { ...taskFields(input), assigned_to: input.assigned_to || null, updated_at: task.updated_at }),
  saveChecklist: (task: MaintenanceTask, checklist: ChecklistItem[]) =>
    wireRequest('put', `${TASKS}/${task.id}`, parseTask, { checklist, updated_at: task.updated_at }),
  changeStatus: (task: MaintenanceTask, status: Exclude<TaskStatus, 'completed'>, reason = '') =>
    wireRequest('put', `${TASKS}/${task.id}`, parseTask, { status, reason: reason.trim() || undefined, updated_at: task.updated_at }),
  completeTask: (task: MaintenanceTask, input: TaskCompletion) =>
    wireRequest('patch', `${TASKS}/${task.id}/complete`, parseTask, { ...input, completion_notes: input.completion_notes.trim(), updated_at: task.updated_at }),

  listPlans: () => wireList(PLANS, 'Wartungspläne', parsePlan),
  getPlan: (id: string) => wireRequest('get', `${PLANS}/${id}`, parsePlan),
  createPlan: (input: PlanInput) => wireRequest('post', PLANS, parsePlan, { ...planFields(input), equipment_id: input.equipment_id }),
  updatePlan: (plan: MaintenancePlan, input: PlanInput) => wireRequest('put', `${PLANS}/${plan.id}`, parsePlan, { ...planFields(input), updated_at: plan.updated_at }),
  setPlanActive: (plan: MaintenancePlan, active: boolean) => wireRequest('put', `${PLANS}/${plan.id}`, parsePlan, { is_active: active, updated_at: plan.updated_at }),

  getLimits: () => wireRequest('get', `${ECHECKS}/limits`, parseLimits),
  listTests: (number: number, equipmentId: string, signal?: AbortSignal) => page(ECHECKS, number, { equipment_id: equipmentId || undefined }, parseTest, signal),
  listEquipmentTests: (equipmentId: string) => wireRequest('get', `${ECHECKS}/${equipmentId}`, value => wireReader({ rows: value }, 'E-Checks').list('rows', parseTest)),
  createTest: (input: ElectricalTestInput, hold: HoldRequest) => wireRequest('post', ECHECKS, parseTest, {
    ...hold, ...input, next_check_date: input.next_check_date || undefined,
    protection_conductor_resistance: input.protection_conductor_resistance ?? undefined, insulation_resistance: input.insulation_resistance ?? undefined,
    leakage_current: input.leakage_current ?? undefined, protection_conductor_limit: input.protection_conductor_limit ?? undefined,
  }),

  /** Sperrgründe eines Geräts, abgeglichen mit den Sperren im Inventar. */
  listHolds: (equipmentId: string) => wireRequest('get', `${HOLDS}?equipment_id=${equipmentId}`, value => wireReader({ rows: value }, 'Verleihsperren').list('rows', parseLock)),
  setHold: (lock: EquipmentLock, quantity?: number) => wireRequest('put', `${HOLDS}/${lock.reference_id}`, parseLock, { quantity }),
  releaseHold: async (lock: EquipmentLock) => { await api.delete(`${HOLDS}/${lock.reference_id}`, { params: { equipment_id: lock.equipment_id } }) },
}

export interface LockAllResult { locked: number; failed: { lock: EquipmentLock; message: string }[] }

/** Sperrt nacheinander den ganzen Bestand der Geräte. Fällt das Inventar aus, bleiben die übrigen in der Liste. */
export async function lockAll(locks: EquipmentLock[]): Promise<LockAllResult> {
  const result: LockAllResult = { locked: 0, failed: [] }
  let outage = ''
  for (const lock of locks) {
    if (outage) { result.failed.push({ lock, message: outage }); continue }
    try {
      await maintenanceApi.setHold(lock)
      result.locked++
    } catch (error) {
      const message = wireError(error)
      result.failed.push({ lock, message })
      if (axios.isAxiosError(error) && (!error.response || error.response.status >= 500)) outage = message
    }
  }
  return result
}

/**
 * Vorschau der Auswertung während der Eingabe. Verbindlich prüft der Dienst;
 * er lehnt jedes mildere Ergebnis ab.
 */
export function outOfLimits(input: Pick<ElectricalTestInput, 'protection_conductor_resistance' | 'insulation_resistance' | 'leakage_current' | 'protection_conductor_limit'>, limits: ECheckLimits | undefined) {
  const { protection_conductor_resistance: conductor, insulation_resistance: insulation, leakage_current: leakage } = input
  return {
    conductor: !!limits && conductor !== null && conductor > (input.protection_conductor_limit ?? limits.protection_conductor_max_ohm),
    insulation: !!limits && insulation !== null && insulation < limits.insulation_min_mohm,
    leakage: !!limits && leakage !== null && leakage > limits.leakage_current_max_ma,
  }
}

// --- Angaben aus anderen Diensten --------------------------------------------

export interface Choice { id: string; name: string }
export interface EquipmentInfo extends Choice { detail: string; typeId?: string; quantity_total: number }

function parseEquipmentInfo(value: unknown): EquipmentInfo {
  const r = wireReader(value, 'Gerät')
  return {
    id: r.id('id'), name: r.text('name'), detail: text(r, 'serial_number') || text(r, 'sku'), typeId: r.optional('equipment_type_id', r.id) ?? undefined,
    quantity_total: r.optional('quantity_total', r.number) ?? 0,
  }
}

async function equipmentPage(params: object, signal?: AbortSignal) {
  const { data } = await api.get<{ data: unknown[]; total: number }>('/api/v1/equipment', { params, signal, transformResponse: equipmentPageTransform })
  return { items: data.data.map(parseEquipmentInfo), total: data.total }
}

export const searchEquipment = (search: string, signal?: AbortSignal) => equipmentPage({ search: search || undefined, page: 1, per_page: PAGE_SIZE }, signal)
export const getEquipment = (id: string) => wireRequest('get', `/api/v1/equipment/${id}`, parseEquipmentInfo)

/** Lädt die Geräte zu den Kennungen; der Wartungsdienst kennt keine Namen. Nicht abrufbare Geräte fehlen im Ergebnis. */
export async function loadEquipment(ids: string[]): Promise<Record<string, EquipmentInfo>> {
  const found: Record<string, EquipmentInfo> = {}
  const missing = () => ids.filter(id => !(id in found))
  // Bei vielen Geräten sind Listenseiten günstiger als Einzelabrufe.
  for (let number = 1; missing().length > PAGE_SIZE; number++) {
    const { items, total } = await equipmentPage({ page: number, per_page: 100 })
    items.forEach(item => { found[item.id] = item })
    if (number * 100 >= total) break
  }
  const results = await Promise.allSettled(missing().map(getEquipment))
  results.forEach(result => { if (result.status === 'fulfilled') found[result.value.id] = result.value })
  return found
}

export const listActiveCrew = async (): Promise<Choice[]> =>
  (await wireList('/api/v1/crew', 'Crew', raw => {
    const r = wireReader(raw, 'Crew')
    return { id: r.id('id'), name: `${text(r, 'first_name')} ${text(r, 'last_name')}`.trim(), active: r.optional('is_active', r.flag) !== false }
  })).filter(member => member.active)

/** Heutiger Kalendertag am Gerät des Benutzers. */
export const today = () => localCalendarDate(new Date())
export const isOverdue = (task: MaintenanceTask) => (task.status === 'pending' || task.status === 'in_progress') && !!task.due_date && task.due_date < today()
