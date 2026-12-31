import { useEffect, useId, useState, type KeyboardEvent, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { wireError } from '../../services/moduleWire'
import '../Form/Form.scss'
import './SearchPicker.scss'

export interface PickerItem { id: string; name: string; /** Zusatz zur Unterscheidung, etwa Barcode oder Ort. */ detail?: string }
export interface PickerPage<T> { items: T[]; total: number }

interface SearchPickerProps<T extends PickerItem> {
  id: string
  label: string
  value: T | null
  onChange: (item: T | null) => void
  /** Kennung der Datenquelle für den Zwischenspeicher. */
  source: readonly unknown[]
  search: (term: string, signal: AbortSignal) => Promise<PickerPage<T>>
  placeholder?: string
  required?: boolean
  disabled?: boolean
  /** Kleines Bild vor dem Namen. */
  picture?: (item: T) => ReactNode
  /** Eintrag am Ende der Liste, um den gesuchten Datensatz neu anzulegen. */
  create?: { label: string; onCreate: (term: string) => void }
}

/** Ein Feld zum Suchen und Auswählen; die Suche läuft auf dem Server und erreicht jeden Eintrag. */
export function SearchPicker<T extends PickerItem>({ id, label, value, onChange, source, search, placeholder = 'Tippen zum Suchen', required, disabled, picture, create }: SearchPickerProps<T>) {
  const listId = useId()
  const [typed, setTyped] = useState<string | null>(null)
  const [term, setTerm] = useState('')
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  useEffect(() => {
    const timer = setTimeout(() => setTerm((typed ?? '').trim()), 250)
    return () => clearTimeout(timer)
  }, [typed])
  const { data, isFetching, error } = useQuery({
    queryKey: [...source, 'picker', term], queryFn: ({ signal }) => search(term, signal), enabled: open, staleTime: 30_000,
  })
  const waiting = isFetching || (typed ?? '').trim() !== term
  const items = data?.items ?? []

  const close = () => { setOpen(false); setTyped(null); setActive(-1) }
  const choose = (item: T | null) => { onChange(item); close() }
  const type = (text: string) => {
    setTyped(text); setOpen(true); setActive(-1)
    if (!text && value) onChange(null)
  }
  const leave = () => {
    // Wer einen Namen vollständig eintippt, meint diesen Eintrag.
    const exact = typed?.trim() && !waiting ? items.filter(item => item.name.toLowerCase() === typed.trim().toLowerCase()) : []
    if (exact.length === 1) choose(exact[0])
    else close()
  }
  const key = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault()
      setOpen(true)
      if (items.length) setActive(current => (current + (event.key === 'ArrowDown' ? 1 : current < 0 ? 0 : -1) + items.length) % items.length)
    } else if (event.key === 'Enter' && open) {
      event.preventDefault()
      const item = items[active] ?? (items.length === 1 && !waiting ? items[0] : undefined)
      if (item) choose(item)
    } else if (event.key === 'Escape' && open) {
      event.stopPropagation()
      close()
    }
  }

  return (
    <div className={`form-group search-picker${picture ? ' search-picker--pictures' : ''}`}>
      <label htmlFor={id} className="form-label">{label}</label>
      <div className="search-picker__field">
        <input
          id={id} className="form-input" type="text" role="combobox" autoComplete="off" maxLength={200} disabled={disabled}
          aria-expanded={open} aria-controls={listId} aria-autocomplete="list" aria-required={required || undefined}
          aria-activedescendant={open && active >= 0 && items[active] ? `${listId}-${active}` : undefined}
          placeholder={placeholder} value={typed ?? value?.name ?? ''}
          onChange={event => type(event.target.value)} onFocus={event => event.target.select()} onClick={() => setOpen(true)} onBlur={leave} onKeyDown={key}
        />
        {value && !disabled && <button type="button" className="search-picker__clear" aria-label={`${label}: Auswahl entfernen`} onMouseDown={event => event.preventDefault()} onClick={() => choose(null)}>✕</button>}
      </div>
      {open && (
        <div className="search-picker__panel" onMouseDown={event => event.preventDefault()}>
          <ul id={listId} role="listbox" aria-label={`Treffer für ${label}`}>
            {items.map((item, index) => (
              <li key={item.id} id={`${listId}-${index}`} role="option" aria-selected={item.id === value?.id} className={index === active ? 'is-active' : undefined} onClick={() => choose(item)}>
                {picture?.(item)}<span>{item.name}</span>{item.detail && <small>{item.detail}</small>}
              </li>
            ))}
          </ul>
          {error ? <p role="alert">{wireError(error)}</p>
            : waiting ? <p>Wird gesucht…</p>
              : items.length === 0 ? <p>Keine Treffer.</p>
                : data && data.total > items.length ? <p>{items.length} von {data.total} Treffern. Weitertippen, um einzugrenzen.</p> : null}
          {create && <button type="button" onClick={() => { const text = (typed ?? '').trim(); close(); create.onCreate(text) }}>+ {create.label}</button>}
        </div>
      )}
    </div>
  )
}
