import axios, { type AxiosResponseTransformer } from 'axios'

export function equipmentPageRequest(limit = 20, offset = 0) {
  if (!Number.isSafeInteger(limit) || limit < 1 || !Number.isSafeInteger(offset) || offset < 0) throw new Error('Ungültige Seitenauswahl.')
  const perPage = Math.min(limit, 100)
  if (offset % perPage !== 0) throw new Error('Seitenauswahl passt nicht zur Seitengröße.')
  return { page: offset / perPage + 1, per_page: perPage }
}

const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)
const integer = (value: unknown): value is number => Number.isSafeInteger(value) && Number(value) >= 0

// This request-local transform runs before the shared response unwrap and keeps
// pagination alongside the rows without changing other endpoints' payload API.
const defaultTransforms = axios.defaults.transformResponse
export const equipmentPageTransform: AxiosResponseTransformer[] = [
  ...(Array.isArray(defaultTransforms) ? defaultTransforms : defaultTransforms ? [defaultTransforms] : []),
  (payload: unknown) => {
    if (record(payload) && payload.error) return payload
    if (record(payload) && Array.isArray(payload.data) && !('meta' in payload)) {
      if (!payload.data.every(row => record(row) && typeof row.id === 'string' && typeof row.name === 'string')) {
        throw new Error('Unvollständige Geräteliste. Bitte erneut laden.')
      }
      return { data: payload.data, total: payload.data.length, limit: Math.max(payload.data.length, 1), offset: 0 }
    }
    if (!record(payload) || !Array.isArray(payload.data) || !record(payload.meta) ||
        !(integer(payload.meta.total) || !('total' in payload.meta) && payload.data.length === 0) || !integer(payload.meta.page) || payload.meta.page < 1 ||
        !integer(payload.meta.per_page) || payload.meta.per_page < 1 || payload.meta.per_page > 100 ||
        !payload.data.every(row => record(row) && typeof row.id === 'string' && typeof row.name === 'string')) {
      throw new Error('Unvollständige Geräteliste. Bitte erneut laden.')
    }
    // Go omits total=0; only an empty page may use that omitted zero.
    return { data: payload.data, total: payload.meta.total ?? 0, limit: payload.meta.per_page, offset: (payload.meta.page - 1) * payload.meta.per_page }
  },
]
