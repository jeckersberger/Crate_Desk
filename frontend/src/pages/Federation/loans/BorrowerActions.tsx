import { useState } from 'react'
import { TextArea } from '../../../components/Form/TextArea'
import { isStaff, type ActionInput, type BorrowerAction } from '../../../services/loans'
import type { Loan } from '../../../types/loan'
import { loanWords } from './loanWords'
import { TermsEditor } from './TermsEditor'

const CLOSED = ['closed', 'declined', 'withdrawn']

/** Was der Leihende tun kann. „Zurückgebracht“ darf auch, wer die Geräte fährt. */
export function BorrowerActions({ loan, busy, manage, write, onAct }: { loan: Loan; busy: boolean; manage: boolean; write: boolean; onAct: (action: BorrowerAction, input?: ActionInput) => void }) {
  const [note, setNote] = useState(''), [editing, setEditing] = useState(false)
  const issued = loan.devices.some(device => device.out > 0), fetched = issued && !loan.brought_back_at
  const staff = isStaff(loan.wish ?? loan.terms), words = loanWords(staff)
  const begun = staff && loan.status === 'confirmed' && Date.parse(loan.terms.from) <= Date.now()
  if (CLOSED.includes(loan.status) || loan.pending === 'withdraw' || !(manage || write && issued)) return null
  if (editing) return <TermsEditor loan={loan} base={loan.wish ?? loan.terms} busy={busy} onCancel={() => setEditing(false)} onSend={input => onAct('change', input)} />
  if (begun && loan.connected && !loan.proposal) return <p className="module-hint">Der Einsatz hat schon begonnen. Änderungen klären Sie bitte direkt mit {loan.partner_name}.</p>
  const act = (action: BorrowerAction) => onAct(action, { note })
  return (
    <section className="loan-actions" aria-label="Was möchten Sie tun?">
      {loan.proposal && <p className="module-hint">{words.offered}</p>}
      {!loan.connected && manage && <p className="module-alert">{words.cutOff(loan.partner_name)}</p>}
      <TextArea label={`${words.toLender} (freiwillig)`} rows={2} maxLength={2000} value={note} disabled={busy} onChange={event => setNote(event.target.value)} />
      <div className="module-actions">
        {manage && !loan.connected && <button type="button" className="btn btn--danger" disabled={busy} onClick={() => act('end')}>{words.end}</button>}
        {loan.connected && manage && <>
          {!issued && !begun && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => act('withdraw')}>Zurückziehen</button>}
          {!begun && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => setEditing(true)}>{loan.proposal ? 'Etwas anderes anfragen' : staff ? 'Anfrage ändern' : 'Zeitraum oder Menge ändern'}</button>}
          {loan.proposal && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => act('refuse')}>Vorschlag ablehnen</button>}
          {loan.proposal && <button type="button" className="btn btn--primary" disabled={busy} onClick={() => act('agree')}>Vorschlag annehmen</button>}
        </>}
        {loan.connected && fetched && <button type="button" className="btn btn--primary" disabled={busy} onClick={() => act('brought_back')}>Geräte zurückgebracht</button>}
      </div>
    </section>
  )
}
