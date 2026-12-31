import type { InputHTMLAttributes, ReactNode } from 'react'

interface SetupFieldProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange'> {
  id: string
  label: string
  error?: string
  onValue: (value: string) => void
  children?: ReactNode
}

export default function SetupField({ id, label, error, required, onValue, children, ...input }: SetupFieldProps) {
  return (
    <div className="setup-form__group">
      <label htmlFor={id} className="setup-form__label">{label}{required && <span className="setup-form__required" aria-hidden="true"> *</span>}</label>
      <input id={id} className={`setup-form__input ${error ? 'setup-form__input--error' : ''}`} aria-invalid={!!error} aria-describedby={error ? `${id}-error` : undefined} onChange={event => onValue(event.target.value)} {...input} />
      {children}
      {error && <p id={`${id}-error`} className="setup-form__error">{error}</p>}
    </div>
  )
}
