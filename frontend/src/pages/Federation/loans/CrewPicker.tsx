import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Select } from '../../../components/Form/Select'
import { ASSIGNMENT_STATUS, crewApi, roleLabel } from '../../../services/crew'
import { wireError } from '../../../services/moduleWire'
import type { CrewAssignment, FreeMember } from '../../../types/crew'
import type { Loan, LoanTerms, Placed } from '../../../types/loan'

const busyText = { '': '', assigned: 'schon eingeteilt', absent: 'abwesend' }
const suits = (member: FreeMember, activity: string) => [member.role, roleLabel(member.role), ...member.skills].some(text => text.toLocaleLowerCase('de') === activity.trim().toLocaleLowerCase('de'))

export interface Staffing {
  terms: LoanTerms
  people: FreeMember[] | undefined
  problem: Error | null
  /** Antworten der Eingeteilten, nach Einsatz. */
  answers: Map<string, CrewAssignment>
  /** Personen je Tätigkeit; leere Plätze sind ''. */
  places: Record<string, string[]>
  choose: (lineId: string, place: number, memberId: string) => void
  crew: Placed[]
  declined: string[]
  changed: boolean
}

/** Wer geht hin? Die Auswahl bleibt in der eigenen Firma. */
export function useStaffing(loan: Loan, terms: LoanTerms, enabled: boolean): Staffing {
  const [edited, setEdited] = useState<Record<string, string[]> | null>(null)
  const free = useQuery({ queryKey: ['crew', 'free', terms.from, terms.until, loan.project_id], queryFn: () => crewApi.free(terms.from, terms.until, loan.project_id), enabled, staleTime: 0 })
  const assignments = useQuery({ queryKey: ['crew', 'assignments', { project: loan.project_id }], queryFn: () => crewApi.listAssignments({ project_id: loan.project_id! }), enabled: enabled && !!loan.project_id && loan.crew.length > 0, staleTime: 0 })
  const answers = new Map((assignments.data ?? []).map(entry => [entry.id, entry]))
  const left = (placed: Placed) => answers.get(placed.assignment_id ?? '')?.status === 'cancelled'
  const places = Object.fromEntries(terms.lines.map(line => {
    const chosen = edited?.[line.id] ?? loan.crew.filter(placed => placed.line_id === line.id && !left(placed)).map(placed => placed.member_id)
    return [line.id, Array.from({ length: line.quantity }, (_, place) => chosen[place] ?? '')]
  }))
  return {
    terms, people: free.data, problem: free.error ?? assignments.error, answers, places, changed: edited !== null,
    choose: (lineId, place, memberId) => setEdited({ ...places, [lineId]: places[lineId].map((member, at) => at === place ? memberId : member) }),
    crew: Object.entries(places).flatMap(([line_id, members]) => members.filter(Boolean).map(member_id => ({ line_id, member_id }))),
    declined: loan.crew.filter(left).map(placed => free.data?.find(member => member.id === placed.member_id)?.name ?? '').filter(Boolean),
  }
}

export function CrewPicker({ loan, staffing, disabled }: { loan: Loan; staffing: Staffing; disabled: boolean }) {
  const { terms, people, places, answers, declined, problem } = staffing
  if (problem) return <p className="module-alert" role="alert">Die Crew konnte nicht geladen werden. {wireError(problem)}</p>
  if (!people) return <p className="module-hint" role="status">Crew wird geladen…</p>
  const taken = new Set(Object.values(places).flat())
  const answerOf = (lineId: string, memberId: string) => {
    const placed = loan.crew.find(entry => entry.line_id === lineId && entry.member_id === memberId), assignment = answers.get(placed?.assignment_id ?? '')
    return assignment && assignment.status !== 'cancelled' ? assignment.status === 'planned' ? 'hat noch nicht geantwortet' : ASSIGNMENT_STATUS[assignment.status] : ''
  }
  return (
    <fieldset className="module-group loan-crew" disabled={disabled}>
      <legend>Wer geht hin?</legend>
      <p className="module-hint">Nur für Sie sichtbar. {loan.partner_name} erfährt keine Namen.</p>
      {declined.length > 0 && <p className="module-alert" role="status">Abgesagt: {declined.join(', ')}. Bitte jemand anderen einteilen.</p>}
      {people.length === 0 && <p className="module-hint">Es gibt noch keine aktiven Crew-Mitglieder. Sie werden auf der Crew-Seite angelegt.</p>}
      <div className="module-grid">
        {terms.lines.map(line => places[line.id].map((member, place) => {
          const fitting = [...people].sort((a, b) => Number(suits(b, line.name)) - Number(suits(a, line.name)))
          const answer = answerOf(line.id, member)
          return (
            <div key={`${line.id}-${place}`}>
              <Select label={line.quantity > 1 ? `${line.name} ${place + 1}` : line.name} placeholder="Noch niemand" value={member} onChange={event => staffing.choose(line.id, place, event.target.value)}
                options={fitting.map(entry => ({
                  value: entry.id, label: [`${entry.name} (${roleLabel(entry.role)})`, busyText[entry.busy]].filter(Boolean).join(' – '), disabled: entry.id !== member && (!!entry.busy || taken.has(entry.id)),
                }))} />
              {answer && <p className="module-hint">{answer}</p>}
            </div>
          )
        }))}
      </div>
    </fieldset>
  )
}
