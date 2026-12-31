import axios from 'axios'
import { record } from '../types/equipmentStock'
const transport = axios.create({ baseURL: import.meta.env.VITE_API_BASE_URL || '', timeout: 15000, headers: { 'Content-Type': 'application/json' }, withCredentials: false })
async function send(path: string, body: Record<string, string>): Promise<void> {
  const raw: unknown = (await transport.post(path, body)).data
  if (!record(raw) || raw.error !== null || !record(raw.data) || typeof raw.data.message !== 'string' || !raw.data.message.trim()) throw new Error('Die Anfrage wurde nicht eindeutig bestätigt. Bitte erneut versuchen.')
}
export function passwordProblem(value: string): string {
  if (value.length < 8) return 'Das Passwort muss mindestens 8 Zeichen lang sein.'
  if (new TextEncoder().encode(value).length > 128) return 'Das Passwort ist zu lang (höchstens 128 UTF-8-Bytes).'
  return ''
}
export function recoveryError(error: unknown): string {
  if (axios.isAxiosError(error)) {
    const raw: unknown = error.response?.data, code = record(raw) && record(raw.error) ? raw.error.code : null
    if (code === 'RESET_TOKEN_INVALID') return 'Der Link ist ungültig, abgelaufen oder bereits verwendet. Bitte einen neuen Link anfordern.'
    if (code === 'WEAK_PASSWORD') return 'Das Passwort erfüllt die Anforderungen nicht. Mindestens 8 Zeichen und höchstens 128 UTF-8-Bytes verwenden.'
    if (error.response?.status === 429) return 'Zu viele Anfragen. Bitte später erneut versuchen.'
    if (error.response?.status === 400) return 'Die Angaben konnten nicht bestätigt werden. Bitte prüfen und erneut versuchen.'
    return 'Der Dienst ist gerade nicht erreichbar. Die Anfrage ist nicht bestätigt. Bitte erneut versuchen.'
  }
  return error instanceof Error ? error.message : 'Die Anfrage konnte nicht bestätigt werden.'
}
export const passwordRecovery = {
  request(email: string, tenantSlug: string): Promise<void> {
    if (!tenantSlug.trim()) throw new Error('Bitte die Firmenkennung eingeben.')
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.trim())) throw new Error('Bitte eine gültige E-Mail-Adresse eingeben.')
    return send('/api/v1/auth/forgot-password', { email: email.trim(), tenant_slug: tenantSlug.trim() })
  },
  reset(token: string, password: string): Promise<void> {
    if (!/^[0-9a-f]{64}$/i.test(token)) throw new Error('Der Link ist ungültig. Bitte einen neuen Link anfordern.')
    const problem = passwordProblem(password); if (problem) throw new Error(problem)
    return send('/api/v1/auth/reset-password', { token, new_password: password })
  },
}
