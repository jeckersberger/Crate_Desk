import { api } from './api'
import { rows } from './notification'
import { wireReader } from './moduleWire'

/** Anlässe, über die CrateDesk informiert. Die Reihenfolge ist zugleich die der Einstellungen. */
export const NOTIFICATION_EVENTS = {
  quote_answered: { group: 'office', label: 'Angebot angenommen oder abgelehnt', description: 'Sobald ein Kunde über seinen Link antwortet.' },
  shop_order: { group: 'office', label: 'Neue Bestellung im Webshop', description: 'Sobald ein Kunde im Webshop anfragt oder bestellt oder seine Bestellung zurückzieht.' },
  invoices_overdue: { group: 'office', label: 'Überfällige Rechnungen', description: 'Einmal am Tag, solange Rechnungen überfällig sind.' },
  partner_loans: { group: 'office', label: 'Leihe mit Partnerfirmen', description: 'Neue Anfragen, Antworten und Änderungen von verbundenen Partnerfirmen.' },
  returns_overdue: { group: 'warehouse', label: 'Überfällige Rückgaben', description: 'Einmal am Tag, solange vermietete Geräte nicht zurück sind.' },
  low_stock: { group: 'warehouse', label: 'Mindestbestand unterschritten', description: 'Einmal je Artikel, sobald zu wenig im Lager ist, und wieder nach dem Auffüllen.' },
  checks_due: { group: 'warehouse', label: 'Fällige Prüfungen und Wartungen', description: 'Einmal am Tag, solange E-Checks oder Wartungspläne fällig sind, und 14 Tage vorher.' },
  crew_assignment: { group: 'own', label: 'Neuer oder geänderter Einsatz', description: 'Wenn die Planung eine Person einteilt, umplant oder absagt.' },
  crew_reminder: { group: 'own', label: 'Erinnerung am Tag vor dem Einsatz', description: 'Am Morgen des Vortags.' },
  task_assigned: { group: 'own', label: 'Neue Aufgabe', description: 'Wenn jemand anders eine Aufgabe zuweist.' },
  task_due: { group: 'own', label: 'Fällige und überfällige Aufgaben', description: 'Am Tag der Fälligkeit, danach einmal täglich zusammengefasst.' },
  mail_received_personal: { group: 'mail', label: 'Neue E-Mail im persönlichen Postfach', description: 'Sobald CrateDesk beim Abruf neue E-Mails in deinem eigenen Postfach findet.' },
  mail_received_shared: { group: 'mail', label: 'Neue E-Mail in einem gemeinsamen Postfach', description: 'Für die Postfächer „Allgemein“ und „Rechnungen“ deiner Firma.' },
  mail_sync_failed: { group: 'mail', label: 'Postfach kann nicht abgerufen werden', description: 'Nach mehreren Fehlversuchen, für Postfächer, die du angelegt hast.' },
} as const

export type NotificationEvent = keyof typeof NOTIFICATION_EVENTS
export type NotificationChannel = 'in_app' | 'email'
export interface NotificationPreference { type: NotificationEvent; channel: NotificationChannel; enabled: boolean; recipient_email: string; /** Die Firma hat den Anlass für alle abgeschaltet. */ company_off: boolean }
export interface CompanyPreference { type: NotificationEvent; enabled: boolean }

const CHANNELS: Record<NotificationChannel, string> = { in_app: '', email: '' }
const WHAT = 'Benachrichtigungen'

function parsePreference(raw: unknown): NotificationPreference {
  const read = wireReader(raw, WHAT)
  return { type: read.oneOf('type', NOTIFICATION_EVENTS), channel: read.oneOf('channel', CHANNELS), enabled: read.flag('enabled'), recipient_email: read.optional('recipient_email', read.text) ?? '', company_off: read.optional('company_off', read.flag) ?? false }
}

function parseCompany(raw: unknown): CompanyPreference {
  const read = wireReader(raw, WHAT)
  return { type: read.oneOf('type', NOTIFICATION_EVENTS), enabled: read.flag('enabled') }
}

const unconfirmed = () => new Error('Die Speicherung wurde nicht bestätigt. Bitte neu laden.')

export const notificationPreferencesApi = {
  list: async () => rows((await api.get<unknown>('/api/v1/notification-preferences')).data).map(parsePreference),
  update: async (change: Pick<NotificationPreference, 'type' | 'channel' | 'enabled'>) => {
    const saved = parsePreference((await api.put<unknown>('/api/v1/notification-preferences', change)).data)
    if (saved.type !== change.type || saved.channel !== change.channel || saved.enabled !== change.enabled) throw unconfirmed()
    return saved
  },
  /** Gilt für alle Benutzer der Firma; nur für Administratoren und Manager. */
  company: async () => rows((await api.get<unknown>('/api/v1/notification-preferences/company')).data).map(parseCompany),
  updateCompany: async (change: CompanyPreference) => {
    const saved = parseCompany((await api.put<unknown>('/api/v1/notification-preferences/company', change)).data)
    if (saved.type !== change.type || saved.enabled !== change.enabled) throw unconfirmed()
    return saved
  },
}
