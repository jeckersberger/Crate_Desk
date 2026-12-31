import { PROJECT_STATUS_LABELS, type ProjectStatus } from '../types/project'
import { INVOICE_STATUS_LABELS } from '../types/invoice'
import { customersApi } from './customers'
import { fetchPage, formatMoney } from './finance'
import { invoicesApi } from './invoices'
import { wireReader } from './moduleWire'

export interface QuickHit { id: string; title: string; subtitle: string; path: string }
export type QuickArea = 'equipment' | 'projekte' | 'kontakte' | 'rechnungen'

const HITS = 6
const text = (parts: (string | null | undefined)[]) => parts.filter(Boolean).join(' · ')

/** Sucht je Bereich im zuständigen Dienst; es werden nur die ersten Treffer geladen. */
export const quickSearch: Record<QuickArea, (term: string) => Promise<QuickHit[]>> = {
  equipment: async term => (await fetchPage('/api/v1/equipment', { search: term, search_sku: true, page: 1, per_page: HITS }, 'Equipment', raw => {
    const read = wireReader(raw, 'Equipment'), id = read.id('id')
    return { id, title: read.text('name'), subtitle: text([read.optional('sku', read.text), read.optional('barcode', read.text)]), path: `/equipment/${id}` }
  })).items,
  projekte: async term => (await fetchPage('/api/v1/projects', { search: term, page: 1, per_page: HITS }, 'Projekte', raw => {
    const read = wireReader(raw, 'Projekt'), id = read.id('id'), status = read.text('status')
    return { id, title: read.text('name'), subtitle: PROJECT_STATUS_LABELS[status as ProjectStatus] ?? status, path: `/projects/${id}` }
  })).items,
  kontakte: async term => (await customersApi.list({ search: term }, 1, HITS)).items.map(contact => ({
    id: contact.id, title: contact.company_name, subtitle: text([contact.email, contact.billing_address_city]), path: `/contacts/${contact.id}`,
  })),
  rechnungen: async term => (await invoicesApi.list({ q: term }, 1, HITS)).items.map(invoice => ({
    id: invoice.id, title: invoice.invoice_number || 'Rechnungsentwurf', subtitle: text([invoice.customer_name, INVOICE_STATUS_LABELS[invoice.status], formatMoney(invoice.total_gross)]), path: `/invoices/${invoice.id}`,
  })),
}
