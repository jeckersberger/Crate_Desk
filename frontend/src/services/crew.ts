import type {
  Absence, AbsenceInput, AbsenceType, AssignmentInput, AssignmentStatus, CrewAssignment, CrewMember, CrewMemberInput, FreeMember, Qualification, QualificationInput,
} from '../types/crew'
import { api } from './api'
import { decimalToInteger } from './equipmentWire'
import { wireReader, wireRequest } from './moduleWire'

const CREW = '/api/v1/crew'
const BLOCKS = `${CREW}/availability/blocks`
const memberPath = (id: string, suffix = '') => `${CREW}/${encodeURIComponent(id)}${suffix}`

export const CREW_ROLES: Record<string, string> = {
  technician: 'Techniker', rigger: 'Rigger', stagehand: 'Stagehand', driver: 'Fahrer', sound_engineer: 'Tontechniker', lighting_tech: 'Lichttechniker',
  projectmanager: 'Projektleiter', supervisor: 'Supervisor', assistant: 'Assistent', intern: 'Praktikant', freelancer: 'Freelancer',
}
// Schreibweisen aus älteren Datensätzen.
const OLD_ROLES: Record<string, string> = { sound_tech: 'Tontechniker', light_tech: 'Lichttechniker' }
export const roleLabel = (role: string) => CREW_ROLES[role] ?? OLD_ROLES[role] ?? role

/** Vorschläge für die Tätigkeit in einem Einsatz. */
export const POSITIONS = [
  'Tontechniker', 'Lichttechniker', 'Videotechniker', 'Rigger', 'Stagehand', 'Projektleiter', 'FOH-Techniker', 'Monitor-Techniker', 'Bühnentechniker', 'Fahrer', 'Sonstige',
]

export const ASSIGNMENT_STATUS: Record<AssignmentStatus, string> = {
  planned: 'Geplant', confirmed: 'Bestätigt', active: 'Läuft', completed: 'Abgeschlossen', cancelled: 'Abgesagt',
}
/** Erlaubte Wechsel der Disposition wie im Dienst; verbindlich prüft der Dienst. */
export const ASSIGNMENT_CHANGES: Record<AssignmentStatus, AssignmentStatus[]> = {
  planned: ['confirmed', 'cancelled'], confirmed: ['active', 'completed', 'cancelled'], active: ['completed', 'cancelled'], completed: [], cancelled: ['planned'],
}

export const ABSENCE_TYPES: Record<AbsenceType, string> = {
  vacation: 'Urlaub', sick: 'Krank', training: 'Schulung', blocked: 'Nicht verfügbar', other: 'Sonstiges',
}

const optionalText = (value: unknown) => typeof value === 'string' ? value : ''

function parseMember(raw: unknown): CrewMember {
  const r = wireReader(raw, 'Crew-Mitglied'), row = raw as Record<string, unknown>
  const first_name = r.text('first_name'), last_name = r.text('last_name')
  return {
    id: r.id('id'), first_name, last_name, name: `${first_name} ${last_name}`.trim(), role: r.text('role'), is_active: r.flag('is_active'),
    email: optionalText(row.email), phone: optionalText(row.phone), notes: optionalText(row.notes),
    skills: r.list('skills', optionalText).filter(Boolean), hourly_rate_cents: r.number('hourly_rate'),
    user_id: r.optional('user_id', r.id), created_at: r.time('created_at'),
  }
}

function hours(value: unknown): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) throw new Error('Einsatz: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
  return value
}

function parseAssignment(raw: unknown): CrewAssignment {
  const r = wireReader(raw, 'Einsatz'), row = raw as Record<string, unknown>
  return {
    id: r.id('id'), crew_member_id: r.id('crew_member_id'), project_id: r.id('project_id'), role: optionalText(row.role),
    start_date: r.optional('start_date', r.day) ?? '', end_date: r.optional('end_date', r.day) ?? '',
    starts_at: r.optional('starts_at', r.time), ends_at: r.optional('ends_at', r.time), place: optionalText(row.place), hours_planned: hours(row.hours_planned),
    status: r.oneOf('status', ASSIGNMENT_STATUS), notes: optionalText(row.notes),
    responded_at: r.optional('responded_at', r.time), response_message: optionalText(row.response_message),
  }
}

