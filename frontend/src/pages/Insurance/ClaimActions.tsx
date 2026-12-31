import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Modal } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { centsToInput, euroToCents, insuranceApi, insuranceError } from '../../services/insurance'
import { claimStatusLabels, type ClaimStatus, type InsuranceClaim } from '../../types/insurance'
import { toast } from '../../utils/toasts'

interface Step { to: ClaimStatus; label: string; amount?: string; hint?: string }

// Entspricht dem Ablauf in services/insurance/internal/domain/claim.go; der Dienst prüft jeden Wechsel.
const reject: Step = { to: 'rejected', label: 'Ablehnung erfassen' }
const steps: Record<ClaimStatus, Step[]> = {
  reported: [{ to: 'assessed', label: 'Begutachtung abschließen' }, reject],
  assessed: [{ to: 'documented', label: 'Dokumentation abschließen' }, reject],
  documented: [{ to: 'repair_approved', label: 'Reparatur freigeben' }, reject],
  repair_approved: [{ to: 'claim_submitted', label: 'Bei Versicherung einreichen', amount: 'Geforderter Betrag (€) *' }, reject],
  claim_submitted: [{ to: 'claim_approved', label: 'Bewilligung erfassen', amount: 'Bewilligter Betrag (€) *' }, reject],
  claim_approved: [{ to: 'closed', label: 'Auszahlung erfassen und abschließen', amount: 'Ausgezahlter Betrag (€) *', hint: 'Der Fall ist danach abgeschlossen; nur Notizen lassen sich noch ändern.' }],
  closed: [],
  rejected: [{ to: 'assessed', label: 'Erneut prüfen', hint: 'Der Fall wird wieder aufgenommen und ab der Begutachtung erneut bearbeitet, zum Beispiel nach einem Widerspruch.' }],
}

function suggestedAmount(claim: InsuranceClaim, to: ClaimStatus): string {
  if (to === 'claim_submitted') return centsToInput(claim.claim_amount)
  return to === 'closed' ? centsToInput(claim.approved_amount ?? 0) : ''
}

export function ClaimActions({ claim }: { claim: InsuranceClaim }) {
  const client = useQueryClient()
  const [step, setStep] = useState<Step | null>(null)
  const [amount, setAmount] = useState('')
  const [notes, setNotes] = useState('')
  const [problem, setProblem] = useState('')
  const refresh = () => client.invalidateQueries({ queryKey: ['insurance'] })

  const change = useMutation({
    mutationFn: ({ to, cents }: { to: ClaimStatus; cents?: number }) =>
      insuranceApi.changeStatus(claim.id, { status: to, ...(cents === undefined ? {} : { amount: cents }), ...(notes.trim() ? { notes: notes.trim() } : {}) }),
    onSuccess: async updated => {
      toast.success('Status geändert', claimStatusLabels[updated.status])
      setStep(null)
      await refresh()
    },
    onError: error => { setProblem(insuranceError(error)); void refresh() },
  })

  const open = (next: Step) => { setStep(next); setAmount(suggestedAmount(claim, next.to)); setNotes(''); setProblem('') }
  const close = () => { if (!change.isPending) setStep(null) }
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    if (!step) return
    try {
      if (step.to === 'rejected' && !notes.trim()) throw new Error('Die Begründung der Ablehnung ist erforderlich.')
      if (step.amount && !amount.trim()) throw new Error('Der Betrag ist erforderlich.')
      const cents = step.amount ? euroToCents(amount, 'Betrag') : undefined
      if (cents === 0 && step.to !== 'closed') throw new Error('Der Betrag muss größer als 0 sein.')
      change.mutate({ to: step.to, cents })
    } catch (error) {
      setProblem(insuranceError(error))
    }
  }

  if (steps[claim.status].length === 0) return null
  return (
    <section className="detail-card">
      <h2 className="detail-card__title">Nächster Schritt</h2>
      <div className="insurance-actions insurance-actions--stacked">
        {steps[claim.status].map(next => (
          <button key={next.to} type="button" className={`btn ${next.to === 'rejected' ? 'btn--danger' : 'btn--primary'}`} onClick={() => open(next)}>{next.label}</button>
        ))}
      </div>
      {step && (
        <Modal isOpen onClose={close} title={step.label}>
          <form onSubmit={submit} noValidate>
            {problem && <div className="insurance-alert" role="alert">{problem}</div>}
            <p className="insurance-hint">Neuer Status: {claimStatusLabels[step.to]}. {step.hint}</p>
            {step.amount && <Input id="transition-amount" label={step.amount} type="number" min={0} step="0.01" inputMode="decimal" value={amount} onChange={event => setAmount(event.target.value)} />}
            <TextArea id="transition-notes" label={step.to === 'rejected' ? 'Begründung *' : 'Vermerk für den Verlauf'} rows={3} value={notes} onChange={event => setNotes(event.target.value)} />
            <div className="insurance-actions">
              <button type="button" className="btn btn--secondary" onClick={close} disabled={change.isPending}>Abbrechen</button>
              <button type="submit" className={`btn ${step.to === 'rejected' ? 'btn--danger' : 'btn--primary'}`} disabled={change.isPending}>{change.isPending ? 'Wird gespeichert…' : 'Status ändern'}</button>
            </div>
          </form>
        </Modal>
      )}
    </section>
  )
}
