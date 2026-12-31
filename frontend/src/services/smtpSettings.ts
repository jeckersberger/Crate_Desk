import { api } from './api'
import { record, count, unwrapStock } from '../types/equipmentStock'
import { useAuthStore } from '../stores/authStore'
import { uuid } from './locationStock'
import { captureCountSelection, assertCountSelection, type CountSelectionOwner } from './countEquipment'
import { browserStorage } from './localBrowserStorage'
import { withTabLock } from '../utils/tabLock'
export type SmtpOwner = CountSelectionOwner
export const smtpOwner = captureCountSelection, assertSmtpOwner = assertCountSelection
export interface SmtpConfig { host: string; port: number; username: string; sender_name: string; sender_email: string; bcc_email: string; tls_mode: string; password_set: boolean; revision: number; configured: boolean }
export interface SmtpSave { expected_revision: number; host: string; port: number; username: string; sender_name: string; sender_email: string; bcc_email: string; tls_mode: 'starttls' | 'implicit'; password_action: 'keep' | 'replace' | 'clear'; password?: string }
export interface SmtpTestCommand { operation_id: string; expected_revision: number; to: string }
export interface SmtpTestResult { operation_id: string; tenant_id: string; actor_id: string; revision: number; to: string; status: 'accepted' | 'unknown' | 'failure'; code: string; attempted_at: string }
export function smtpAdmin() { try { const v: unknown = JSON.parse(atob((useAuthStore.getState().token || '').split('.')[1].replace(/-/g, '+').replace(/_/g, '/'))); return record(v) && v.role === 'admin' } catch { return false } }
const email = (v: unknown): v is string => typeof v === 'string' && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v) && v.length <= 254
export function parseSmtpConfig(raw: unknown): SmtpConfig {
  const v = unwrapStock(raw)
  if (!record(v) || ['host', 'username', 'sender_name', 'sender_email', 'bcc_email', 'tls_mode'].some(k => typeof v[k] !== 'string') || !count(v.port) || v.port < 1 || v.port > 65535 || !count(v.revision) || typeof v.configured !== 'boolean' || typeof v.password_set !== 'boolean' || !['starttls', 'implicit'].includes(String(v.tls_mode)) || 'password' in v || v.configured && (!v.host || !v.port || !['starttls', 'implicit'].includes(String(v.tls_mode)) || !email(v.sender_email))) throw new Error('SMTP-Einstellungen sind unvollständig oder enthalten unerwartete Geheimnisse.')
  return v as unknown as SmtpConfig
}
function validateSave(c: SmtpSave) {
  const bytes = (value: string) => new TextEncoder().encode(value).length
  if (bytes(c.host) > 253 || /[\s:/\\]/.test(c.host) || bytes(c.username) > 320 || bytes(c.sender_name) > 200 || bytes(c.password || '') > 4096 || /[\r\n\0]/.test(c.username + c.sender_name)) throw new Error('SMTP-Feldlängen und ungültige Steuerzeichen prüfen.')
  if (!count(c.expected_revision) || !c.host.trim() || /[\s/]/.test(c.host) || !count(c.port) || c.port < 1 || c.port > 65535 || !email(c.sender_email) || c.bcc_email !== '' && !email(c.bcc_email) || !['starttls', 'implicit'].includes(c.tls_mode) || !['keep', 'replace', 'clear'].includes(c.password_action) || c.password_action === 'replace' && !c.password || c.password_action !== 'replace' && c.password !== undefined) throw new Error('SMTP-Host, Port, Absender und Kennwortaktion prüfen.')
}
function permission(s: SmtpOwner) { assertSmtpOwner(s); if (!smtpAdmin()) throw new Error('SMTP-Einstellungen sind nur für Administratoren verfügbar.') }
const key = (s: SmtpOwner, slot: string) => `smtp-test:${s.server}:${s.tenantId}:${s.userId}:${slot}`
function read<T>(s: SmtpOwner, slot: string, parse: (v: unknown) => T): T | null { assertSmtpOwner(s); const raw = browserStorage().getItem(key(s, slot)); return raw === null ? null : parse(JSON.parse(raw)) }
function command(v: unknown): SmtpTestCommand { if (!record(v) || !uuid(v.operation_id) || !count(v.expected_revision) || v.expected_revision < 1 || !email(v.to) || Object.keys(v).length !== 3) throw new Error('Gespeicherter SMTP-Testauftrag ist ungültig.'); return v as unknown as SmtpTestCommand }
export function parseSmtpTest(s: SmtpOwner, c: SmtpTestCommand, raw: unknown): SmtpTestResult {
  const v = unwrapStock(raw)
  if (!record(v) || v.operation_id !== c.operation_id || v.tenant_id !== s.tenantId || v.actor_id !== s.userId || v.revision !== c.expected_revision || v.to !== c.to || !['accepted', 'unknown', 'failure'].includes(String(v.status)) || typeof v.code !== 'string' || !v.code || typeof v.attempted_at !== 'string' || !Number.isFinite(Date.parse(v.attempted_at))) throw new Error('SMTP-Testantwort gehört nicht zum gespeicherten Auftrag. Der Auftrag bleibt erhalten.')
  return v as unknown as SmtpTestResult
}
export const pendingSmtpTest = (s: SmtpOwner) => read(s, 'pending', command)
async function locked<T>(s: SmtpOwner, fn: () => Promise<T>) { permission(s); if (!navigator.locks) throw new Error('Dieser Browser unterstützt keine sichere Koordination mehrerer Fenster.'); return withTabLock(key(s, 'lock'), async () => { permission(s); return fn() }) }
async function retry(s: SmtpOwner) {
  const c = pendingSmtpTest(s); if (!c) return null
  const receipt = parseSmtpTest(s, c, (await api.post('/api/v1/config/smtp-test', c, { authSession: s, timeout: 35000 })).data); assertSmtpOwner(s)
  browserStorage().setItem(key(s, 'last'), JSON.stringify({ command: c, receipt })); if (receipt.status !== 'unknown' || receipt.code !== 'interrupted_attempt') browserStorage().removeItem(key(s, 'pending')); return receipt
}
export const smtpSettings = {
  async get(s: SmtpOwner) { permission(s); const r = await api.get('/api/v1/config/smtp', { authSession: s }); assertSmtpOwner(s); return parseSmtpConfig(r.data) },
  async save(s: SmtpOwner, c: SmtpSave) { permission(s); validateSave(c); const v = parseSmtpConfig((await api.put('/api/v1/config/smtp', c, { authSession: s })).data); assertSmtpOwner(s); if (v.revision !== c.expected_revision + 1 || ['host', 'port', 'username', 'sender_name', 'sender_email', 'bcc_email', 'tls_mode'].some(k => v[k as keyof SmtpConfig] !== c[k as keyof SmtpSave]) || c.password_action === 'replace' && !v.password_set || c.password_action === 'clear' && v.password_set) throw new Error('SMTP-Speicherantwort passt nicht zum Auftrag. Aktuellen Stand laden und vergleichen.'); return v },
  test: (s: SmtpOwner, revision: number, to: string) => locked(s, async () => { if (pendingSmtpTest(s)) throw new Error('Zuerst den gespeicherten Testauftrag klären.'); const c = command({ operation_id: crypto.randomUUID(), expected_revision: revision, to: to.trim() }); browserStorage().setItem(key(s, 'pending'), JSON.stringify(c)); return retry(s) }),
  retry: (s: SmtpOwner) => locked(s, () => retry(s)),
  last: (s: SmtpOwner) => read(s, 'last', raw => { if (!record(raw)) throw new Error('Ungültige SMTP-Testbestätigung.'); return parseSmtpTest(s, command(raw.command), raw.receipt) }),
}
