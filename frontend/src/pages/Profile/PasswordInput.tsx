import { useState } from 'react'
import { Eye, EyeOff } from 'lucide-react'

export default function PasswordInput({ id, label, value, onChange, autoComplete, invalid }: { id: string; label: string; value: string; onChange: (value: string) => void; autoComplete: string; invalid?: boolean }) {
  const [visible, setVisible] = useState(false)
  return (
    <>
      <label className="profile__label" htmlFor={id}>{label}</label>
      <div className="profile__inputWrapper">
        <input id={id} type={visible ? 'text' : 'password'} className={`profile__input ${invalid ? 'profile__input--error' : ''}`} value={value} autoComplete={autoComplete} onChange={event => onChange(event.target.value)} />
        <button type="button" className="profile__inputToggle" onClick={() => setVisible(!visible)} aria-label={visible ? 'Eingabe verbergen' : 'Eingabe anzeigen'}>{visible ? <EyeOff size={16} /> : <Eye size={16} />}</button>
      </div>
    </>
  )
}
