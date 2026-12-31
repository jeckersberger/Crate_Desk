import { api } from './api'
import { fetchFile, fetchPage, listOf, type Page } from './finance'
import { wireReader, wireRequest } from './moduleWire'
import { DEPOSIT_KIND_LABELS, DEPOSIT_STATUS_LABELS, type Deposit, type DepositFilter, type DepositMovement, type DepositMovementInput, type DepositSummary, type RetainedDeposit } from '../types/deposit'
import { PAYMENT_METHOD_LABELS } from '../types/invoice'

const DEPOSITS = '/api/v1/invoices/deposits'

function parseMovement(raw: unknown): DepositMovement {
  const read = wireReader(raw, 'Kaution')
  return {
    id: read.id('id'), kind: read.oneOf('kind', DEPOSIT_KIND_LABELS), amount: read.number('amount'), date: read.day('date'), method: read.text('method') ? read.oneOf('method', PAYMENT_METHOD_LABELS) : null,
    reason: read.text('reason'), invoice_id: read.optional('invoice_id', read.id), invoice_number: read.text('invoice_number'),
    reverses_movement_id: read.optional('reverses_movement_id', read.id), reversed: read.flag('reversed'),
  }
}

function parseDeposit(raw: unknown): Deposit {
  const read = wireReader(raw, 'Kaution')
  return {
    id: read.id('id'), project_id: read.id('project_id'), project_name: read.text('project_name'), customer_id: read.optional('customer_id', read.id), customer_name: read.text('customer_name'),
    amount: read.number('amount'), note: read.text('note'), received: read.number('received'), returned: read.number('returned'), retained: read.number('retained'), offset: read.number('offset'), held: read.number('held'),
    status: read.oneOf('status', DEPOSIT_STATUS_LABELS), movements: read.optional('movements', key => read.list(key, parseMovement)) ?? [],
  }
}

function parseRetained(raw: unknown): RetainedDeposit {
  const read = wireReader(raw, 'Kaution')
  return { date: read.day('date'), amount: read.number('amount'), customer_name: read.text('customer_name'), project_name: read.text('project_name'), reason: read.text('reason') }
}

export const depositsApi = {
  list: (filter: DepositFilter, page: number, perPage: number): Promise<Page<Deposit>> => fetchPage(DEPOSITS, { ...filter, page, per_page: perPage }, 'Kautionen', parseDeposit),
  /** Je Projekt gibt es höchstens eine Kaution. */
  ofProject: async (projectId: string): Promise<Deposit | null> => (await depositsApi.list({ project_id: projectId }, 1, 1)).items[0] ?? null,
  summary: () => wireRequest('get', `${DEPOSITS}/summary`, (raw): DepositSummary => {
    const read = wireReader(raw, 'Kautionen')
    return { held: read.number('held'), held_count: read.number('held_count'), expected: read.number('expected'), expected_count: read.number('expected_count') }
  }),
  /** Alle Einbehalte eines Jahres, Gegenbuchungen eingeschlossen. */
  retainedInYear: (year: string) => api.get<unknown>(`${DEPOSITS}/retained`, { params: { from: `${year}-01-01`, to: `${year}-12-31` } }).then(response => listOf(parseRetained, 'Kautionen')(response.data)),
  create: (projectId: string, amount: number, note: string) => wireRequest('post', DEPOSITS, parseDeposit, { project_id: projectId, amount, note }),
  update: (id: string, amount: number, note: string) => wireRequest('put', `${DEPOSITS}/${id}`, parseDeposit, { amount, note }),
  remove: async (id: string) => { await api.delete(`${DEPOSITS}/${id}`) },
  move: (id: string, input: DepositMovementInput) => wireRequest('post', `${DEPOSITS}/${id}/movements`, parseDeposit, input),
  reverse: (id: string, movementId: string, reason: string) => wireRequest('post', `${DEPOSITS}/${id}/movements/${movementId}/reverse`, parseDeposit, { reason }),
  receipt: (id: string, movementId: string) => fetchFile(`${DEPOSITS}/${id}/movements/${movementId}/receipt`),
}
