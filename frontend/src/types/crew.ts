export interface CrewMember {
  id: string
  first_name: string
  last_name: string
  name: string
  email: string
  phone: string
  role: string
  skills: string[]
  /** 0, wenn nicht erfasst oder für die angemeldete Rolle nicht sichtbar. */
  hourly_rate_cents: number
  is_active: boolean
  notes: string
  user_id: string | null
  created_at: string
}

export interface CrewMemberInput {
  first_name: string
  last_name: string
  email: string
  phone: string
  role: string
  skills: string[]
  hourly_rate_cents: number
  notes: string
}

export type AssignmentStatus = 'planned' | 'confirmed' | 'active' | 'completed' | 'cancelled'

export interface CrewAssignment {
  id: string
  crew_member_id: string
  project_id: string
  role: string
  /** Kalendertag oder leer, wenn kein Zeitraum eingetragen ist. */
  start_date: string
  end_date: string
  /** Genaue Zeiten, etwa bei Personal für Partner; sonst zählen ganze Tage. */
  starts_at: string | null
  ends_at: string | null
  place: string
  hours_planned: number
  status: AssignmentStatus
  notes: string
  responded_at: string | null
  response_message: string
}

/** Aktive Person und ob sie im gefragten Zeitraum schon vergeben ist. */
export interface FreeMember { id: string; name: string; role: string; skills: string[]; busy: '' | 'assigned' | 'absent' }

export interface AssignmentInput {
  project_id: string
  role: string
  hours_planned: number
  place?: string
  start_date?: string
  end_date?: string
  /** Genauer Zeitraum statt ganzer Tage. */
  starts_at?: string
  ends_at?: string
  /** Trotz eines anderen Einsatzes am selben Tag einteilen. */
  allow_overlap?: boolean
}

export interface Qualification {
  id: string
  name: string
  issued_at: string
  expires_at: string
  certificate_number: string
  notes: string
}

export type QualificationInput = Omit<Qualification, 'id'>

export type AbsenceType = 'vacation' | 'sick' | 'training' | 'blocked' | 'other'

export interface AbsenceInput {
  crew_member_id: string
  block_type: AbsenceType
  start_date: string
  end_date: string
  notes: string
}

export interface Absence extends AbsenceInput {
  id: string
}

export type TimeEntryStatus = 'active' | 'completed' | 'cancelled'

export interface TimeValues {
  assignment_id: string | null
  project_id: string | null
  activity: string
  check_in_time: string
  check_out_time: string | null
  break_minutes: number
  notes: string
  status: TimeEntryStatus
}

export interface TimeEntry extends TimeValues {
  id: string
  crew_member_id: string
  crew_member_name: string
  /** Arbeitszeit ohne Pausen; null, solange der Eintrag läuft. */
  duration_minutes: number | null
  break_seconds: number
  break_started_at: string | null
}

export type TimeAction = 'started' | 'break_started' | 'break_ended' | 'stopped' | 'added' | 'corrected' | 'cancelled'

export interface TimeEntryEvent {
  id: number
  action: TimeAction
  reason: string
  old: TimeValues | null
  new: TimeValues | null
  actor_email: string
  created_at: string
}

export interface TimeTotal {
  id: string | null
  name: string
  minutes: number
  entries: number
}

export interface TimeSummary {
  minutes: number
  break_minutes: number
  entries: number
  running: number
  by_member: TimeTotal[]
  by_project: TimeTotal[]
  by_activity: TimeTotal[]
  by_day: TimeTotal[]
}

export interface TimeFilter {
  member_id?: string
  project_id?: string
  from: string
  to: string
}

/** Angaben zum Nachtragen und Korrigieren; ohne Ende nur bei einem laufenden Eintrag. */
export type TimeEntryInput = Omit<TimeValues, 'status'>
