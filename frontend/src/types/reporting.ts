import type { ProjectStatus } from './project'

export const EQUIPMENT_STATUS_LABELS = {
  available: 'Verfügbar', reserved: 'Reserviert', checked_out: 'Ausgegeben', in_transit: 'Unterwegs', in_maintenance: 'In Wartung', damaged: 'Beschädigt', retired: 'Ausgemustert',
} as const
export type EquipmentStatusKey = keyof typeof EQUIPMENT_STATUS_LABELS

/** Tagesstand der Kennzahlen; Beträge in Cent. */
export interface KpiSnapshot {
  id: string
  snapshot_date: string
  active_projects: number
  equipment_out_count: number
  total_equipment: number
  open_invoices_amount: number
  overdue_invoices_amount: number
  monthly_revenue: number
  customer_count: number
  utilization_pct: number
  equipment_status: Record<EquipmentStatusKey, number>
  project_status: Record<ProjectStatus, number>
  updated_at: string
}

/** Auswertung je Kunde; Beträge in Cent. */
export interface CustomerReportRow {
  /** null bei Rechnungen, die nur einen Namen und keinen Kontakt tragen. */
  customer_id: string | null
  customer_name: string
  invoiced_net: number
  received: number
  open: number
  jobs: number
  last_job_id: string | null
  last_job_name: string
  last_job_date: string
}

export interface EquipmentReportRow {
  equipment_id: string
  name: string
  is_active: boolean
  quantity_total: number
  purchase_price: number
  rental_days: number
  utilization: number
  projects: number
  /** Miettage mal Listenpreis; kein Umsatz. */
  rental_value: number
  /** null, solange keine Rechnungsposition mit einem Gerät verknüpft ist. */
  revenue: number | null
  damaged: number
  repairs: number
  repair_cost: number
}

export interface UnbilledProject {
  id: string
  name: string
  project_number: string
  status: ProjectStatus
  customer_id: string | null
  customer_name: string
  start_date: string
  end_date: string
  invoiced_net: number
  open_documents: number
}

export interface OverdueReturn {
  equipment_id: string
  equipment_name: string
  project_id: string
  project_name: string
  project_number: string
  quantity: number
  due_date: string
  /** Genaues Ende der Miete; ganze Tage enden um Mitternacht. */
  due_at: string | null
  days_overdue: number
}
