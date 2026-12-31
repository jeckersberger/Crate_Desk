import type { ContactNote, ContactPerson, ContactPersonInput, Customer, CustomerInput, CustomerTexts } from '../types/customer'
import { api } from './api'
import { fetchPage, listOf, type Page } from './finance'
import { wireReader, wireRequest } from './moduleWire'

const CUSTOMERS = '/api/v1/customers'
const CONTACTS = '/api/v1/contacts'

/** Felder mit Beschriftung und der im Dienst erlaubten Länge. */
export const CUSTOMER_FIELDS: Record<keyof CustomerTexts, { label: string; max: number }> = {
  company_name: { label: 'Name', max: 255 }, customer_number: { label: 'Kundennummer', max: 50 },
  email: { label: 'E-Mail', max: 255 }, phone: { label: 'Telefon', max: 100 }, mobile: { label: 'Mobil', max: 100 }, website: { label: 'Internetseite', max: 240 },
  billing_address_street: { label: 'Straße und Hausnummer', max: 255 }, billing_address_zip: { label: 'PLZ', max: 20 },
  billing_address_city: { label: 'Ort', max: 100 }, billing_address_country: { label: 'Land', max: 100 },
  shipping_address_street: { label: 'Lieferanschrift: Straße und Hausnummer', max: 255 }, shipping_address_zip: { label: 'Lieferanschrift: PLZ', max: 20 },
  shipping_address_city: { label: 'Lieferanschrift: Ort', max: 100 }, shipping_address_country: { label: 'Lieferanschrift: Land', max: 100 },
  vat_id: { label: 'USt-IdNr.', max: 20 }, tax_number: { label: 'Steuernummer', max: 50 }, leitweg_id: { label: 'Leitweg-ID', max: 46 },
  electronic_address: { label: 'Elektronische Adresse für Rechnungen', max: 255 }, electronic_address_scheme: { label: 'Art der elektronischen Adresse', max: 4 },
  notes: { label: 'Notizen', max: 10000 },
}
const KEYS = Object.keys(CUSTOMER_FIELDS) as (keyof CustomerTexts)[]

export const emptyCustomer = (): CustomerInput => ({ ...Object.fromEntries(KEYS.map(key => [key, ''])) as unknown as CustomerTexts, billing_address_country: 'Deutschland', discount_bp: 0, document_language: '' })
export const customerInput = (customer: Customer): CustomerInput => ({ ...Object.fromEntries(KEYS.map(key => [key, customer[key]])) as unknown as CustomerTexts, discount_bp: customer.discount_bp, document_language: customer.document_language })

function parseCustomer(raw: unknown): Customer {
  const read = wireReader(raw, 'Kontakt')
  return {
    ...Object.fromEntries(KEYS.map(key => [key, read.text(key)])) as unknown as CustomerTexts, discount_bp: read.optional('discount_bp', read.number) ?? 0, document_language: read.optional('document_language', read.text) ?? '',
    id: read.id('id'), is_active: read.flag('is_active'), anonymized_at: read.optional('anonymized_at', read.time), created_at: read.time('created_at'), updated_at: read.time('updated_at'),
  }
}

function parsePerson(raw: unknown): ContactPerson {
  const read = wireReader(raw, 'Ansprechpartner')
  return {
    id: read.id('id'), customer_id: read.id('customer_id'), first_name: read.text('first_name'), last_name: read.text('last_name'), position: read.text('position'),
    email: read.text('email'), phone: read.text('phone'), mobile: read.text('mobile'), notes: read.text('notes'), is_primary: read.flag('is_primary'),
  }
}

function parseNote(raw: unknown): ContactNote {
  const read = wireReader(raw, 'Notiz')
  return { id: read.id('id'), content: read.text('content'), created_by: read.optional('created_by', read.id), created_at: read.time('created_at') }
}

export interface CustomerFilter { search?: string; archived?: boolean }

const list = (filter: CustomerFilter, page: number, perPage: number): Promise<Page<Customer>> => fetchPage(CUSTOMERS, {
  page, per_page: perPage, ...(filter.search ? { search: filter.search } : {}), ...(filter.archived ? { archived: true } : {}),
}, 'Kontakte', parseCustomer)

export const customersApi = {
  list,
  /** Alle Treffer für den Export. */
  all: async (filter: CustomerFilter): Promise<Customer[]> => {
    const rows = new Map<string, Customer>()
    for (let page = 1; ; page += 1) {
      const result = await list(filter, page, 100)
      result.items.forEach(customer => rows.set(customer.id, customer))
      if (page * 100 >= result.total || result.items.length === 0) return [...rows.values()]
    }
  },
  get: (id: string) => wireRequest('get', `${CUSTOMERS}/${id}`, parseCustomer),
  create: (input: CustomerInput) => wireRequest('post', CUSTOMERS, parseCustomer, input),
  update: (id: string, input: CustomerInput) => wireRequest('put', `${CUSTOMERS}/${id}`, parseCustomer, input),
  archive: async (id: string): Promise<void> => { await api.delete(`${CUSTOMERS}/${id}`) },
  restore: (id: string) => wireRequest('put', `${CUSTOMERS}/${id}`, parseCustomer, { is_active: true }),
}

export const contactPersonsApi = {
  list: (customerId: string) => wireRequest('get', `${CUSTOMERS}/${customerId}/contacts`, listOf(parsePerson, 'Ansprechpartner')),
  create: (customerId: string, input: ContactPersonInput) => wireRequest('post', CONTACTS, parsePerson, { ...input, customer_id: customerId }),
  update: (id: string, input: ContactPersonInput) => wireRequest('put', `${CONTACTS}/${id}`, parsePerson, input),
  remove: async (id: string): Promise<void> => { await api.delete(`${CONTACTS}/${id}`) },
  notes: (id: string) => wireRequest('get', `${CONTACTS}/${id}/notes`, listOf(parseNote, 'Notizen')),
  addNote: (id: string, content: string) => wireRequest('post', `${CONTACTS}/${id}/notes`, parseNote, { content }),
}
