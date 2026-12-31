import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ABSENCE_TYPES, crewApi, type CrewConflicts } from '../../../services/crew'
import { BOOKING_STATUS, bookingApi, type CrewBookingRequest } from '../../../services/crewBookings'
import { wireError } from '../../../services/moduleWire'
import { displayCalendarDate } from '../../../services/projectReads'
import type { CrewAssignment } from '../../../types/crew'
import type { Project } from '../../../types/project'
import { assignmentPeriod } from '../../TimeTracking/WorkFields'
import { useProjectNames } from '../../TimeTracking/useTimes'

export interface BookingNotice { kind: 'success' | 'warning'; text: string; link?: string }

interface Props {
  project: Project
  assignment: CrewAssignment
  memberName: string
  booking?: CrewBookingRequest
  canManage: boolean
  onNotice: (notice: BookingNotice | null) => void
}

function Conflicts({ conflicts, memberName }: { conflicts: CrewConflicts; memberName: string }) {
  const projectName = useProjectNames(conflicts.assignments.map(entry => entry.project_id))
  return (
    <div className="crew-conflict" role="alert">
      <strong>{memberName} ist in dieser Zeit nicht frei:</strong>
      <ul>
        {conflicts.absences.map(entry => <li key={entry.id}>{ABSENCE_TYPES[entry.block_type]}, {displayCalendarDate(entry.start_date)} – {displayCalendarDate(entry.end_date)}</li>)}
        {conflicts.assignments.map(entry => <li key={entry.id}>{projectName(entry.project_id)}, {assignmentPeriod(entry)}</li>)}
      </ul>
    </div>
  )
}

/** Buchungsanfrage zu einem Einsatz: Überschneidungen prüfen, Nachricht eingeben, senden, Antwort zeigen. */
export function CrewBookingCell({ project, assignment, memberName, booking, canManage, onNotice }: Props) {
  const client = useQueryClient()
  const [message, setMessage] = useState('')
  const [open, setOpen] = useState(false)
  const check = useMutation({ mutationFn: () => crewApi.conflicts(assignment), onSuccess: () => setOpen(true) })
  const send = useMutation({
    mutationFn: async (): Promise<BookingNotice> => {
      const created = await bookingApi.create({
        assignment_id: assignment.id, project_name: project.name, location: [project.venue_name, project.venue_address].filter(Boolean).join(', '), message: message.trim(),
      })
      try {
        const { recipient } = await bookingApi.sendInvitation(created)
        return { kind: 'success', text: `Buchungsanfrage wurde an ${recipient} gesendet.` }
      } catch (error) {
        return { kind: 'warning', link: bookingApi.responseLink(created), text: `Die Anfrage ist gespeichert, aber die E-Mail wurde nicht versendet: ${wireError(error)} Der Antwortlink lässt sich kopieren und anders verschicken.` }
      }
    },
    onSuccess: notice => { onNotice(notice); setOpen(false); setMessage(''); check.reset() },
    onSettled: () => client.invalidateQueries({ queryKey: ['booking-requests'] }),
  })
  const cancel = () => { setOpen(false); check.reset(); send.reset() }
  const error = check.error ?? send.error
  const conflicts = check.data && check.data.assignments.length + check.data.absences.length > 0 ? check.data : null
  const canRequest = canManage && assignment.status === 'planned' && booking?.status !== 'pending'
  return (
    <div className="crew-booking">
      {booking && (
        <span>
          <span className={`crew-booking__state crew-booking__state--${booking.status}`}>{BOOKING_STATUS[booking.status]}</span>
          {booking.response_message && <small>„{booking.response_message}“</small>}
        </span>
      )}
      {!booking && !canRequest && '–'}
      {error && <p role="alert" className="form-error">{wireError(error)}</p>}
      {canRequest && !open && (
        <button type="button" className="btn btn--secondary btn--sm" onClick={() => { onNotice(null); check.mutate() }} disabled={check.isPending}>
          {check.isPending ? 'Wird geprüft…' : booking ? 'Erneut anfragen' : 'Buchungsanfrage senden'}
        </button>
      )}
      {canRequest && open && (
        <>
          {conflicts && <Conflicts conflicts={conflicts} memberName={memberName} />}
          <input type="text" className="form-input" aria-label="Nachricht zur Anfrage" placeholder="Nachricht (optional)" maxLength={2000} value={message} onChange={event => setMessage(event.target.value)} />
          <div className="crew-booking__actions">
            <button type="button" className="btn btn--primary btn--sm" onClick={() => send.mutate()} disabled={send.isPending}>{send.isPending ? 'Wird gesendet…' : conflicts ? 'Trotzdem anfragen' : 'Senden'}</button>
            <button type="button" className="btn btn--secondary btn--sm" onClick={cancel} disabled={send.isPending}>Abbrechen</button>
          </div>
        </>
      )}
    </div>
  )
}
