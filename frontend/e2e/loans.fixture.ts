import type { Page } from '@playwright/test'
import { endInstant, startInstant } from '../src/utils/berlinTime'
import { customer, equipmentRow, project, projectRow, serve, type Row, type Write } from './core.fixture'

export const south = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', north = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'
export const spot = '11111111-1111-4111-8111-111111111111', loanId = '99999999-9999-4999-8999-999999999999', borrowed = '22222222-2222-4222-8222-222222222222'
export const from = '2027-05-01T06:00:00Z', until = '2027-05-03T16:00:00Z'
const DONE = ['returned', 'canceled', 'rejected', 'closed', 'declined', 'withdrawn']

/** Zeile der gemeinsamen Liste, wie der Dienst sie aus einer von Hand geführten Zumietung macht. */
export const manualEntry = (row: Row): Row => ({
  source: 'manual', id: row.id, role: 'borrower', partner_id: row.partner_id, partner_name: row.partner_name, title: `${row.quantity} × ${row.item_description}`, status: row.status,
  from: startInstant(String(row.start_date)), until: endInstant(String(row.end_date)), total: row.total_cost, project_id: row.project_id, project_name: row.project_name,
  wish_open: false, proposal: false, undelivered: false, noted: false, brought_back: false,
})
export const matching = (entries: Row[], query: URLSearchParams) => entries.filter(entry => (!query.get('role') || entry.role === query.get('role'))
  && (!query.get('project_id') || entry.project_id === query.get('project_id'))
  && (!query.get('open') || (query.get('open') === 'true') !== DONE.includes(String(entry.status)))
  && String(entry.title).toLowerCase().includes((query.get('search') ?? '').toLowerCase()))

export const line = (over: Row = {}): Row => ({ kind: 'type', id: spot, name: 'LED-Spot', unit: 'Stück', quantity: 4, pieces: 1, price: 4500, seen: 4500, ...over })
export const terms = (over: Row = {}): Row => ({ from, until, lines: [line()], ...over })
export const loan = (over: Row = {}): Row => ({
  id: loanId, role: 'lender', partner_id: south, partner_name: 'Lichtverleih Süd', status: 'requested', terms: terms(), wish: terms(), proposal: null, devices: [], notes: [],
  message: 'Wir holen selbst ab.', answer: '', project_id: null, project_name: '', quote_id: null, revision: 1, pending: '', undelivered: false, connected: true, brought_back_at: null,
  events: [{ actor_name: 'Dispo Süd', text: 'Angefragt', note: 'Wir holen selbst ab.', created_at: '2027-04-01T08:00:00Z' }], ...over,
})
export const device = (over: Row = {}): Row => ({ id: borrowed, name: 'LED-Spot 1', unit: 'Stück', quantity: 1, barcode: 'LED-01', rfid_tag: '', serial_number: 'S-100', out: 0, back: 0, damaged: 0, ...over })
export const entryOf = (row: Row): Row => {
  const shown = (row.wish ?? row.terms) as { from: string; until: string; lines: { kind: string; quantity: number; name: string; price: number | null }[] }
  return {
    source: 'loan', staff: shown.lines[0]?.kind === 'staff', id: row.id, role: row.role, partner_id: row.partner_id, partner_name: row.partner_name, title: shown.lines.map(item => `${item.quantity} × ${item.name}`).join(', '), status: row.status, from: shown.from, until: shown.until,
    total: shown.lines.reduce<number | null>((sum, item) => sum === null || item.price === null ? null : sum + item.price * item.quantity, 0), project_id: row.project_id, project_name: row.project_name,
    wish_open: !!row.wish, proposal: !!row.proposal, undelivered: row.undelivered, noted: (row.notes as unknown[]).length > 0, brought_back: !!row.brought_back_at,
  }
}
export const loanedEquipment = (over: Row = {}): Row => equipmentRow({
  id: borrowed, name: 'LED-Spot 1', sku: '', barcode: undefined, loan: { id: loanId, partner: 'Lichtverleih Süd', from, until, barcode: 'LED-01', rfid_tag: '', serial_number: 'S-100' }, ...over,
})
const partner = (id: string, partner_name: string): Row => ({ id, partner_name, contact_name: '', email: '', phone: '', address: '', partner_url: '', status: 'active', notes: '', created_at: from, updated_at: from })

