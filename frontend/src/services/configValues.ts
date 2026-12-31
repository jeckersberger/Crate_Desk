import { api } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { record, unwrapStock } from '../types/equipmentStock'
export type ConfigValue = string | number | boolean | null | ConfigValue[] | { [key: string]: ConfigValue }
export interface ConfigEntry { key: string; value: ConfigValue; tenant_id?: string; id?: string; created_at?: string; updated_at?: string }
function validValue(v: unknown): v is ConfigValue {
  return v === null || typeof v === 'string' || typeof v === 'boolean' || typeof v === 'number' && Number.isFinite(v) || Array.isArray(v) && v.every(validValue) || record(v) && Object.values(v).every(validValue)
}
function path(key: string) { if (!/^[a-zA-Z0-9_.-]{1,200}$/.test(key)) throw new Error('Ungültiger Einstellungsschlüssel.'); return `/api/v1/config/${encodeURIComponent(key)}` }
export function parseConfigEntry(raw: unknown, tenant: string | null, key?: string): ConfigEntry {
  const v = unwrapStock(raw)
  if (!record(v) || typeof v.key !== 'string' || key !== undefined && v.key !== key || v.tenant_id !== undefined && v.tenant_id !== tenant || !Object.prototype.hasOwnProperty.call(v, 'value') || !validValue(v.value)) throw new Error('Einstellungsantwort ist unvollständig oder gehört zu einer anderen Firma.')
  return v as unknown as ConfigEntry
}
export const configValues = {
  async get(key: string): Promise<ConfigValue> { const scope = captureAuthSession(); const r = await api.get(path(key), { authSession: scope }); assertAuthSession(scope); return parseConfigEntry(r.data, scope.tenantId, key).value },
  async all(): Promise<ConfigEntry[]> { const scope = captureAuthSession(); const raw = unwrapStock((await api.get('/api/v1/config', { authSession: scope })).data); assertAuthSession(scope); if (raw === null) return []; if (!Array.isArray(raw)) throw new Error('Einstellungsliste ist ungültig.'); return raw.map(v => parseConfigEntry(v, scope.tenantId)) },
  async set(key: string, value: unknown): Promise<void> { if (!validValue(value)) throw new Error('Einstellungswert ist ungültig.'); const scope = captureAuthSession(); const r = await api.put(path(key), { value }, { authSession: scope }); assertAuthSession(scope); if (r.status !== 204) throw new Error('Speicherung wurde nicht eindeutig bestätigt.') },
}
