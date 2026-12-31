import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { TextArea } from '../../components/Form/TextArea'
import { insuranceApi, insuranceError } from '../../services/insurance'
import type { InsuranceClaim } from '../../types/insurance'
import { toast } from '../../utils/toasts'

/** Notizen bleiben auch nach dem Abschluss änderbar. */
export function ClaimNotes({ claim, canEdit }: { claim: InsuranceClaim; canEdit: boolean }) {
  const client = useQueryClient()
  const [insurerNotes, setInsurerNotes] = useState(claim.insurer_notes)
  const [notes, setNotes] = useState(claim.notes)
  const changed = insurerNotes !== claim.insurer_notes || notes !== claim.notes
  const save = useMutation({
    mutationFn: () => insuranceApi.updateClaim(claim.id, { insurer_notes: insurerNotes, notes }),
    onSuccess: async saved => {
      setInsurerNotes(saved.insurer_notes)
      setNotes(saved.notes)
      toast.success('Notizen gespeichert')
      await client.invalidateQueries({ queryKey: ['insurance'] })
    },
  })
  const submit = (event: FormEvent) => { event.preventDefault(); save.mutate() }

  return (
    <section className="detail-card">
      <h2 className="detail-card__title">Notizen</h2>
      <form onSubmit={submit}>
        {save.error && <div className="insurance-alert" role="alert">{insuranceError(save.error)}</div>}
        <TextArea id="insurer-notes" label="Rückmeldung der Versicherung" rows={3} readOnly={!canEdit} value={insurerNotes} onChange={event => setInsurerNotes(event.target.value)} />
        <TextArea id="internal-notes" label="Interne Notizen" rows={3} readOnly={!canEdit} value={notes} onChange={event => setNotes(event.target.value)} />
        {canEdit && <div className="insurance-actions"><button type="submit" className="btn btn--secondary" disabled={!changed || save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Notizen speichern'}</button></div>}
      </form>
    </section>
  )
}
