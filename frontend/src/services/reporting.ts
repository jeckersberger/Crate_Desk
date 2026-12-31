import { listOf } from './finance'
import { wireReader, wireRequest } from './moduleWire'
import { loanName } from './scanResolve'
import { object } from './equipmentWire'
import { PROJECT_STATUS_LABELS, type ProjectStatus } from '../types/project'
import { EQUIPMENT_STATUS_LABELS, type CustomerReportRow, type EquipmentReportRow, type EquipmentStatusKey, type KpiSnapshot, type OverdueReturn, type UnbilledProject } from '../types/reporting'

const KPIS = '/api/v1/reporting/kpis'

function counts<T extends string>(raw: unknown, labels: Record<T, string>): Record<T, number> {
  const read = wireReader(raw, 'Kennzahlen')
  return Object.fromEntries((Object.keys(labels) as T[]).map(key => [key, read.optional(key, read.number) ?? 0])) as Record<T, number>
}

function parseSnapshot(raw: unknown): KpiSnapshot {
  const read = wireReader(raw, 'Kennzahlen'), row = object(raw) ? raw : {}
  return {
    id: read.id('id'), snapshot_date: read.day('snapshot_date'), active_projects: read.number('active_projects'), equipment_out_count: read.number('equipment_out_count'), total_equipment: read.number('total_equipment'),
    open_invoices_amount: read.number('open_invoices_amount'), overdue_invoices_amount: read.number('overdue_invoices_amount'), monthly_revenue: read.number('monthly_revenue'), customer_count: read.number('customer_count'),
    utilization_pct: read.number('utilization_pct'), equipment_status: counts<EquipmentStatusKey>(row.equipment_status, EQUIPMENT_STATUS_LABELS), project_status: counts<ProjectStatus>(row.project_status, PROJECT_STATUS_LABELS), updated_at: read.time('updated_at'),
  }
}

const parseCustomer = (raw: unknown): CustomerReportRow => {
  const read = wireReader(raw, 'Auswertung je Kunde')
  return {
    customer_id: read.optional('customer_id', read.id), customer_name: read.text('customer_name'), invoiced_net: read.number('invoiced_net'), received: read.number('received'), open: read.number('open'),
    jobs: read.number('jobs'), last_job_id: read.optional('last_job_id', read.id), last_job_name: read.text('last_job_name'), last_job_date: read.day('last_job_date'),
  }
}

const parseEquipment = (raw: unknown): EquipmentReportRow => {
  const what = 'Auswertung je Gerät', read = wireReader(raw, what), utilization = object(raw) ? raw.utilization : undefined
  if (typeof utilization !== 'number' || !Number.isFinite(utilization)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
  return {
    equipment_id: read.id('equipment_id'), name: loanName(read.text('name'), read.optional('loan_partner', read.text)), is_active: read.flag('is_active'), quantity_total: read.number('quantity_total'), purchase_price: read.number('purchase_price'),
    rental_days: read.number('rental_days'), utilization, projects: read.number('projects'), rental_value: read.number('rental_value'), revenue: read.optional('revenue', read.number),
    damaged: read.number('damaged'), repairs: read.number('repairs'), repair_cost: read.number('repair_cost'),
  }
}

const parseUnbilled = (raw: unknown): UnbilledProject => {
  const read = wireReader(raw, 'Nicht abgerechnet')
  return {
    id: read.id('id'), name: read.text('name'), project_number: read.text('project_number'), status: read.oneOf('status', PROJECT_STATUS_LABELS), customer_id: read.optional('customer_id', read.id), customer_name: read.text('customer_name'),
    start_date: read.day('start_date'), end_date: read.day('end_date'), invoiced_net: read.number('invoiced_net'), open_documents: read.number('open_documents'),
  }
}

const parseReturn = (raw: unknown): OverdueReturn => {
  const read = wireReader(raw, 'Rückgabe überfällig')
  return {
    equipment_id: read.id('equipment_id'), equipment_name: read.text('equipment_name'), project_id: read.id('project_id'), project_name: read.text('project_name'), project_number: read.text('project_number'),
    quantity: read.number('quantity'), due_date: read.day('due_date'), due_at: read.optional('due_at', read.time), days_overdue: read.number('days_overdue'),
  }
}

export const reportingApi = {
  customers: (from: string, to: string) => wireRequest('get', `/api/v1/reporting/customers?from=${from}&to=${to}`, listOf(parseCustomer, 'Auswertung je Kunde')),
  equipment: (from: string, to: string) => wireRequest('get', `/api/v1/reporting/equipment?from=${from}&to=${to}`, raw => {
    const read = wireReader(raw, 'Auswertung je Gerät')
    return { revenue_linked: read.flag('revenue_linked'), rows: read.list('rows', parseEquipment) }
  }),
  unbilled: () => wireRequest('get', '/api/v1/reporting/unbilled', listOf(parseUnbilled, 'Nicht abgerechnet')),
  overdueReturns: () => wireRequest('get', '/api/v1/reporting/overdue-returns', listOf(parseReturn, 'Rückgabe überfällig')),
  /** null, solange noch nie Kennzahlen berechnet wurden. */
  current: () => wireRequest('get', KPIS, raw => raw === null ? null : parseSnapshot(raw)),
  history: (from: string, to: string) => wireRequest('get', `${KPIS}/history?from=${from}&to=${to}`, listOf(parseSnapshot, 'Kennzahlen')),
  refresh: () => wireRequest('post', `${KPIS}/refresh`, parseSnapshot, {}),
}
