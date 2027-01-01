import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { findMailContacts } from '../../services/mail'
import { useDebounced } from '../../hooks/useDebounced'

interface RecipientFieldProps {
  id: string
  label: string
  value: string
  disabled: boolean
  error?: string
  onChange: (value: string) => void
}

const lastPart = (value: string) => value.slice(Math.max(value.lastIndexOf(','), value.lastIndexOf(';')) + 1)

/** Freie Eingabe mehrerer Adressen mit Vorschlägen aus den Kunden. */
export function RecipientField({ id, label, value, disabled, error, onChange }: RecipientFieldProps) {
  const [typing, setTyping] = useState(false)
  const search = useDebounced(lastPart(value).trim())
  const active = typing && search.length >= 2 && !search.includes('@')
  const { data: contacts = [], error: searchError } = useQuery({ queryKey: ['mail', 'contacts', search], queryFn: () => findMailContacts(search), enabled: active, retry: false })
  const choose = (email: string) => {
    const kept = value.slice(0, value.length - lastPart(value).length)
    onChange(`${kept}${kept && !/\s$/.test(kept) ? ' ' : ''}${email}, `)
    setTyping(false)
  }
  return (
    <div>
      <Input id={id} label={label} value={value} disabled={disabled} error={error} autoComplete="off" placeholder="name@firma.de, weitere mit Komma"
        helperText={active && searchError ? 'Kundenvorschläge sind gerade nicht verfügbar. Adresse bitte eintippen.' : undefined}
        onChange={event => { setTyping(true); onChange(event.target.value) }} />
      {active && contacts.length > 0 && (
        <ul className="mail-suggestions" aria-label={`Vorschläge für ${label}`}>
          {contacts.map(contact => <li key={contact.id}><button type="button" className="btn btn--secondary btn--sm" onClick={() => choose(contact.email)}>{contact.name ? `${contact.name} – ${contact.email}` : contact.email}</button></li>)}
        </ul>
      )}
    </div>
  )
}
