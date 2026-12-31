import { ASSIGNMENT_CHANGES, ASSIGNMENT_STATUS, crewApi } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import type { AssignmentStatus, CrewAssignment } from '../../types/crew'
import { useCrewMutation } from './useCrew'
import './CrewParts.scss'

/** Status eines Einsatzes; die Disposition wechselt ihn hier in den erlaubten Schritten. */
export function AssignmentStatusControl({ assignment, label }: { assignment: CrewAssignment; label: string }) {
  const { manage } = usePermissions()
  const change = useCrewMutation((status: AssignmentStatus) => crewApi.setAssignmentStatus(assignment, status), 'Status des Einsatzes geändert')
  const next = ASSIGNMENT_CHANGES[assignment.status]
  return (
    <div className="assignment-control">
      <span className={`assignment-status assignment-status--${assignment.status}`}>{ASSIGNMENT_STATUS[assignment.status]}</span>
      {manage && next.length > 0 && (
        <select aria-label={`Status ändern: ${label}`} value="" disabled={change.isPending} onChange={event => change.mutate(event.target.value as AssignmentStatus)}>
          <option value="">Status ändern…</option>
          {next.map(status => <option key={status} value={status}>{ASSIGNMENT_STATUS[status]}</option>)}
        </select>
      )}
      {change.error && <p role="alert" className="form-error">{wireError(change.error)}</p>}
    </div>
  )
}
