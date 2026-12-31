import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { crewApi } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import { displayCalendarDate } from '../../services/projectReads'
import { ACTIVITIES } from '../../services/timeTracking'
import { spanText } from '../../utils/berlinTime'
import type { CrewAssignment } from '../../types/crew'
import { useProjectNames } from './useTimes'

export interface Work { assignmentId: string; project: ProjectChoice | null; activity: string }
export const noWork: Work = { assignmentId: '', project: null, activity: '' }

/** Der Dienst leitet das Projekt aus dem Einsatz ab. */
export const workInput = (work: Work) => ({
  assignment_id: work.assignmentId || null, project_id: work.assignmentId ? null : work.project?.id ?? null, activity: work.activity.trim(),
})

export function assignmentPeriod({ start_date: from, end_date: to, starts_at, ends_at }: CrewAssignment): string {
  if (starts_at && ends_at) return spanText(starts_at, ends_at)
  if (!from) return 'ohne Zeitraum'
  return !to || to === from ? displayCalendarDate(from) : `${displayCalendarDate(from)} – ${displayCalendarDate(to)}`
}

interface Props { id: string; memberId: string; value: Work; onChange: (work: Work) => void }

/** Einsatz oder Projekt und Tätigkeit, gemeinsam für Start, Nachtrag und Korrektur. */
export function WorkFields({ id, memberId, value, onChange }: Props) {
  const assignments = useQuery({
    queryKey: ['crew', 'assignments', { member: memberId }], queryFn: () => crewApi.listAssignments({ crew_member_id: memberId }), enabled: !!memberId,
  })
  const choices = (assignments.data ?? []).filter(entry => entry.status !== 'cancelled' || entry.id === value.assignmentId)
    .sort((a, b) => b.start_date.localeCompare(a.start_date))
  const projectName = useProjectNames(choices.map(entry => entry.project_id))
  return (
    <>
      {(choices.length > 0 || assignments.error) && (
        <Select id={`${id}-assignment`} label="Einsatz" placeholder="Ohne Einsatz" value={value.assignmentId}
          error={assignments.error ? wireError(assignments.error) : undefined}
          options={choices.map(entry => ({ value: entry.id, label: [projectName(entry.project_id), entry.role, assignmentPeriod(entry)].filter(Boolean).join(' · ') }))}
          onChange={event => onChange({ ...value, assignmentId: event.target.value, project: null })} />
      )}
      {!value.assignmentId && <ProjectSelect id={`${id}-project`} label="Projekt" value={value.project} onChange={project => onChange({ ...value, project })} />}
      <Input id={`${id}-activity`} label="Tätigkeit" list={`${id}-activities`} maxLength={100} value={value.activity}
        onChange={event => onChange({ ...value, activity: event.target.value })} />
      <datalist id={`${id}-activities`}>{ACTIVITIES.map(name => <option key={name} value={name} />)}</datalist>
    </>
  )
}
