import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { TextArea } from '../../../components/Form/TextArea'
import { isStaff, lendingService, loanKeys, type ActionInput, type LenderAction } from '../../../services/loans'
import type { Loan } from '../../../types/loan'
import type { CustomerRef } from '../../../types/projectCreation'
import { CrewPicker, useStaffing } from './CrewPicker'
import { loanWords } from './loanWords'
import { PartnerCustomer } from './PartnerCustomer'
import { TermsEditor } from './TermsEditor'

interface ActionsProps<A> { loan: Loan; busy: boolean; onAct: (action: A, input?: ActionInput) => void }

/** Was der Verleiher tun kann. Nichts wird ohne Klick zugesagt. */
export function LenderActions({ loan, busy, onAct }: ActionsProps<LenderAction>) {
  const [note, setNote] = useState(''), [editing, setEditing] = useState(false), [customer, setCustomer] = useState<CustomerRef | null>(null)
  const { wish, proposal, status } = loan, fresh = status === 'requested'
  const staff = isStaff(wish ?? loan.terms), words = loanWords(staff)
  const terms = useQuery({ queryKey: loanKeys.terms(loan.partner_id), queryFn: () => lendingService.terms(loan.partner_id), enabled: fresh && !loan.project_id })
  const unlinked = fresh && !loan.project_id && terms.data?.customer_id === null
  const unpriced = !!wish && wish.lines.some(line => line.price === null || line.price !== line.seen)
  const issued = loan.devices.some(device => device.out > 0)
  const reserved = !!(loan.project_id || loan.quote_id)
  // Vor der Zusage für den Wunsch, danach für das Vereinbarte.
  const confirming = !!wish && !proposal && !unpriced, assigning = staff && (confirming || !wish && status === 'confirmed')
  const staffing = useStaffing(loan, wish ?? loan.terms, assigning)
  const act = (action: LenderAction, extra?: ActionInput) => onAct(action, { note, ...extra })

  if (editing && wish) return <TermsEditor loan={loan} base={wish} busy={busy} onCancel={() => setEditing(false)} onSend={input => onAct('propose', input)} />
  const canCancel = status === 'confirmed' && !issued && !(staff && Date.parse(loan.terms.from) <= Date.now()), canRelease = reserved && (fresh || status === 'withdrawn')
  if (!wish && !canCancel && !canRelease && !assigning) return null
  return (
    <section className="loan-actions" aria-label="Was möchten Sie tun?">
      {wish && !proposal && unlinked && <>
        <p className="module-hint">Welcher Kunde ist {loan.partner_name} bei Ihnen? Auf ihn laufen Angebot und Rechnung. CrateDesk merkt sich die Auswahl.</p>
        <PartnerCustomer partnerName={loan.partner_name} value={customer} onChange={setCustomer} />
      </>}
      {proposal ? <p className="module-hint">Ihr Vorschlag ist beim Partner. Er muss ihn annehmen, erst dann können Sie zusagen.</p>
        : unpriced ? <p className="module-hint">Der Partner kennt den Preis noch nicht. Bitte nennen Sie ihn über „Preis nennen oder ändern“.</p>
        : wish && <p className="module-hint">{fresh ? words.confirmNew : words.confirmChange}</p>}
      {canRelease && <p className="module-hint">{status === 'withdrawn' ? words.unused : words.leftover} {words.releaseHint}</p>}
      {assigning && <CrewPicker loan={loan} staffing={staffing} disabled={busy} />}
      {(wish || canCancel) && status !== 'withdrawn' && <TextArea label="Nachricht an den Partner (freiwillig)" rows={2} maxLength={2000} value={note} disabled={busy} onChange={event => setNote(event.target.value)} />}
      <div className="module-actions">
        {canRelease && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => act('release')}>{words.release}</button>}
        {canCancel && <button type="button" className="btn btn--danger" disabled={busy} onClick={() => act('cancel')}>Zusage zurücknehmen</button>}
        {wish && <button type="button" className={`btn btn--${fresh ? 'danger' : 'secondary'}`} disabled={busy} onClick={() => act('decline')}>{fresh ? 'Ablehnen' : 'Änderung ablehnen'}</button>}
        {wish && !(fresh && reserved) && <button type="button" className={`btn btn--${unpriced && !proposal ? 'primary' : 'secondary'}`} disabled={busy} onClick={() => setEditing(true)}>{unpriced ? 'Preis nennen oder ändern' : 'Änderung vorschlagen'}</button>}
        {wish && !proposal && !unpriced && <button type="button" className="btn btn--primary" disabled={busy || terms.isFetching && fresh || unlinked && !customer} onClick={() => act('confirm', { customer_id: customer?.id, ...(staff && staffing.people ? { crew: staffing.crew } : {}) })}>
          {busy ? 'Bitte warten…' : fresh && reserved ? 'Erneut zusagen' : 'Zusagen'}</button>}
        {assigning && !confirming && <button type="button" className="btn btn--primary" disabled={busy || !staffing.changed} onClick={() => onAct('crew', { crew: staffing.crew })}>{busy ? 'Bitte warten…' : 'Einteilung speichern'}</button>}
      </div>
    </section>
  )
}
