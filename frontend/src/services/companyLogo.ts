import axios from 'axios'
import { api } from './api'

const LOGO = '/api/v1/tenants/current/logo'
/** Der Dienst nimmt höchstens zwei Megabyte an und prüft die Datei selbst noch einmal. */
export const MAX_LOGO_BYTES = 2 * 1024 * 1024
export const LOGO_TYPES = ['image/png', 'image/jpeg']
export const logoKey = ['company-logo'] as const

/** Ohne Logo antwortet der Dienst leer. */
const imageOnly = (body: unknown) => body instanceof Blob && body.size > 0 && LOGO_TYPES.includes(body.type) ? body : null

export const companyLogo = {
  load: async (): Promise<Blob | null> => imageOnly((await api.get<unknown>(LOGO, { responseType: 'blob' })).data),
  save: async (file: File): Promise<void> => { await api.put(LOGO, await file.arrayBuffer(), { headers: { 'Content-Type': file.type } }) },
  remove: async (): Promise<void> => { await api.delete(LOGO) },
  /** Anmeldeseite: ohne Sitzung, und nur wenn auf dem Server genau eine Firma arbeitet. */
  loadPublic: async (): Promise<Blob | null> => imageOnly((await axios.get<unknown>(`${api.defaults.baseURL || ''}/api/v1/auth/branding/logo`, { responseType: 'blob' })).data),
}

export function logoProblem(file: File): string {
  if (!LOGO_TYPES.includes(file.type)) return 'Bitte ein Bild im Format PNG oder JPG auswählen.'
  if (file.size > MAX_LOGO_BYTES) return 'Das Bild ist zu groß. Erlaubt sind höchstens 2 MB.'
  return ''
}
