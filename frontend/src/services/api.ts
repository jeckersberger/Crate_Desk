import { configValues } from './configValues'
import { readProject, readProjectPage, readProjectCalendar, readProjectCounts, type ProjectListOptions, type ProjectCalendarEvent } from './projectReads'
import { parseEquipment, parseEquipmentBundle, parseEquipmentBundleList, parseEquipmentPage, parseEquipmentType, object, integer } from './equipmentWire'
import { equipmentMasterdata } from './equipmentMasterdata'
import type { EquipmentInput, EquipmentMetadataInput, EquipmentTypeInput, EquipmentTypeMetadataInput } from '../types/equipment'
import type { ProjectStatus } from '../types/project'
import { equipmentPageRequest, equipmentPageTransform } from './equipmentPagination'
import axios, { AxiosInstance } from 'axios'
import { installSessionAuthentication } from './authSession'

const API_BASE_URL = import.meta.env.VITE_API_BASE_URL || ''

// Create axios instance
export const api: AxiosInstance = axios.create({
  baseURL: API_BASE_URL,
  headers: {
    'Content-Type': 'application/json',
  },
})

installSessionAuthentication(api)

// Preserve the public payload API after validating the response's session.
api.interceptors.response.use(response => {
  if (response.data && typeof response.data === 'object' && 'data' in response.data) {
    const hasError = response.data.error && typeof response.data.error === 'object'
    if (!hasError && ('error' in response.data || 'message' in response.data)) response.data = response.data.data
  }
  return response
})
// Equipment API endpoints
export const equipmentApi = {
  /** search umfasst Name, Beschreibung, SKU, Barcode und Seriennummer. */
  list: (params: { limit?: number; offset?: number; search?: string; status?: string; category_id?: string; location_id?: string; type_id?: string; held?: boolean; ids?: string[] } = {}) =>
    api.get('/api/v1/equipment', { params: { ...params, ids: params.ids?.join(','), search: params.search?.trim() || undefined, search_sku: params.search?.trim() ? true : undefined, limit: undefined, offset: undefined, ...equipmentPageRequest(params.limit, params.offset) }, transformResponse: equipmentPageTransform }).then(res => parseEquipmentPage(res.data)),

  getById: (id: string) =>
    api.get(`/api/v1/equipment/${id}`).then(res => parseEquipment(res.data)),

  create: (data: object) =>
    equipmentMasterdata.createEquipment(data as EquipmentInput).then(receipt => receipt.equipment),

  update: (id: string, data: EquipmentMetadataInput & { updated_at: string }) => {
    const { updated_at, ...changes } = data
    return equipmentMasterdata.updateEquipmentMetadata(id, updated_at, changes).then(receipt => receipt.after)
  },

  delete: (id: string) =>
    api.delete(`/api/v1/equipment/${id}`).then(res => res.data),

  getAvailability: (id: string, from: string, to: string) =>
    import('./equipmentAvailability').then(({ equipmentAvailability }) => equipmentAvailability.load(id, from, to)),
}

// Equipment Type API endpoints (Typ/Instanz-Hierarchie)
export const equipmentTypeApi = {
  list: (params: { limit?: number; offset?: number; category_id?: string } = {}) =>
    api.get('/api/v1/equipment-types', { params: { category_id: params.category_id, ...equipmentPageRequest(params.limit, params.offset) }, transformResponse: equipmentPageTransform }).then(res => {
      if (!object(res.data) || !Array.isArray(res.data.data)) throw new Error('Ungültige Typenliste.')
      return { data: res.data.data.map(parseEquipmentType), total: integer(res.data.total, 'total'), limit: integer(res.data.limit, 'limit', 1), offset: integer(res.data.offset, 'offset') }
    }),
  getById: (id: string) => api.get(`/api/v1/equipment-types/${id}`).then(res => parseEquipmentType(res.data)),
  create: (data: EquipmentTypeInput) => equipmentMasterdata.createType(data).then(receipt => receipt.equipment_type),
  update: (id: string, data: EquipmentTypeMetadataInput & { updated_at: string }) => {
    const { updated_at, ...changes } = data
    return equipmentMasterdata.updateType(id, updated_at, changes).then(receipt => receipt.after)
  },
  delete: (id: string) => api.delete(`/api/v1/equipment-types/${id}`).then(res => res.data),
  createItems: (id: string, count: number, expectedUpdatedAt: string) =>
    equipmentMasterdata.addTypeItems(id, expectedUpdatedAt, { count }),
}