function parseFree(raw: unknown): FreeMember {
  const r = wireReader(raw, 'Crew-Mitglied')
  return { id: r.id('id'), name: r.text('name'), role: r.text('role'), skills: r.list('skills', optionalText).filter(Boolean), busy: r.oneOf('busy', { '': '', assigned: '', absent: '' }) }
}

function parseQualification(raw: unknown): Qualification {
  const r = wireReader(raw, 'Qualifikation'), row = raw as Record<string, unknown>
  return {
    id: r.id('id'), name: r.text('name'), issued_at: r.optional('issued_at', r.day) ?? '', expires_at: r.optional('expires_at', r.day) ?? '',
    certificate_number: optionalText(row.certificate_number), notes: optionalText(row.notes),
  }
}

function parseAbsence(raw: unknown): Absence {
  const r = wireReader(raw, 'Abwesenheit'), row = raw as Record<string, unknown>
  return {
    id: r.id('id'), crew_member_id: r.id('crew_member_id'), block_type: r.oneOf('block_type', ABSENCE_TYPES),
    start_date: r.day('start_date'), end_date: r.day('end_date'), notes: optionalText(row.notes),
  }
}

/** Der Dienst liefert alle Einträge in einer Antwort. */
const list = <T>(what: string, parse: (raw: unknown) => T) => (raw: unknown): T[] => {
  if (!Array.isArray(raw)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
  return raw.map(parse)
}

const memberBody = ({ hourly_rate_cents, ...input }: CrewMemberInput) => ({ ...input, hourly_rate: hourly_rate_cents })

export interface CrewConflicts { assignments: CrewAssignment[]; absences: Absence[] }

export const crewApi = {
  listMembers: async () => (await wireRequest('get', CREW, list('Crew', parseMember))).sort((a, b) => a.name.localeCompare(b.name, 'de')),
  getMember: (id: string) => wireRequest('get', memberPath(id), parseMember),
  createMember: (input: CrewMemberInput) => wireRequest('post', CREW, parseMember, memberBody(input)),
  updateMember: (id: string, input: CrewMemberInput & { is_active: boolean }) => wireRequest('put', memberPath(id), parseMember, memberBody(input)),
  deleteMember: async (id: string) => { await api.delete(memberPath(id)) },

  /** Das Crew-Mitglied des angemeldeten Kontos oder null, wenn keines verknüpft ist. */
  me: () => wireRequest('get', `${CREW}/me`, raw => raw == null ? null : parseMember(raw)),
  myAssignments: () => wireRequest('get', `${CREW}/me/assignments`, list('Einsätze', parseAssignment)),
  answer: (assignmentId: string, status: 'accepted' | 'declined', message: string) =>
    wireRequest('post', `${CREW}/me/assignments/${encodeURIComponent(assignmentId)}/response`, parseAssignment, { status, message }),

  listAssignments: async (params: { project_id?: string; crew_member_id?: string; from?: string; to?: string }) =>
    list('Einsätze', parseAssignment)((await api.get<unknown>('/api/v1/crew-assignments', { params })).data),
  /** Aktive Personen mit dem Hinweis, wer in einem genauen Zeitraum schon vergeben ist. */
  free: async (from: string, until: string, exceptProject?: string | null) =>
    list('Crew', parseFree)((await api.get<unknown>(`${CREW}/free`, { params: { from, until, except_project: exceptProject || undefined } })).data),
  createAssignment: (memberId: string, input: AssignmentInput) => wireRequest('post', memberPath(memberId, '/assignments'), parseAssignment, input),
  setAssignmentStatus: (assignment: CrewAssignment, status: AssignmentStatus) =>
    wireRequest('put', memberPath(assignment.crew_member_id, `/assignments/${encodeURIComponent(assignment.id)}/status`), parseAssignment, { status }),

  listQualifications: (memberId: string) => wireRequest('get', memberPath(memberId, '/qualifications'), list('Qualifikationen', parseQualification)),
  createQualification: (memberId: string, input: QualificationInput) => wireRequest('post', memberPath(memberId, '/qualifications'), parseQualification, input),
  deleteQualification: async (memberId: string, id: string) => { await api.delete(memberPath(memberId, `/qualifications/${encodeURIComponent(id)}`)) },

  listAbsences: async (params: { start: string; end: string; crew_member_id?: string }) =>
    list('Abwesenheiten', parseAbsence)((await api.get<unknown>(BLOCKS, { params })).data),
  createAbsence: (input: AbsenceInput) => wireRequest('post', BLOCKS, parseAbsence, input),
  deleteAbsence: async (id: string) => { await api.delete(`${BLOCKS}/${encodeURIComponent(id)}`) },

  /** Andere Einsätze und Abwesenheiten der Person, die sich mit dem Einsatz überschneiden. */
  conflicts: async (assignment: CrewAssignment): Promise<CrewConflicts> => {
    const { start_date: from, crew_member_id } = assignment
    if (!from) return { assignments: [], absences: [] }
    const to = assignment.end_date || from
    const [assignments, absences] = await Promise.all([
      crewApi.listAssignments({ crew_member_id, from, to }), crewApi.listAbsences({ crew_member_id, start: from, end: to }),
    ])
    // Sind beide auf die Minute geplant, zählt die Uhrzeit und nicht der Tag.
    const apart = (other: CrewAssignment) => !!assignment.starts_at && !!assignment.ends_at && !!other.starts_at && !!other.ends_at
      && (Date.parse(other.ends_at) <= Date.parse(assignment.starts_at) || Date.parse(other.starts_at) >= Date.parse(assignment.ends_at))
    return { absences, assignments: assignments.filter(other => other.id !== assignment.id && other.status !== 'cancelled' && !apart(other)) }
  },
}

export const covers = (range: { start_date: string; end_date: string }, day: string) =>
  !!range.start_date && range.start_date <= day && (range.end_date || range.start_date) >= day

export type DayStatus = 'inactive' | 'absent' | 'busy' | 'planned' | 'available'
export interface DayState { status: DayStatus; label: string }

/** Verfügbarkeit einer Person an einem Tag aus Abwesenheiten und Einsätzen. */
export function dayState(member: CrewMember, day: string, absences: Absence[], assignments: CrewAssignment[]): DayState {
  if (!member.is_active) return { status: 'inactive', label: 'Stillgelegt' }
  const absence = absences.find(entry => entry.crew_member_id === member.id && covers(entry, day))
  if (absence) return { status: 'absent', label: ABSENCE_TYPES[absence.block_type] }
  const booked = assignments.filter(entry => entry.crew_member_id === member.id && entry.status !== 'cancelled' && covers(entry, day))
  if (booked.some(entry => entry.status !== 'planned')) return { status: 'busy', label: 'Im Einsatz' }
  return booked.length ? { status: 'planned', label: 'Eingeplant' } : { status: 'available', label: 'Verfügbar' }
}

/** Euro-Eingabe mit Komma oder Punkt; leer bedeutet "nicht erfasst". */
export const rateToCents = (value: string) => value.trim() ? decimalToInteger(value.trim().replace(',', '.'), 2, 'Stundensatz') : 0
export const centsToRate = (cents: number) => cents ? (cents / 100).toFixed(2).replace('.', ',') : ''
const euro = new Intl.NumberFormat('de-DE', { style: 'currency', currency: 'EUR' })
export const formatCents = (cents: number) => euro.format(cents / 100)

