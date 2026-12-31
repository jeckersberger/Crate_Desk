import { ids, type Row } from './finance.fixture'
import { tenantId, type Reply } from './platform.fixture'

const now = '2026-03-10T09:00:00.123456Z'
export const depositId = 'd0d0d0d0-d0d0-4d0d-8d0d-d0d0d0d0d0d0'
export const deposit = (values: Row = {}): Row => settle({
  id: depositId, tenant_id: tenantId, project_id: ids.project, project_name: 'Stadtfest', customer_id: ids.customer, customer_name: 'Muster GmbH', language: 'de', amount: 50_000, note: '', created_at: now, movements: [], ...values,
})

/** Summen und Stand wie im Dienst (domain/deposit.go). */
function settle(row: Row): Row {
  const sum = (kind: string) => (row.movements as Row[]).filter(entry => entry.kind === kind).reduce((total, entry) => total + Number(entry.amount), 0)
  const received = sum('received'), returned = sum('returned'), retained = sum('retained'), offset = sum('offset'), held = received - returned - retained - offset
  return Object.assign(row, { received, returned, retained, offset, held, status: received === 0 ? 'open' : held <= 0 ? 'settled' : received < Number(row.amount) ? 'partial' : 'held' })
}
let next = 0
export const movement = (values: Row = {}): Row => ({ id: `00000000-0000-4000-8000-${String(++next).padStart(12, '0')}`, deposit_id: depositId, kind: 'received', amount: 50_000, date: '2026-03-01', method: 'bank_transfer', reason: '', invoice_number: '', reversed: false, created_at: now, ...values })

/** Kleiner Nachbau der Kautionen; undefined, wenn der Aufruf nicht dazugehört. */
export function depositReply(deposits: Row[], invoices: Row[], method: string, at: string, url: URL, body: Row): Reply | undefined {
  const path = /^\/invoices\/deposits(?:\/(.+))?$/.exec(at)
  if (!path) return undefined
  if (path[1] === 'summary') {
    const held = deposits.filter(row => Number(row.held) > 0), expected = deposits.filter(row => row.status === 'open' || row.status === 'partial')
    return { data: { held: held.reduce((sum, row) => sum + Number(row.held), 0), held_count: held.length, expected: expected.reduce((sum, row) => sum + Number(row.amount) - Number(row.received), 0), expected_count: expected.length } }
  }
  if (path[1] === 'retained') return { data: deposits.flatMap(row => (row.movements as Row[]).filter(entry => entry.kind === 'retained' && String(entry.date).startsWith(url.searchParams.get('from')!.slice(0, 4))).map(entry => ({ date: entry.date, amount: entry.amount, customer_name: row.customer_name, project_name: row.project_name, reason: entry.reason }))) }
  if (!path[1]) {
    if (method === 'POST') { deposits.push(deposit(body)); return { data: deposits.at(-1), status: 201 } }
    const state = url.searchParams.get('state'), q = (url.searchParams.get('q') ?? '').toLowerCase(), project = url.searchParams.get('project_id')
    const rows = deposits.filter(row => (!project || row.project_id === project) && (!state || (state === 'active' ? row.status !== 'settled' : row.status === state)) && `${row.project_name} ${row.customer_name}`.toLowerCase().includes(q))
    return { data: rows, meta: { page: 1, per_page: Number(url.searchParams.get('per_page')), ...(rows.length ? { total: rows.length } : {}) } as Reply['meta'] }
  }
  const [key, , entry, action] = path[1].split('/'), row = deposits.find(value => value.id === key)
  if (!row) return { status: 404, error: { code: 'NOT_FOUND', message: 'Kaution nicht gefunden' } }
  const movements = row.movements as Row[]
  if (method === 'DELETE') { deposits.splice(deposits.indexOf(row), 1); return { data: {} } }
  if (method === 'PUT') return { data: settle(Object.assign(row, body)) }
  if (action === 'reverse') {
    const source = movements.find(value => value.id === entry)!
    source.reversed = true
    movements.push(movement({ ...source, id: movement().id, amount: -Number(source.amount), reason: body.reason, reversed: false, reverses_movement_id: source.id }))
  } else movements.push(movement({ method: '', ...body, invoice_number: invoices.find(value => value.id === body.invoice_id)?.invoice_number ?? '' }))
  return { data: settle(row), status: 201 }
}