// Category API endpoints
export const categoryApi = {
  list: () =>
    api.get('/api/v1/categories').then(res => res.data),

  getById: (id: string) =>
    api.get(`/api/v1/categories/${id}`).then(res => res.data),

  create: (data: object) =>
    api.post('/api/v1/categories', data).then(res => res.data),

  update: (id: string, data: object) =>
    api.put(`/api/v1/categories/${id}`, data).then(res => res.data),

  delete: (id: string) =>
    api.delete(`/api/v1/categories/${id}`).then(res => res.data),
}

// Project API endpoints
export const projectApi = {
  list: (page = 1, limit = 50, options: ProjectListOptions = {}) => {
    return readProjectPage(api, page, limit, options)
  },
  counts: () => readProjectCounts(api),
  getById: (id: string) => readProject(api, id),

  create: (data: object) =>
    api.post('/api/v1/projects', data).then(res => res.data),

  update: (id: string, data: object, operationId = crypto.randomUUID()) =>
    api.put(`/api/v1/projects/${id}`, data, {
      headers: { 'Idempotency-Key': operationId },
    }).then(res => res.data),

  updateStatus: (id: string, status: ProjectStatus): Promise<void> =>
    api.patch(`/api/v1/projects/${id}/status`, { status, operation_id: crypto.randomUUID() }).then(() => undefined),

  delete: (id: string, operationId = crypto.randomUUID()) =>
    api.delete(`/api/v1/projects/${id}`, {
      headers: { 'Idempotency-Key': operationId },
    }).then(res => res.data),

  getCalendar: (start: string, end: string, signal?: AbortSignal): Promise<ProjectCalendarEvent[]> => readProjectCalendar(api, start, end, signal),

  getPackingListHTML: (id: string) =>
    api.get(`/api/v1/projects/${id}/packing-list/html`, { responseType: 'blob' }).then(res => res.data),

  getPackingListJSON: (id: string) =>
    api.get(`/api/v1/projects/${id}/packing-list`).then(res => res.data),
}

// ============================================================================
// CONTACTS/CRM API endpoints
// ============================================================================
export const contactApi = {
  list: (params?: { search?: string; limit?: number }) =>
    api.get('/api/v1/customers', { params }).then(res => res.data),

  getById: (id: string) =>
    api.get(`/api/v1/customers/${id}`).then(res => res.data),
}

// ============================================================================
// CONFIG API - Settings/Config key-value store
// ============================================================================
export const configApi = {
  getAll: () =>
    configValues.all(),

  get: (key: string) =>
    configValues.get(key),

  set: (key: string, value: string | number | boolean | null | object) =>
    configValues.set(key, value),
}

// ============================================================================
// Equipment Bundles API (inventory service)
// ============================================================================
export const equipmentBundleApi = {
  list: (params: { page?: number; limit?: number } = {}) =>
    api.get('/api/v1/equipment-bundles', { params }).then(res => parseEquipmentBundleList(res.data)),

  getById: (id: string) =>
    api.get(`/api/v1/equipment-bundles/${id}`).then(res => parseEquipmentBundle(res.data)),

  create: (data: { name: string; description?: string; category_id?: string }) =>
    api.post('/api/v1/equipment-bundles', data).then(res => res.data),

  update: (id: string, data: { name?: string; description?: string; category_id?: string }) =>
    api.put(`/api/v1/equipment-bundles/${id}`, data).then(res => res.data),

  delete: (id: string) =>
    api.delete(`/api/v1/equipment-bundles/${id}`).then(() => undefined),

  addItem: (bundleId: string, data: { equipment_type_id: string; quantity: number }) =>
    api.post(`/api/v1/equipment-bundles/${bundleId}/items`, data).then(res => res.data),

  removeItem: (bundleId: string, itemId: string) =>
    api.delete(`/api/v1/equipment-bundles/${bundleId}/items/${itemId}`).then(() => undefined),
}
