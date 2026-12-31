export interface Packlist {
  id: string; project_id: string; name: string; status: string; operation_id?: string
}
export interface PackItem {
  id: string; packlist_id: string; equipment_id: string; allocation_id?: string
  packing_revision: number; operation_id?: string; reconciliation_required: boolean
  quantity_planned: number; quantity_packed: number; quantity_checked_out: number
  quantity_returned: number; quantity_damaged: number; quantity_consumed: number; outstanding: number
  source_kind?: string; status: string
}
export interface PackingEquipment { id: string; name: string; barcode: string; location: string }
export const isRecord = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)
export const isUuid = (value: unknown): value is string => typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(value)
export const integer = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
export const unwrapPacking = (value: unknown): unknown => isRecord(value) && 'data' in value ? value.data : value
export function parsePacklist(value: unknown, projectId: string): Packlist {
  if (!isRecord(value) || !isUuid(value.id) || value.project_id !== projectId || typeof value.name !== 'string' ||
      typeof value.status !== 'string' || !['draft', 'packing', 'complete'].includes(value.status)) throw new Error('Ungültige Packliste oder falsches Projekt.')
  return { id: value.id, project_id: projectId, name: value.name, status: value.status,
    operation_id: typeof value.operation_id === 'string' ? value.operation_id : undefined }
}
export function parsePackItem(value: unknown, packlistId: string): PackItem {
  if (!isRecord(value) || !isUuid(value.id) || value.packlist_id !== packlistId || !isUuid(value.equipment_id) ||
      typeof value.reconciliation_required !== 'boolean' || typeof value.status !== 'string' ||
      !integer(value.quantity_planned) || !integer(value.quantity_packed) || !integer(value.quantity_checked_out) ||
      !integer(value.quantity_returned) || !integer(value.quantity_damaged) || !integer(value.outstanding) ||
      !integer(value.quantity_consumed ?? 0) || !integer(value.packing_revision ?? 0)) throw new Error('Ungültige Packposition oder falsche Packliste.')
  // Legacy status/quantity flags remain visible; they must not imply core confirmation.
  if (!value.reconciliation_required && (!isUuid(value.allocation_id) || !integer(value.packing_revision) || value.packing_revision < 1 ||
      value.quantity_checked_out > value.quantity_packed || value.quantity_packed > value.quantity_planned ||
      value.quantity_returned + value.quantity_damaged + value.outstanding !== value.quantity_checked_out ||
      !['planned', 'packing', 'packed', 'loaded', 'partial_return', 'returned', 'cancelled', 'removed'].includes(value.status))) {
    throw new Error('Ungültige bestätigte Packmengen.')
  }
  return { id: value.id, packlist_id: packlistId, equipment_id: value.equipment_id,
    allocation_id: typeof value.allocation_id === 'string' ? value.allocation_id : undefined,
    packing_revision: integer(value.packing_revision) ? value.packing_revision : 0,
    operation_id: typeof value.operation_id === 'string' ? value.operation_id : undefined,
    reconciliation_required: value.reconciliation_required, quantity_planned: value.quantity_planned,
    quantity_packed: value.quantity_packed, quantity_checked_out: value.quantity_checked_out,
    quantity_returned: value.quantity_returned, quantity_damaged: value.quantity_damaged, quantity_consumed: integer(value.quantity_consumed) ? value.quantity_consumed : 0, outstanding: value.outstanding,
    source_kind: typeof value.source_kind === 'string' ? value.source_kind : undefined, status: value.status }
}

export const packingStatus = (status: string) => ({ draft: 'Entwurf', packing: 'In Vorbereitung', complete: 'Abgeschlossen', planned: 'Geplant', packed: 'Vorbereitet', loaded: 'Ausgegeben', partial_return: 'Teilweise zur\u00fcck', returned: 'Zur\u00fcck', cancelled: 'Storniert', removed: 'Entfernt' }[status] || status)
export const packingSource = (source?: string) => ({ manual: 'Direktzuweisung', reservation: 'Reservierung', packlist: 'Packliste' }[source || ''] || 'Altbestand')
