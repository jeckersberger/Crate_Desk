import { displayCalendarDate, localCalendarDate } from '../../services/projectReads'

const WARNING_DAYS = 30

/** Prüftermin mit Hinweis, wenn er überschritten ist oder bald ansteht. */
export function DueDate({ date }: { date: string | null }) {
  if (!date) return <>–</>
  const days = Math.round((Date.parse(date) - Date.parse(localCalendarDate(new Date()))) / 86_400_000)
  if (days > WARNING_DAYS) return <>{displayCalendarDate(date)}</>
  return (
    <span className={days < 0 ? 'due-date due-date--overdue' : 'due-date due-date--soon'}>
      {displayCalendarDate(date)} ({days < 0 ? 'überfällig' : days === 0 ? 'heute' : `in ${days} ${days === 1 ? 'Tag' : 'Tagen'}`})
    </span>
  )
}
