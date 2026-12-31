import { DateTimeInput } from '../../../components/Form/DateTimeInput'
import { berlinInstant, clockTime, endDay, startDay } from '../../../utils/berlinTime'

export interface PeriodDraft { start: string; startTime: string; end: string; endTime: string }
const time = (bound: string) => bound.includes('T') ? clockTime(bound) : ''
/** Eingabefelder zu einem Zeitraum aus Tagen oder Zeitpunkten. */
export const periodDraft = (start: string, end: string): PeriodDraft => ({ start: start && startDay(start), startTime: time(start), end: end && endDay(end), endTime: time(end) })
/** Tage oder, wo eine Uhrzeit steht, genaue Zeitpunkte. */
export const readPeriod = (draft: PeriodDraft) => ({
  start: draft.startTime ? berlinInstant(draft.start, draft.startTime) : draft.start,
  end: draft.endTime ? berlinInstant(draft.end, draft.endTime, true) : draft.end,
})

export function ReservationPeriodFields({ id, value, onChange }: { id: string; value: PeriodDraft; onChange: (value: PeriodDraft) => void }) {
  return <>
    <DateTimeInput id={`${id}-start`} label="Reservierung von" timeLabel="Uhrzeit für den Beginn" required date={value.start} time={value.startTime}
      onDate={start => onChange({ ...value, start, ...(start ? {} : { startTime: '' }) })} onTime={startTime => onChange({ ...value, startTime })} />
    <DateTimeInput id={`${id}-end`} label="Reservierung bis" timeLabel="Uhrzeit für das Ende" required min={value.start} date={value.end} time={value.endTime}
      onDate={end => onChange({ ...value, end, ...(end ? {} : { endTime: '' }) })} onTime={endTime => onChange({ ...value, endTime })} helperText="Ohne Uhrzeit gilt der ganze Tag." />
  </>
}
