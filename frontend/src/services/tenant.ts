import { api } from './api'

export interface Tenant {
  id: string
  name: string
  slug: string
  email: string
  phone: string
  address_street: string
  address_zip: string
  address_city: string
  address_country: string
  tax_number: string
  vat_id: string
  currency: string
  invoice_prefix: string
}
export type TenantInput = Partial<Omit<Tenant, 'id' | 'slug'>>

function parseTenant(raw: unknown): Tenant {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) throw new Error('Ungültige Firmendaten.')
  const row = raw as Record<string, unknown>
  if (typeof row.id !== 'string' || typeof row.name !== 'string' || typeof row.slug !== 'string') throw new Error('Unvollständige Firmendaten.')
  const text = (key: string) => typeof row[key] === 'string' ? row[key] as string : ''
  return {
    id: row.id, name: row.name, slug: row.slug, email: text('email'), phone: text('phone'),
    address_street: text('address_street'), address_zip: text('address_zip'), address_city: text('address_city'), address_country: text('address_country'),
    tax_number: text('tax_number'), vat_id: text('vat_id'), currency: text('currency'), invoice_prefix: text('invoice_prefix'),
  }
}

/** Company of the signed-in user. */
export const tenantApi = {
  current: async (): Promise<Tenant> => parseTenant((await api.get('/api/v1/tenants/current')).data),
  update: async (input: TenantInput): Promise<Tenant> => parseTenant((await api.put('/api/v1/tenants/current', input)).data),
}
