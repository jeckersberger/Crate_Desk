import { readFileSync } from 'node:fs'
import type { Page, Request } from '@playwright/test'
import { mockApi, signIn, tenantId, userId, type Reply, type Role } from './platform.fixture'

export type Row = Record<string, unknown>
export interface Write { call: string; body: Row | null }
export const kim = '22222222-2222-4222-8222-222222222222', alex = '33333333-3333-4333-8333-333333333333'
export const stadtfest = '11111111-1111-4111-8111-111111111111', gala = '11111111-1111-4111-8111-222222222222'
export const bookingToken = 'A'.repeat(43)
export const now = '2026-09-28T12:00:00Z'

/** Erlaubte JSON-Felder aus den Eingabestrukturen des Dienstes, eingebettete Strukturen eingeschlossen. */
function goFields(file: string, struct: string): string[] {
  const source = readFileSync(new URL(`../../services/crew/internal/application/${file}`, import.meta.url), 'utf8').replace(/\r\n/g, '\n')
  const body = new RegExp(`type ${struct} struct \\{([\\s\\S]*?)\\n\\}`).exec(source)?.[1]
  if (!body) throw new Error(`${struct} fehlt in ${file}`)
  const embedded = [...body.matchAll(/^\t([A-Z]\w+)$/gm)].flatMap(match => goFields(file, match[1]))
  return [...embedded, ...[...body.matchAll(/json:"([a-z0-9_]+)/g)].map(match => match[1])]
}
const times = 'time_tracking_service.go'
const allowed: [RegExp, string[]][] = [
  [/^POST .*\/check-in$/, goFields(times, 'CheckInRequest')],
  [/^POST .*\/break-(start|end)$/, goFields(times, 'BreakRequest')],
  [/^POST .*\/check-out$/, goFields(times, 'CheckOutRequest')],
  [/^POST .*\/time-tracking\/entries$/, goFields(times, 'CreateTimeEntryRequest')],
  [/^PUT .*\/time-tracking\/entries\/[^/]+$/, goFields(times, 'CorrectTimeEntryRequest')],
  [/^POST .*\/time-tracking\/entries\/[^/]+\/cancel$/, goFields(times, 'CancelTimeEntryRequest')],
  [/^POST .*\/me\/assignments\/[^/]+\/response$/, goFields('assignment_service.go', 'AnswerAssignmentRequest')],
  [/^POST .*\/crew\/[^/]+\/assignments$/, goFields('assignment_service.go', 'CreateAssignmentRequest')],
  [/^PUT .*\/assignments\/[^/]+\/status$/, ['status']],
  [/^POST .*\/availability\/blocks$/, ['crew_member_id', ...goFields('availability_block_service.go', 'CreateAvailabilityBlockRequest')]],
  [/^POST .*\/qualifications$/, goFields('qualification_service.go', 'CreateQualificationRequest')],
  [/^POST \/api\/v1\/crew$/, goFields('crew_service.go', 'CreateCrewMemberRequest')],
  [/^PUT \/api\/v1\/crew\/[^/]+$/, goFields('crew_service.go', 'UpdateCrewMemberRequest')],
  [/^POST \/api\/v1\/crew-booking-requests$/, goFields('booking_request_service.go', 'CreateBookingRequest')],
]

export const memberRow = (id: string, first: string, extra: Row = {}): Row => ({
  id, tenant_id: tenantId, first_name: first, last_name: 'Test', email: `${first.toLowerCase()}@example.invalid`, role: 'technician', skills: ['Rigging'],
  hourly_rate: 3550, is_active: true, user_id: null, created_at: now, updated_at: now, ...extra,
})
export const assignmentRow = (id: string, member: string, extra: Row = {}): Row => ({
  id, tenant_id: tenantId, crew_member_id: member, project_id: stadtfest, role: 'Tontechniker', start_date: '2099-10-10', end_date: '2099-10-11',
  hours_planned: 8.5, hours_actual: 0, status: 'planned', created_at: now, ...extra,
})
export const entryRow = (id: string, member: string, extra: Row = {}): Row => ({
  id, tenant_id: tenantId, crew_member_id: member, crew_member_name: member === kim ? 'Kim Test' : 'Alex Test', project_id: stadtfest, activity: 'Aufbau',
  check_in_time: '2026-09-28T06:00:12Z', check_out_time: '2026-09-28T14:30:12Z', duration_minutes: 480, break_minutes: 30, break_seconds: 1800, notes: '',
  status: 'completed', created_at: now, updated_at: now, ...extra,
})
const projectRow = (id: string, name: string): Row => ({
  id, tenant_id: tenantId, name, status: 'confirmed', start_date: '2099-10-10', end_date: '2099-10-11', venue_name: 'Marktplatz', created_at: now, updated_at: now,
})
export const overlapsDays = (row: Row, from: string, to: string) => String(row.start_date) <= to && String(row.end_date) >= from

export interface State {
  me: string | null; members: Row[]; assignments: Row[]; entries: Row[]; events: Row[]; absences: Row[]; qualifications: Row[]; bookings: Row[]
  writes: Write[]; mails: Row[]; reads: string[]; reject: Partial<Record<string, Reply>>
}

const conflict = (message: string): Reply => ({ status: 409, error: { code: 'CONFLICT', message } })

/** Antwortet wie der Crew-Dienst auf einem Bestand im Speicher und lehnt unbekannte Felder ab. */
export async function crewFixture(page: Page, role: Role, initial: Partial<State> = {}): Promise<State> {
  const state: State = {
    me: null, members: [memberRow(kim, 'Kim', { user_id: userId }), memberRow(alex, 'Alex')], assignments: [], entries: [], events: [], absences: [], qualifications: [], bookings: [],
    writes: [], mails: [], reads: [], reject: {}, ...initial,
  }
  let ids = 0
  const nextId = () => `99999999-9999-4999-8999-${String(++ids).padStart(12, '0')}`
  const manager = role === 'admin' || role === 'manager'
  await signIn(page, role)
  await mockApi(page, (request, url) => answer(request, url))

  function log(entry: Row, action: string, old: Row | null, reason = '') {
    const values = (row: Row) => ({ assignment_id: null, project_id: null, check_out_time: null, ...row })
    state.events.unshift({ id: ++ids, entry: entry.id, action, reason, old: old && values(old), new: values({ ...entry }), actor_id: userId, actor_email: 'plattform@example.invalid', created_at: now })
  }
  function timeWrite(action: string, id: string | undefined, body: Row): Reply {
    const running = state.entries.find(row => row.crew_member_id === body.crew_member_id && row.status === 'active')
    if (action === 'check-in') {
      if (running) return conflict('Für diese Person läuft bereits eine Zeiterfassung.')
      const assignment = state.assignments.find(row => row.id === body.assignment_id)
      const entry = entryRow(nextId(), String(body.crew_member_id), {
        assignment_id: body.assignment_id, project_id: assignment?.project_id ?? body.project_id, activity: body.activity, check_in_time: new Date().toISOString(),
        check_out_time: undefined, duration_minutes: undefined, break_minutes: 0, break_seconds: 0, status: 'active',
      })
      state.entries.unshift(entry)
      log(entry, 'started', null)
      return { status: 201, data: entry }
    }
    if (action === 'entries' && !id) {
      const minutes = (Date.parse(String(body.check_out_time)) - Date.parse(String(body.check_in_time))) / 60_000 - Number(body.break_minutes)
      const entry = entryRow(nextId(), String(body.crew_member_id), { ...body, duration_minutes: minutes, break_seconds: Number(body.break_minutes) * 60 })
      state.entries.unshift(entry)
      log(entry, 'added', null)
      return { status: 201, data: entry }
    }
    const entry = id ? state.entries.find(row => row.id === id) : running
    if (!entry) return conflict('Für diese Person läuft keine Zeiterfassung.')
    const old = { ...entry }
    if (action === 'break-start') entry.break_started_at = new Date().toISOString()
    else if (action === 'break-end') entry.break_started_at = undefined
    else if (action === 'check-out') Object.assign(entry, { status: 'completed', check_out_time: body.check_out_time ?? new Date().toISOString(), duration_minutes: 60, break_started_at: undefined, break_minutes: body.break_minutes ?? entry.break_minutes })
    else if (action === 'cancel') entry.status = 'cancelled'
    else Object.assign(entry, body, { reason: undefined })
    log(entry, { 'break-start': 'break_started', 'break-end': 'break_ended', 'check-out': 'stopped', cancel: 'cancelled', entries: 'corrected' }[action]!, old, String(body.reason ?? ''))
    return { data: entry }
  }
  function summary(rows: Row[]) {
    const done = rows.filter(row => row.status === 'completed'), sum = (list: Row[], key: string) => list.reduce((total, row) => total + Number(row[key]), 0)
    const group = (key: (row: Row) => string, id: boolean, name: (row: Row) => string) => [...new Set(done.map(key))].map(value => {
      const list = done.filter(row => key(row) === value)
      return { id: id && value !== '' ? value : null, name: name(list[0]), minutes: sum(list, 'duration_minutes'), entries: list.length }
    })
    return {
      minutes: sum(done, 'duration_minutes'), break_minutes: sum(done, 'break_minutes'), entries: done.length, running: rows.filter(row => row.status === 'active').length,
      by_member: group(row => String(row.crew_member_id), true, row => String(row.crew_member_name)), by_project: group(row => String(row.project_id ?? ''), true, () => ''),
      by_activity: group(row => String(row.activity), false, row => String(row.activity)), by_day: group(row => String(row.check_in_time).slice(0, 10), false, row => String(row.check_in_time).slice(0, 10)),
    }
  }
  function read(path: string, query: URLSearchParams): Reply | undefined {
    const own = state.members.find(row => row.user_id === userId) ?? null
    const visible = (row: Row) => manager ? row : { ...row, hourly_rate: 0 }
    if (path === '/api/v1/projects') return { data: [projectRow(stadtfest, 'Stadtfest'), projectRow(gala, 'Gala')], meta: { page: Number(query.get('page')), per_page: Number(query.get('per_page')), total: 2 } }
    if (path === `/api/v1/projects/${stadtfest}`) return { data: projectRow(stadtfest, 'Stadtfest') }
    if (path === `/api/v1/projects/${gala}`) return { data: projectRow(gala, 'Gala') }
    if (path === '/api/v1/crew') return { data: state.members.map(visible), meta: { page: 1, per_page: state.members.length, total: state.members.length } }
    if (path === '/api/v1/crew/me') return { data: own && visible(own) }
    if (path === '/api/v1/crew/me/assignments') return { data: state.assignments.filter(row => row.crew_member_id === own?.id) }
    if (path === '/api/v1/crew-assignments') {
      const from = query.get('from'), to = query.get('to')
      return { data: state.assignments.filter(row => (!query.get('project_id') || row.project_id === query.get('project_id')) && (!query.get('crew_member_id') || row.crew_member_id === query.get('crew_member_id')) && (!from || overlapsDays(row, from, to!))) }
    }
    if (path === '/api/v1/crew/availability/blocks') {
      const rows = state.absences.filter(row => overlapsDays(row, query.get('start')!, query.get('end')!) && (!query.get('crew_member_id') || row.crew_member_id === query.get('crew_member_id')))
      return { data: manager ? rows : rows.map(row => ({ ...row, block_type: 'blocked', notes: undefined })) }
    }
    if (path === '/api/v1/crew-booking-requests') return { data: state.bookings }
    const parts = path.split('/').slice(5)
    if (path.startsWith('/api/v1/crew/time-tracking/')) {
      const member = parts[0] === 'active' ? parts[1] : query.get('member_id')
      if (!manager && member && member !== own?.id) return { status: 403, error: { code: 'FORBIDDEN', message: 'Nur die eigene Arbeitszeit ist für dieses Benutzerkonto sichtbar.' } }
      const rows = state.entries.filter(row => (!member || row.crew_member_id === member) && (!query.get('project_id') || row.project_id === query.get('project_id')))
      if (parts[0] === 'active') return { data: rows.find(row => row.status === 'active') ?? null }
      if (parts[2] === 'events') return { data: state.events.filter(row => row.entry === parts[1]) }
      if (parts[0] === 'entries') return { data: rows }
      if (parts[0] === 'summary') return { data: summary(rows) }
    }
    const [, , , , memberId, section] = path.split('/')
    if (section === 'qualifications') return { data: state.qualifications }
    const member = state.members.find(row => row.id === memberId)
    if (member && !section) return { data: visible(member) }
  }
  function write(method: string, path: string, body: Row): Reply | undefined {
    const parts = path.split('/')
    const timeAction = /\/time-tracking\/(?:entries\/([^/]+)\/)?(check-in|check-out|break-start|break-end|entries|cancel)(?:\/([^/]+))?$/.exec(path)
    if (timeAction) return timeWrite(timeAction[2], timeAction[1] ?? timeAction[3], body)
    const status = /\/assignments\/([^/]+)\/(status|response)$/.exec(path)
    if (status) {
      const row = state.assignments.find(entry => entry.id === status[1])!
      if (status[2] === 'status') row.status = body.status
      else Object.assign(row, { status: body.status === 'accepted' ? 'confirmed' : 'cancelled', responded_at: now, response_message: body.message || undefined })
      return { data: row }
    }
    if (path === '/api/v1/crew-booking-requests') {
      const assignment = state.assignments.find(row => row.id === body.assignment_id)!, member = state.members.find(row => row.id === assignment.crew_member_id)!
      const booking = {
        ...body, id: nextId(), crew_member_id: member.id, project_id: assignment.project_id, crew_member_name: `${member.first_name} ${member.last_name}`, crew_member_email: member.email,
        start_date: assignment.start_date, end_date: assignment.end_date, role: assignment.role, status: 'pending', created_at: now, expires_at: '2099-10-28T12:00:00Z',
      }
      state.bookings.push(booking)
      return { status: 201, data: { ...booking, response_token: bookingToken } }
    }
    const lists: [RegExp, Row[], Row][] = [
      [/\/availability\/blocks$/, state.absences, {}], [/\/qualifications$/, state.qualifications, {}],
      [/\/assignments$/, state.assignments, { crew_member_id: parts[4], status: 'planned' }], [/^\/api\/v1\/crew$/, state.members, { is_active: true, user_id: null, updated_at: now }],
    ]
    if (method === 'POST' && /\/assignments$/.test(path) && body.start_date && !body.allow_overlap
      && state.assignments.some(row => row.crew_member_id === parts[4] && row.status !== 'cancelled' && overlapsDays(row, String(body.start_date), String(body.end_date)))) {
      return { status: 409, error: { code: 'MEMBER_BUSY_DAY', message: 'Diese Person ist an diesen Tagen schon eingeteilt oder abwesend.' } }
    }
    const target = lists.find(([pattern]) => pattern.test(path))
    if (method === 'POST' && target) {
      const row = { ...body, ...target[2], id: nextId(), created_at: now }
      target[1].push(row)
      return { status: 201, data: row }
    }
    if (method === 'DELETE') {
      for (const list of [state.absences, state.qualifications, state.members]) {
        const index = list.findIndex(row => row.id === parts.at(-1))
        if (index >= 0) { list.splice(index, 1); return { data: { deleted: true } } }
      }
    }
    if (method === 'PUT' && parts.length === 5) return { data: Object.assign(state.members.find(row => row.id === parts[4])!, body) }
  }
  function answer(request: Request, url: URL): Reply | undefined {
    const method = request.method(), call = `${method} ${url.pathname}`
    if (method === 'GET') { state.reads.push(url.pathname + url.search); return state.reject[call] ?? read(url.pathname, url.searchParams) }
    if (call === 'POST /api/v1/email/send') {
      if (!state.reject[call]) state.mails.push(request.postDataJSON() as Row)
      return state.reject[call] ?? { data: { status: 'accepted' } }
    }
    if (!url.pathname.startsWith('/api/v1/crew')) return undefined
    const body = method === 'DELETE' ? null : request.postDataJSON() as Row
    state.writes.push({ call, body })
    const fields = allowed.find(([pattern]) => pattern.test(call))?.[1]
    const unknown = Object.keys(body ?? {}).filter(key => !fields?.includes(key))
    if (unknown.length) return { status: 400, error: { code: 'BAD_REQUEST', message: `Unbekannte Felder: ${unknown.join(', ')}` } }
    return state.reject[call] ?? write(method, url.pathname, body ?? {})
  }
  return state
}
