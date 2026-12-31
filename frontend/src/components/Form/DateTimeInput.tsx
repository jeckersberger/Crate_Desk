import { useId } from 'react'
import './Form.scss'

interface DateTimeInputProps {
  id?: string
  label: string
  /** Name des Uhrzeitfelds, etwa „Uhrzeit Aufbau“. */
  timeLabel: string
  date: string
  time: string
  onDate: (date: string) => void
  onTime: (time: string) => void
  min?: string
  required?: boolean
  disabled?: boolean
  error?: string
  helperText?: string
}

/** Datum mit freiwilliger Uhrzeit; ohne Uhrzeit gilt der ganze Tag. */
export function DateTimeInput({ id, label, timeLabel, date, time, onDate, onTime, min, required, disabled, error, helperText }: DateTimeInputProps) {
  const ownId = useId(), field = id || ownId
  const look = `form-input ${error ? 'form-input--error' : ''}`
  return (
    <div className="form-group form-group--moment">
      <div className="form-date-time">
        <label htmlFor={field} className="form-label">{label}</label>
        <label htmlFor={`${field}-time`} className="form-label">Uhrzeit</label>
        <input id={field} type="date" className={look} value={date} min={min} required={required} disabled={disabled} onChange={event => onDate(event.target.value)} />
        <input id={`${field}-time`} type="time" step={60} className={look} aria-label={timeLabel} value={date ? time : ''} disabled={disabled || !date} onChange={event => onTime(event.target.value)} />
      </div>
      {error && <span className="form-error">{error}</span>}
      {helperText && <span className="form-helper">{helperText}</span>}
      {date && time && !disabled && <button type="button" className="form-date-time__clear" aria-label={`${timeLabel} entfernen`} onClick={() => onTime('')}>Uhrzeit entfernen, ganzer Tag</button>}
    </div>
  )
}