export interface LoanSetup {
  role?: string
  loans?: Row[]
  /** Reaktion des Dienstes auf einen Schritt; geänderte Felder der Leihe oder eine Ablehnung. */
  step?: (action: string, body: Row, current: Row) => Row | string
  search?: (body: Row) => Row[]
  shares?: Row[]; enabled?: boolean; customerId?: string | null
  other?: Parameters<typeof serve>[1]
}

/** Beide Seiten einer Leihe, nachgebildet mit den Antworten des Dienstes. */
export async function loanWorld(page: Page, setup: LoanSetup = {}) {
  const state = { loans: setup.loans ?? [], shares: setup.shares ?? [], enabled: setup.enabled ?? false, terms: { discount_bp: 1000, price_on_request: false, customer_id: setup.customerId === undefined ? customer : setup.customerId } as Row, writes: [] as Write[] }
  await page.clock.setFixedTime(new Date('2027-04-01T10:00:00Z'))
  state.writes = await serve(page, (request, reply) => {
    const { method, path, query, body } = request
    const handled = setup.other?.(request, reply)
    if (handled) return handled
    if (path === '/api/v1/config/modules.enabled') return reply.ok(['federation', 'warehouse', 'projects', 'equipment', 'shortages', 'finance', 'team'])
    if (path === '/api/v1/projects') return reply.page([projectRow({ start_at: from, end_at: until })])
    if (path === `/api/v1/projects/${project}`) return reply.ok(projectRow({ start_at: from, end_at: until }))
    if (path === '/api/v1/customers') return reply.page([{ id: customer, name: 'Lichtverleih Süd GmbH', company_name: 'Lichtverleih Süd GmbH', type: 'customer' }])
    if (path === `/api/v1/customers/${customer}`) return reply.ok({ id: customer, name: 'Lichtverleih Süd GmbH', company_name: 'Lichtverleih Süd GmbH', type: 'customer' })
    if (path === '/api/v1/federation-partners') return reply.page([partner(south, 'Lichtverleih Süd'), partner(north, 'Tonverleih Nord')])
    if (path === '/api/v1/federation-connections') return reply.page([south, north].map(id => ({ id, state: 'connected', since: from, check_code: '1234', peer_name: 'x', peer_address: '', disconnected_by: '', last_seen_at: from, waiting: 0, last_error: '' })))
    if (path === '/api/v1/federation-lending') { if (method === 'PUT') state.enabled = body!.enabled as boolean; return reply.ok({ enabled: state.enabled }) }
    if (path === '/api/v1/federation-lending/shares') {
      if (method === 'GET') return reply.ok(state.shares)
      const share = { id: crypto.randomUUID(), ...body }
      state.shares.push(share)
      return reply.ok(share)
    }
    if (path.startsWith('/api/v1/federation-lending/shares/')) { state.shares = state.shares.filter(share => !path.endsWith(String(share.id))); return reply.ok(null) }
    if (path.endsWith('/terms')) { if (method === 'PUT') Object.assign(state.terms, body); return reply.ok(state.terms) }
    if (path.endsWith('/preview')) return reply.ok({ items: [{ ...line(), quantity: body!.quantity, available: 1, contents: [], price: 4050 }], total: 1 })
    if (path === '/api/v1/federation-loans/search') return reply.ok(setup.search?.(body!) ?? [])
    if (path === '/api/v1/federation-loans' && method === 'GET') return reply.page(matching(state.loans.map(entryOf), query))
    if (path === '/api/v1/federation-loans') {
      const created = loan({ ...body, role: 'borrower', partner_name: body!.partner_id === north ? 'Tonverleih Nord' : 'Lichtverleih Süd', wish: body!.terms, message: body!.note, project_name: 'Stadtfest', pending: 'request' })
      state.loans.push(created)
      return reply.ok(created, 201)
    }
    const [, id, action] = /^\/api\/v1\/federation-loans\/([^/]+)(?:\/(\w+))?$/.exec(path) ?? [], current = state.loans.find(entry => entry.id === id)
    if (!current) return undefined
    if (!action) return reply.ok(current)
    if (action === 'check') return reply.ok((terms().lines as Row[]).map(item => ({ ...item, available: 3, contents: [] })))
    if (action === 'quote') return reply.ok({ ...body, lines: (body!.lines as Row[]).map(item => ({ ...item, name: '', price: 5000, seen: null })) })
    const change = setup.step?.(action, body!, current) ?? {}
    if (typeof change === 'string') return reply.fail(409, change)
    Object.assign(current, change, { revision: Number(current.revision) + 1 })
    return reply.ok(current)
  }, setup.role)
  return state
}
