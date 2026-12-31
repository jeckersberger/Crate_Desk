import { forwardRef, useId } from 'react'
import './Form.scss'

interface InputProps extends React.InputHTMLAttributes<HTMLInputElement> {
  label?: string
  error?: string
  helperText?: string
}

export const Input = forwardRef<HTMLInputElement, InputProps>(
  ({ label, error, helperText, id, ...props }, ref) => {
    const ownId = useId()
    const inputId = id || ownId

    return (
      <div className="form-group">
        {label && (
          <label htmlFor={inputId} className="form-label">
            {label}
          </label>
        )}
        <input
          ref={ref}
          id={inputId}
          className={`form-input ${error ? 'form-input--error' : ''}`}
          {...props}
        />
        {error && <span className="form-error">{error}</span>}
        {helperText && <span className="form-helper">{helperText}</span>}
      </div>
    )
  }
)

Input.displayName = 'Input'
