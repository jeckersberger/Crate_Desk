import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { crewApi } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import { displayCalendarDate, localCalendarDate } from '../../services/projectReads'
import type { Qualification, QualificationInput } from '../../types/crew'
import { useCrewMutation } from './useCrew'
import '../../styles/modulePage.scss'

const empty: QualificationInput = { name: '', issued_at: '', expires_at: '', certificate_number: '', notes: '' }

function validity(expires: string): { status: 'valid' | 'expiring' | 'expired'; label: string } {
  const soon = new Date()
  soon.setDate(soon.getDate() + 30)
  if (expires && expires < localCalendarDate(new Date())) return { status: 'expired', label: 'Abgelaufen' }
  if (expires && expires <= localCalendarDate(soon)) return { status: 'expiring', label: 'Läuft bald ab' }
  return { status: 'valid', label: 'Gültig' }
}

function QualificationForm({ memberId, onDone }: { memberId: string; onDone: () => void }) {
  const [form, setForm] = useState(empty)
  const save = useCrewMutation(() => crewApi.createQualification(memberId, form), 'Qualifikation gespeichert', onDone)
  const field = (key: keyof QualificationInput) => ({
    id: `qualification-${key}`, value: form[key], onChange: (event: { target: { value: string } }) => setForm(previous => ({ ...previous, [key]: event.target.value })),
  })
  return (
    <form className="module-ui" aria-label="Qualifikation hinzufügen" onSubmit={event => { event.preventDefault(); save.mutate() }}>
      <div className="module-grid">
        <Input {...field('name')} label="Bezeichnung" required maxLength={255} placeholder="z. B. Staplerschein" />
        <Input {...field('certificate_number')} label="Nachweisnummer" maxLength={255} />
        <Input {...field('issued_at')} type="date" label="Ausgestellt am" />
        <Input {...field('expires_at')} type="date" label="Gültig bis" min={form.issued_at || undefined} />
      </div>
      {save.error && <p role="alert" className="module-alert">{wireError(save.error)}</p>}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onDone}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
      </div>
    </form>
  )
}

export function Qualifications({ memberId, canManage }: { memberId: string; canManage: boolean }) {
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<Qualification | null>(null)
  const entries = useQuery({ queryKey: ['crew', 'qualifications', memberId], queryFn: () => crewApi.listQualifications(memberId) })
  const remove = useCrewMutation((id: string) => crewApi.deleteQualification(memberId, id), 'Qualifikation gelöscht')
  return (
    <section className="detail-card" aria-label="Qualifikationen">
      <h2 className="detail-card__title">Qualifikationen</h2>
      {entries.error ? <p role="alert" className="form-error">{wireError(entries.error)}</p> : !entries.data ? <p role="status">Qualifikationen werden geladen…</p> : (
        <div className="qualifications-list">
          {entries.data.length === 0 && <p className="qualifications-list__empty">Keine Qualifikationen eingetragen</p>}
          {entries.data.map(entry => {
            const { status, label } = validity(entry.expires_at)
            return (
              <div key={entry.id} className={`qualification-item qualification-item--${status}`}>
                <div className="qualification-item__header">
                  <h4 className="qualification-item__name">{entry.name}</h4>
                  <span className={`qual-status qual-status--${status}`}>{label}</span>
                </div>
                <p className="qualification-item__expiry">
                  {entry.expires_at ? `Gültig bis ${displayCalendarDate(entry.expires_at)}` : 'Ohne Ablaufdatum'}
                  {entry.issued_at && ` · ausgestellt am ${displayCalendarDate(entry.issued_at)}`}{entry.certificate_number && ` · Nr. ${entry.certificate_number}`}
                </p>
                {canManage && <button type="button" className="btn btn--sm btn--secondary" aria-label={`${entry.name} löschen`} onClick={() => setRemoving(entry)}>Löschen</button>}
              </div>
            )
          })}
        </div>
      )}
      {remove.error && <p role="alert" className="form-error">{wireError(remove.error)}</p>}
      {canManage && (adding ? <QualificationForm memberId={memberId} onDone={() => setAdding(false)} />
        : <button type="button" className="btn btn--secondary btn--sm crew-add" onClick={() => setAdding(true)}>Qualifikation hinzufügen</button>)}
      <ConfirmationDialog isOpen={!!removing} title="Qualifikation löschen" confirmLabel="Löschen" danger busy={remove.isPending} onClose={() => setRemoving(null)}
        onConfirm={() => { if (removing) remove.mutate(removing.id, { onSettled: () => setRemoving(null) }) }}>
        „{removing?.name}“ wird endgültig gelöscht.
      </ConfirmationDialog>
    </section>
  )
}
