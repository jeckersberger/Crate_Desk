import { api } from './api'
import { wireList, wirePage, wireReader, wireRequest } from './moduleWire'
import {
  loanStatusLabels, refKinds, shareKinds,
  type Loan, type LoanDevice, type LoanEntry, type LoanEvent, type LoanLine, type LoanRef, type LoanRole, type LoanTerms, type OfferedItem, type Placed, type OfferPage, type OfferQuery,
  type PartnerOffer, type PartnerTerms, type Share, type ShareInput,
} from '../types/loan'

const LOANS = '/api/v1/federation-loans'
const LENDING = '/api/v1/federation-lending'
const what = 'Leihe'
const roles = { lender: '', borrower: '' }

function parseLine(raw: unknown): LoanLine {
  const r = wireReader(raw, what)
  return { kind: r.oneOf('kind', refKinds), id: r.id('id'), name: r.text('name'), unit: r.text('unit'), quantity: r.number('quantity'), pieces: r.number('pieces'), price: r.optional('price', r.number), seen: r.optional('seen', r.number) }
}
function parseTerms(raw: unknown): LoanTerms {
  const r = wireReader(raw, what)
  return { from: r.time('from'), until: r.time('until'), lines: r.list('lines', parseLine), place: r.optional('place', r.text) ?? undefined }
}
function parsePlaced(raw: unknown): Placed {
  const r = wireReader(raw, what)
  return { line_id: r.id('line_id'), member_id: r.id('member_id'), assignment_id: r.id('assignment_id') }
}
function parseDevice(raw: unknown): LoanDevice {
  const r = wireReader(raw, what)
  return {
    id: r.id('id'), name: r.text('name'), unit: r.text('unit'), quantity: r.number('quantity'), barcode: r.text('barcode'), rfid_tag: r.text('rfid_tag'), serial_number: r.text('serial_number'),
    out: r.number('out'), back: r.number('back'), damaged: r.number('damaged'),
  }
}
function parseEvent(raw: unknown): LoanEvent {
  const r = wireReader(raw, what)
  return { actor_name: r.text('actor_name'), text: r.text('text'), note: r.text('note'), created_at: r.time('created_at') }
}
function parseLoan(raw: unknown): Loan {
  const r = wireReader(raw, what), value = raw as Record<string, unknown>
  const terms = (key: string) => value[key] == null ? null : parseTerms(value[key])
  return {
    id: r.id('id'), role: r.oneOf<LoanRole>('role', roles), partner_id: r.id('partner_id'), partner_name: r.text('partner_name'), status: r.oneOf('status', loanStatusLabels),
    terms: parseTerms(value.terms), wish: terms('wish'), proposal: terms('proposal'), devices: r.list('devices', parseDevice), crew: r.list('crew', parsePlaced), notes: r.list('notes', String),
    message: r.text('message'), answer: r.text('answer'), project_id: r.optional('project_id', r.id), project_name: r.text('project_name'), quote_id: r.optional('quote_id', r.id),
    revision: r.number('revision'), pending: r.text('pending'), undelivered: r.flag('undelivered'), connected: r.flag('connected'), brought_back_at: r.optional('brought_back_at', r.time), events: r.list('events', parseEvent),
  }
}
function parseEntry(raw: unknown): LoanEntry {
  const r = wireReader(raw, 'Zumietungen')
  return {
    source: r.oneOf<LoanEntry['source']>('source', { loan: '', manual: '' }), staff: r.optional('staff', r.flag) ?? false, id: r.id('id'), role: r.oneOf<LoanRole>('role', roles), partner_name: r.text('partner_name'), title: r.text('title'), status: r.text('status'),
    from: r.optional('from', r.time), until: r.optional('until', r.time), total: r.optional('total', r.number), project_id: r.optional('project_id', r.id), project_name: r.text('project_name'),
    wish_open: r.flag('wish_open'), proposal: r.flag('proposal'), undelivered: r.flag('undelivered'), noted: r.flag('noted'), brought_back: r.flag('brought_back'),
  }
}
function parseItem(raw: unknown): OfferedItem {
  const r = wireReader(raw, 'Angebot des Partners')
  return {
    kind: r.oneOf('kind', refKinds), id: r.id('id'), name: r.text('name'), unit: r.text('unit'), quantity: r.number('quantity'), available: r.number('available'), pieces: r.number('pieces'), price: r.optional('price', r.number),
    contents: r.list('contents', item => { const c = wireReader(item, 'Angebot des Partners'); return { name: c.text('name'), quantity: c.number('quantity') } }),
  }
}
function parseOffer(raw: unknown): OfferPage {
  const r = wireReader(raw, 'Angebot des Partners')
  return { items: r.list('items', parseItem), total: r.number('total') }
}
function parsePartnerOffer(raw: unknown): PartnerOffer {
  const r = wireReader(raw, 'Angebot des Partners')
  return { ...parseOffer(raw), partner_id: r.id('partner_id'), partner_name: r.text('partner_name'), error: r.text('error') }
}
function parseShare(raw: unknown): Share {
  const r = wireReader(raw, 'Freigaben')
  return {
    id: r.id('id'), partner_id: r.optional('partner_id', r.id), kind: r.oneOf('kind', shareKinds), ref_id: r.id('ref_id'), label: r.text('label'), excluded: r.flag('excluded'), day_price: r.optional('day_price', r.number),
  }
}
function parsePartnerTerms(raw: unknown): PartnerTerms {
  const r = wireReader(raw, 'Bedingungen')
  return { discount_bp: r.number('discount_bp'), price_on_request: r.flag('price_on_request'), customer_id: r.optional('customer_id', r.id) }
}
const rowsOf = <T>(name: string, parse: (raw: unknown) => T) => (raw: unknown) => wireReader({ rows: raw }, name).list('rows', parse)

