import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { PersonalDataDialog } from '../../components/PersonalData/PersonalDataDialog'
import { contactPersonsApi } from '../../services/customers'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import type { ContactPerson, ContactPersonInput } from '../../types/customer'
import { toast } from '../../utils/toasts'
import { Loaded } from '../Invoices/financeViews'

const EMPTY: ContactPersonInput = { first_name: '', last_name: '', position: '', email: '', phone: '', mobile: '', notes: '', is_primary: false }
const name = (person: ContactPersonInput) => `${person.first_name} ${person.last_name}`

export function ContactPersons({ customerId, editable, removable }: { customerId: string; editable: boolean; removable: boolean }) {
  const client = useQueryClient()
  const key = ['customers', customerId, 'persons']
  const persons = useQuery({ queryKey: key, queryFn: () => contactPersonsApi.list(customerId) })
  const [editing, setEditing] = useState<ContactPerson | 'new' | null>(null)
  const [removing, setRemoving] = useState<ContactPerson | null>(null)
  const [notesOf, setNotesOf] = useState<ContactPerson | null>(null)
  const [privacyOf, setPrivacyOf] = useState<ContactPerson | null>(null)
  const { admin } = usePermissions()
  const reload = () => client.invalidateQueries({ queryKey: key })
  const remove = useMutation({
    mutationFn: (person: ContactPerson) => contactPersonsApi.remove(person.id),
    onSuccess: () => { setRemoving(null); toast.success('Ansprechpartner gelöscht'); void reload() },
    onError: error => { toast.error('Ansprechpartner wurde nicht gelöscht', wireError(error)) },
  })
  return (
    <section aria-label="Ansprechpartner" className="module-ui">
      <div className="module-head"><h2>Ansprechpartner</h2>{editable && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setEditing('new')}>+ Ansprechpartner</button>}</div>
      <Loaded query={persons} failed="Ansprechpartner konnten nicht geladen werden">
        {rows => rows.length === 0 ? <p className="module-hint">Noch kein Ansprechpartner hinterlegt.</p> : (
          <div className="module-table-wrap">
            <table className="module-table">
              <thead><tr><th>Name</th><th>E-Mail</th><th>Telefon</th><th>Aktionen</th></tr></thead>
              <tbody>
                {rows.map(person => (
                  <tr key={person.id}>
                    <td>{name(person)}<small>{[person.position, person.is_primary && 'Hauptansprechpartner'].filter(Boolean).join(' · ')}</small>{person.notes && <small className="module-text">{person.notes}</small>}</td>
                    <td>{person.email ? <a href={`mailto:${person.email}`}>{person.email}</a> : '—'}</td>
                    <td>{[person.phone, person.mobile].filter(Boolean).join(', ') || '—'}</td>
                    <td>
                      <div className="module-actions">
                        <button type="button" className="btn btn--secondary btn--sm" onClick={() => setNotesOf(person)}>Gesprächsnotizen</button>
                        {editable && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setEditing(person)}>Bearbeiten</button>}
                        {admin && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setPrivacyOf(person)}>Datenschutz</button>}
                        {removable && <button type="button" className="btn btn--danger btn--sm" onClick={() => setRemoving(person)}>Löschen</button>}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Loaded>
      {editing && <PersonForm customerId={customerId} person={editing === 'new' ? null : editing} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); toast.success('Ansprechpartner gespeichert'); void reload() }} />}
      {privacyOf && <PersonalDataDialog target={{ kind: 'contact', id: privacyOf.id, name: name(privacyOf), customerId, email: privacyOf.email }} onClose={() => setPrivacyOf(null)} />}
      {notesOf && <PersonNotes person={notesOf} editable={editable} onClose={() => setNotesOf(null)} />}
      <ConfirmationDialog isOpen={!!removing} title="Ansprechpartner löschen?" confirmLabel="Löschen" danger busy={remove.isPending} onConfirm={() => removing && remove.mutate(removing)} onClose={() => setRemoving(null)}>
        <p>{removing && name(removing)} wird mit allen Gesprächsnotizen endgültig gelöscht.</p>
      </ConfirmationDialog>
    </section>
  )
}

