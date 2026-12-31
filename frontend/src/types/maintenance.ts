// Feldnamen wie im Wartungsdienst. Beträge in Cent, Tage als JJJJ-MM-TT, Zeitpunkte nach RFC 3339.

export type TaskStatus = 'pending' | 'in_progress' | 'completed' | 'cancelled'
export type TaskPriority = 'low' | 'medium' | 'high' | 'critical'
export type TaskType = 'maintenance' | 'repair'
export type TestResult = 'pending' | 'passed' | 'conditional' | 'failed'
export type TestStandard = 'vde_0701' | 'vde_0702'

export interface ChecklistItem { text: string; done: boolean }

export interface MaintenanceTask {
  id: string
  equipment_id: string
  schedule_id: string | null
  task_type: TaskType
  title: string
  description: string
  status: TaskStatus
  priority: TaskPriority
  assigned_to: string | null
  due_date: string | null
  started_at: string | null
  completed_at: string | null
  cost: number
  notes: string
  checklist: ChecklistItem[]
  completion_notes: string
  /** Gesetzt, wenn der Dienst die Aufgabe aus einem Wartungsplan erzeugt hat. */
  schedule_due_on: string | null
  /** Im Inventar ist für diese Reparatur eine Verleihsperre gesetzt. */
  hold_active: boolean
  created_at: string
  updated_at: string
}

export interface TaskInput {
  equipment_id: string
  task_type: TaskType
  title: string
  description: string
  priority: TaskPriority
  due_date: string
  assigned_to: string
  checklist: ChecklistItem[]
}

export interface TaskCompletion {
  checklist: ChecklistItem[]
  completion_notes: string
  cost: number
}

export interface TaskLog {
  id: string
  action: string
  notes: string
  created_at: string
}

export interface MaintenancePlan {
  id: string
  equipment_id: string
  name: string
  interval_days: number
  last_performed_at: string | null
  next_due_at: string | null
  is_active: boolean
  notes: string
  checklist: string[]
  created_at: string
  updated_at: string
}

export interface PlanInput {
  equipment_id: string
  name: string
  interval_days: number
  next_due_at: string
  is_active: boolean
  notes: string
  checklist: string[]
}

export interface ElectricalTest {
  id: string
  equipment_id: string
  check_date: string
  next_check_date: string | null
  result: TestResult
  /** null: bei älteren Protokollen nicht gespeichert. */
  test_standard: TestStandard | null
  performed_by: string
  measuring_device: string
  visual_inspection_ok: boolean | null
  functional_test_ok: boolean | null
  protection_conductor_resistance: number | null
  insulation_resistance: number | null
  leakage_current: number | null
  protection_conductor_limit: number | null
  limit_reason: string
  notes: string
  created_at: string
}

export interface ElectricalTestInput {
  equipment_id: string
  check_date: string
  next_check_date: string
  result: Exclude<TestResult, 'pending'>
  test_standard: TestStandard
  performed_by: string
  measuring_device: string
  visual_inspection_ok: boolean
  functional_test_ok: boolean
  protection_conductor_resistance: number | null
  insulation_resistance: number | null
  leakage_current: number | null
  protection_conductor_limit: number | null
  limit_reason: string
  notes: string
}

/**
 * Angaben für die Verleihsperre beim Anlegen. Die Kennung vergibt das Formular,
 * damit ein wiederholter Auftrag nicht doppelt sperrt oder speichert.
 */
export interface HoldRequest {
  id: string
  /** Ohne Angabe wird der ganze Bestand gesperrt. */
  hold_quantity?: number
}

/** Richtwerte aus dem Dienst; nur dort sind sie hinterlegt. */
export interface ECheckLimits {
  protection_conductor_max_ohm: number
  protection_conductor_custom_max_ohm: number
  insulation_min_mohm: number
  leakage_current_max_ma: number
}

export interface EquipmentLock {
  equipment_id: string
  reason: 'open_repair' | 'failed_echeck'
  reference_id: string
  detail: string
  /** Reparatur offen oder letzter E-Check nicht bestanden. */
  needed: boolean
  /** Sperre ist im Inventar gesetzt. */
  active: boolean
  quantity: number
  /** false: Zur Sperre gibt es keinen gespeicherten Vorgang. */
  saved: boolean
}

export interface MaintenanceStats {
  total_plans: number
  active_plans: number
  plans_due: number
  tasks_open: number
  tasks_overdue: number
  repairs_pending: number
  repairs_in_progress: number
  tests_this_month: number
  tests_total: number
  tests_overdue: number
}

export interface MaintenanceDashboard { stats: MaintenanceStats; locks: EquipmentLock[]; locks_verified: boolean }

export interface Page<T> { items: T[]; total: number; page: number; perPage: number }
