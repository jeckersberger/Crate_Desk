import { useId, useRef, type ReactNode } from 'react'
import type { LayoutChoice } from '../../../types/documentLayout'

/** Überschrift mit aufklappbarem Inhalt; hält die lange Seite auch am Handy übersichtlich. */
export function Section({ title, open = false, children }: { title: string; open?: boolean; children: ReactNode }) {
  return <details className="sp-card layout-section" open={open}><summary>{title}</summary><div className="layout-section__body">{children}</div></details>
}

export function SelectField({ label, value, choices, onChange, hint }: { label: string; value: string; choices: LayoutChoice[]; onChange: (value: string) => void; hint?: string }) {
  const id = useId()
  return (
    <div className="sp-field">
      <label className="sp-label" htmlFor={id}>{label}</label>
      <select id={id} className="sp-select" value={value} aria-describedby={hint ? `${id}-hint` : undefined} onChange={event => onChange(event.target.value)}>
        {choices.map(choice => <option key={choice.key} value={choice.key}>{choice.label}</option>)}
      </select>
      {hint && <p id={`${id}-hint`} className="layout-hint">{hint}</p>}
    </div>
  )
}

export function InputField({ label, value, type = 'text', maxLength, onChange }: { label: string; value: string; type?: string; maxLength?: number; onChange: (value: string) => void }) {
  const id = useId()
  return <div className="sp-field"><label className="sp-label" htmlFor={id}>{label}</label><input id={id} className="sp-input" type={type} value={value} maxLength={maxLength} onChange={event => onChange(event.target.value)} /></div>
}

/** Zahl mit festen Grenzen; während des Tippens bleibt der bisherige Wert gültig. */
export function NumberField({ label, value, min, max, step = 1, onChange }: { label: string; value: number; min: number; max: number; step?: number; onChange: (value: number) => void }) {
  const id = useId()
  return (
    <div className="sp-field">
      <label className="sp-label" htmlFor={id}>{label}</label>
      <input key={value} id={id} className="sp-input" type="number" inputMode="decimal" min={min} max={max} step={step} defaultValue={value}
        onKeyDown={event => { if (event.key === 'Enter') event.currentTarget.blur() }}
        onBlur={event => {
          const next = Math.min(max, Math.max(min, Math.round(Number(event.target.value) / step) * step))
          if (!event.target.value || !Number.isFinite(next)) event.target.value = String(value)
          else if (next !== value) onChange(next)
          else event.target.value = String(value)
        }} />
    </div>
  )
}

/** Schalter mit Erklärung; mit `reason` ist die Angabe vorgeschrieben und bleibt an. */
export function CheckField({ label, checked, hint, reason, onChange }: { label: string; checked: boolean; hint?: string; reason?: string; onChange: (checked: boolean) => void }) {
  const id = useId(), note = reason ? `Bleibt immer an: ${reason}` : hint
  return (
    <div className="layout-check">
      <input id={id} type="checkbox" checked={checked || !!reason} disabled={!!reason} aria-describedby={note ? `${id}-hint` : undefined} onChange={event => onChange(event.target.checked)} />
      <div><label htmlFor={id}>{label}</label>{note && <p id={`${id}-hint`} className="layout-hint">{note}</p>}</div>
    </div>
  )
}

/** Mehrzeiliger Text; Platzhalter werden an der Schreibmarke eingefügt. */
export function TextField({ label, value, placeholders, maxLength, rows = 3, hint, onChange }: { label: string; value: string; placeholders: LayoutChoice[]; maxLength: number; rows?: number; hint?: string; onChange: (value: string) => void }) {
  const id = useId(), area = useRef<HTMLTextAreaElement>(null)
  const insert = (key: string) => {
    const start = area.current?.selectionStart ?? value.length, end = area.current?.selectionEnd ?? value.length
    const next = `${value.slice(0, start)}{{${key}}}${value.slice(end)}`
    if (next.length <= maxLength) onChange(next)
    area.current?.focus()
  }
  return (
    <div className="sp-field">
      <label className="sp-label" htmlFor={id}>{label}</label>
      <textarea ref={area} id={id} className="sp-textarea layout-text" rows={rows} maxLength={maxLength} value={value} aria-describedby={hint ? `${id}-hint` : undefined} onChange={event => onChange(event.target.value)} />
      {hint && <p id={`${id}-hint`} className="layout-hint">{hint}</p>}
      <select className="sp-select layout-insert" aria-label={`Angabe einfügen in „${label}“`} value="" onChange={event => insert(event.target.value)}>
        <option value="" disabled>Angabe einfügen, z. B. IBAN …</option>
        {placeholders.map(choice => <option key={choice.key} value={choice.key}>{choice.label}</option>)}
      </select>
    </div>
  )
}

/** Tauscht einen Eintrag mit seinem Nachbarn. */
export function moved<T>(list: T[], index: number, by: -1 | 1): T[] {
  const next = [...list]
  ;[next[index], next[index + by]] = [next[index + by], next[index]]
  return next
}

export function MoveButtons({ name, index, count, onMove }: { name: string; index: number; count: number; onMove: (by: -1 | 1) => void }) {
  return (
    <>
      <button type="button" className="sp-btn sp-btn--secondary layout-icon" aria-label={`${name} nach oben`} disabled={index === 0} onClick={() => onMove(-1)}>↑</button>
      <button type="button" className="sp-btn sp-btn--secondary layout-icon" aria-label={`${name} nach unten`} disabled={index === count - 1} onClick={() => onMove(1)}>↓</button>
    </>
  )
}