function PersonForm({ customerId, person, onSaved, onClose }: { customerId: string; person: ContactPerson | null; onSaved: () => void; onClose: () => void }) {
  const [form, setForm] = useState<ContactPersonInput>(() => {
    if (!person) return EMPTY
    const { first_name, last_name, position, email, phone, mobile, notes, is_primary } = person
    return { first_name, last_name, position, email, phone, mobile, notes, is_primary }
  })
  const save = useMutation({ mutationFn: () => person ? contactPersonsApi.update(person.id, form) : contactPersonsApi.create(customerId, form), onSuccess: onSaved })
  const field = (key: 'first_name' | 'last_name' | 'position' | 'email' | 'phone' | 'mobile', label: string, max = 100) => (
    <Input id={`person-${key}`} label={label} type={key === 'email' ? 'email' : 'text'} maxLength={max} value={form[key]} onChange={event => setForm(current => ({ ...current, [key]: event.target.value }))} />
  )
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={person ? 'Ansprechpartner bearbeiten' : 'Neuer Ansprechpartner'}>
      <form className="module-ui finance-ui" onSubmit={event => { event.preventDefault(); save.mutate() }}>
        <div className="module-grid">
          {field('first_name', 'Vorname *')}{field('last_name', 'Nachname *')}{field('position', 'Funktion')}{field('email', 'E-Mail', 255)}{field('phone', 'Telefon')}{field('mobile', 'Mobil')}
        </div>
        <TextArea id="person-notes" label="Bemerkung" rows={2} maxLength={10000} value={form.notes} onChange={event => setForm(current => ({ ...current, notes: event.target.value }))} />
        <label className="finance-check"><input type="checkbox" checked={form.is_primary} onChange={event => setForm(current => ({ ...current, is_primary: event.target.checked }))} /> Hauptansprechpartner</label>
        {save.error && <p className="module-alert" role="alert">Nicht gespeichert. {wireError(save.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending || !form.first_name.trim() || !form.last_name.trim()}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}

function PersonNotes({ person, editable, onClose }: { person: ContactPerson; editable: boolean; onClose: () => void }) {
  const client = useQueryClient()
  const key = ['customers', 'person-notes', person.id]
  const notes = useQuery({ queryKey: key, queryFn: () => contactPersonsApi.notes(person.id) })
  const [text, setText] = useState('')
  const add = useMutation({ mutationFn: () => contactPersonsApi.addNote(person.id, text), onSuccess: () => { setText(''); void client.invalidateQueries({ queryKey: key }) } })
  return (
    <Modal isOpen onClose={onClose} title={`Gesprächsnotizen: ${name(person)}`}>
      <div className="module-ui">
        {editable && (
          <form onSubmit={event => { event.preventDefault(); add.mutate() }}>
            <TextArea id="person-note" label="Neue Notiz" rows={3} maxLength={10000} value={text} onChange={event => setText(event.target.value)} />
            {add.error && <p className="module-alert" role="alert">Nicht gespeichert. {wireError(add.error)}</p>}
            <div className="module-actions"><button type="submit" className="btn btn--primary btn--sm" disabled={add.isPending || !text.trim()}>Notiz speichern</button></div>
          </form>
        )}
        <Loaded query={notes} failed="Notizen konnten nicht geladen werden">
          {rows => rows.length === 0 ? <p className="module-hint">Noch keine Notizen.</p> : (
            <ol className="module-history">{rows.map(note => <li key={note.id}><strong className="module-text">{note.content}</strong><span>{formatDateTime(note.created_at)}</span></li>)}</ol>
          )}
        </Loaded>
      </div>
    </Modal>
  )
}
