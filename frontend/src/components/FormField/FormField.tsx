import './FormField.scss'

interface FormFieldProps {
  label: string
  required?: boolean
  help?: string
  children: React.ReactNode
}

/**
 * Wrapper that adds a label, required marker, and inline help text
 * around any form control.
 */
export function FormField({ label, required, help, children }: FormFieldProps) {
  return (
    <div className="form-field">
      <label className="form-field__label">
        {label} {required && <span className="form-field__required">*</span>}
      </label>
      {children}
      {help && <p className="form-field__help">{help}</p>}
    </div>
  )
}
