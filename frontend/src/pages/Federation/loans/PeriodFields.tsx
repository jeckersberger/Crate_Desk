import { DateTimeInput } from '../../../components/Form/DateTimeInput'
import type { PeriodInput } from './period'

export function PeriodFields({ id, value, disabled, onChange }: { id: string; value: PeriodInput; disabled?: boolean; onChange: (value: PeriodInput) => void }) {
  return <div className="form-moments loan-period">
    <DateTimeInput id={`${id}-from`} label="Von *" timeLabel="Uhrzeit für den Beginn" date={value.from} time={value.fromTime} disabled={disabled}
      onDate={from => onChange({ ...value, from, until: value.until < from ? from : value.until })} onTime={fromTime => onChange({ ...value, fromTime })} />
    <DateTimeInput id={`${id}-until`} label="Bis *" timeLabel="Uhrzeit für das Ende" min={value.from} date={value.until} time={value.untilTime} disabled={disabled}
      onDate={until => onChange({ ...value, until })} onTime={untilTime => onChange({ ...value, untilTime })} />
  </div>
}
