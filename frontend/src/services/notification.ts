import { api } from './api'
import { fetchPage } from './finance'
import { wireReader } from './moduleWire'

export interface BackendNotification {
  id: string
  type: string
  title: string
  message: string
  reference_id?: string
  reference_type?: string
  is_read: boolean
  created_at: string
}

export function parseNotification(raw: unknown): BackendNotification {
  const read = wireReader(raw, 'Benachrichtigung')
  return {
    id: read.id('id'), type: read.text('type'), title: read.text('title'), message: read.optional('message', read.text) ?? '',
    reference_id: read.optional('reference_id', read.id) ?? undefined, reference_type: read.optional('reference_type', read.text) ?? undefined,
    is_read: read.flag('is_read'), created_at: read.time('created_at'),
  }
}

export function rows(raw: unknown): unknown[] {
  if (!Array.isArray(raw)) throw new Error('Benachrichtigungen: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
  return raw
}

/** Seite, auf der sich der gemeldete Vorgang bearbeiten lässt. */
const TARGETS: Record<string, (id: string | undefined) => string> = {
  mail_message: () => '/mail/inbox', mailbox: () => '/settings/email-accounts', workflow_instance: () => '/workflows',
  project_task: id => id ? `/tasks?task=${id}` : '/tasks',
  quote: id => id ? `/quotes/${id}` : '/quotes', dunning: () => '/invoices/dunning',
  overdue_returns: () => '/reports?report=returns', maintenance: () => '/maintenance', crew_assignment: () => '/my-assignments',
  federation_loan: id => id ? `/federation?leihe=${id}` : '/federation',
  shop_order: id => id ? `/webshop/bestellungen/${id}` : '/webshop',
  equipment: id => id ? `/equipment/${id}` : '/warehouse', low_stock: () => '/warehouse?low=1',
}

export const notificationTarget = (referenceType: string | undefined, referenceId?: string): string | undefined => TARGETS[referenceType ?? '']?.(referenceId)

export const notificationApi = {
  list: async (params: { page: number; per_page: number }) => rows((await api.get<unknown>('/api/v1/notifications', { params })).data).map(parseNotification),
  page: (page: number, perPage: number, unreadOnly: boolean) =>
    fetchPage('/api/v1/notifications', { page, per_page: perPage, ...(unreadOnly ? { is_read: false } : {}) }, 'Benachrichtigungen', parseNotification),
  unreadCount: async () => wireReader((await api.get<unknown>('/api/v1/notifications/unread-count')).data, 'Benachrichtigungen').number('count'),
  markRead: async (id: string) => { await api.patch(`/api/v1/notifications/${id}/read`) },
  markAllRead: async () => { await api.post('/api/v1/notifications/mark-all-read') },

  /**
   * Öffnet den Kanal für neue Benachrichtigungen. Browser können bei WebSockets keinen
   * Authorization-Header setzen; das Token steht deshalb im Protokollfeld statt in der Adresse.
   */
  connect: (token: string) => new WebSocket(`${(api.defaults.baseURL || window.location.origin).replace(/^http/, 'ws')}/api/v1/notifications/ws`, ['cratedesk.notifications.v1', `bearer.${token}`]),
}