const plainLine = ({ kind, id, name, unit, quantity, pieces, price }: LoanLine) => ({ kind, id, name, unit, quantity, pieces, price })
const plainTerms = (terms: LoanTerms) => ({ from: terms.from, until: terms.until, lines: terms.lines.map(plainLine), ...(terms.place ? { place: terms.place } : {}) })

export type LenderAction = 'confirm' | 'propose' | 'decline' | 'cancel' | 'release' | 'crew'
export type BorrowerAction = 'agree' | 'refuse' | 'change' | 'withdraw' | 'end' | 'brought_back'
export interface ActionInput { note?: string; terms?: LoanTerms; customer_id?: string; crew?: Placed[] }
export interface LoanRequest { id: string; partner_id: string; project_id: string; note: string; terms: LoanTerms }

export const loanService = {
  /** Offene Vorgänge vollständig; davon gibt es nie viele. */
  open: (role: LoanRole, projectId?: string) => wireList(`${LOANS}?role=${role}&open=true${projectId ? `&project_id=${projectId}` : ''}`, 'Zumietungen', parseEntry),
  forProject: (projectId: string) => wireList(`${LOANS}?project_id=${projectId}`, 'Zumietungen', parseEntry),
  finished: (role: LoanRole, search: string, page: number) => wirePage(LOANS, 'Zumietungen', parseEntry, { role, open: false, search: search || undefined, page, per_page: FINISHED_PAGE }),
  get: (id: string) => wireRequest('get', `${LOANS}/${id}`, parseLoan),
  create: (request: LoanRequest) => wireRequest('post', LOANS, parseLoan, { ...request, terms: plainTerms(request.terms) }),
  act: (loan: Loan, action: LenderAction | BorrowerAction, input: ActionInput = {}) => wireRequest('post', `${LOANS}/${loan.id}/${action}`, parseLoan, {
    revision: loan.revision, note: input.note?.trim() ?? '', ...(input.terms ? { terms: plainTerms(input.terms) } : {}), ...(input.customer_id ? { customer_id: input.customer_id } : {}),
    ...(input.crew ? { crew: input.crew.map(({ line_id, member_id }) => ({ line_id, member_id })) } : {}),
  }),
  /** Was der Verleiher von einer Anfrage gerade frei hat, in der Reihenfolge der Positionen; null = nicht mehr freigegeben. */
  check: (id: string) => wireRequest('get', `${LOANS}/${id}/check`, rowsOf('Verfügbarkeit', raw => (raw as { name?: unknown }).name === '' ? null : parseItem(raw))),
  quote: (id: string, terms: LoanTerms) => wireRequest('post', `${LOANS}/${id}/quote`, parseTerms, plainTerms(terms)),
  search: (query: OfferQuery, partners: string[] = []) => wireRequest('post', `${LOANS}/search`, rowsOf('Suche', parsePartnerOffer), { ...query, partners }),
}
export const FINISHED_PAGE = 25

const parseSettings = (raw: unknown) => wireReader(raw, 'Freigaben').flag('enabled')
export const lendingService = {
  enabled: () => wireRequest('get', LENDING, parseSettings),
  setEnabled: (enabled: boolean) => wireRequest('put', LENDING, parseSettings, { enabled }),
  shares: () => wireRequest('get', `${LENDING}/shares`, rowsOf('Freigaben', parseShare)),
  saveShare: (share: ShareInput) => wireRequest('put', `${LENDING}/shares`, parseShare, share),
  removeShare: async (id: string) => { await api.delete(`${LENDING}/shares/${id}`) },
  terms: (partnerId: string) => wireRequest('get', `${LENDING}/partners/${partnerId}/terms`, parsePartnerTerms),
  saveTerms: (partnerId: string, terms: PartnerTerms) => wireRequest('put', `${LENDING}/partners/${partnerId}/terms`, parsePartnerTerms, terms),
  preview: (partnerId: string, query: OfferQuery) => wireRequest('post', `${LENDING}/partners/${partnerId}/preview`, parseOffer, query),
}

// Alles unter „federation“, damit eine Änderung jede offene Ansicht erneuert.
export const loanKeys = {
  open: (role: LoanRole) => ['federation', 'loans', role, 'open'] as const,
  project: (id: string) => ['federation', 'loans', 'project', id] as const,
  finished: (role: LoanRole, search: string, page: number) => ['federation', 'loans', role, 'finished', search, page] as const,
  loan: (id: string) => ['federation', 'loan', id] as const,
  check: (id: string, revision: number) => ['federation', 'loan', id, 'check', revision] as const,
  enabled: ['federation', 'lending'] as const,
  shares: ['federation', 'shares'] as const,
  terms: (partnerId: string) => ['federation', 'lending-terms', partnerId] as const,
}

export const linesTotal = (terms: LoanTerms): number | null => terms.lines.reduce<number | null>((sum, line) => sum === null || line.price === null ? null : sum + line.price * line.quantity, 0)
export const isStaff = (terms: LoanTerms) => terms.lines[0]?.kind === 'staff'
export const sameItem = (a: LoanRef) => (b: LoanRef) => a.kind === b.kind && a.id === b.id
export const refKey = (ref: LoanRef) => `${ref.kind}:${ref.id}`
