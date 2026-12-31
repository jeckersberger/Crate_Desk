import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import ErrorState from '../../../components/ErrorState/ErrorState'
import { Modal } from '../../../components/Modal/Modal'
import { SkeletonText } from '../../../components/Skeleton/SkeletonLoader'
import { StatusBadge } from '../../../components/StatusBadge/StatusBadge'
import { isStaff, loanKeys, loanService, type ActionInput, type BorrowerAction, type LenderAction } from '../../../services/loans'
import { formatDateTime, wireError } from '../../../services/moduleWire'
import { usePermissions } from '../../../services/roles'
import type { Loan, LoanDevice } from '../../../types/loan'
import { momentText } from '../../../utils/berlinTime'
import { toast } from '../../../utils/toasts'
import { BorrowerActions } from './BorrowerActions'
import { LenderActions } from './LenderActions'
import { LoanLines } from './LoanLines'
import { loanStanding } from './loanText'
import { loanWords } from './loanWords'
import './loans.scss'

const REFRESH = 15_000 // der Partner kann jederzeit antworten

const deviceState = ({ quantity, out, back, damaged }: LoanDevice) =>
  out === 0 ? 'noch nicht ausgegeben' : [out - back > 0 ? `${out - back} draußen` : 'zurück', out < quantity && `${quantity - out} noch nicht ausgegeben`, damaged > 0 && `${damaged} beschädigt`].filter(Boolean).join(', ')

function Devices({ loan }: { loan: Loan }) {
  if (!loan.devices.length) return null
  return (
    <section aria-label="Geräte" className="loan-lines">
      <h3>Geräte</h3>
      <div className="module-table-wrap">
        <table className="module-table loan-table">
          <thead><tr><th>Gerät</th><th>Codes des Verleihers</th><th className="is-number">Menge</th><th>Stand</th></tr></thead>
          <tbody>{loan.devices.map(device => (
            <tr key={device.id}>
              <td>{device.name}</td>
              <td data-label="Codes">{device.barcode || '—'}{device.serial_number && <small>Seriennummer {device.serial_number}</small>}</td>
              <td className="is-number" data-label="Menge">{device.quantity} {device.unit}</td>
              <td data-label="Stand" className={device.damaged ? 'is-warning' : undefined}>{deviceState(device)}</td>
            </tr>
          ))}</tbody>
        </table>
      </div>
    </section>
  )
}

/** Eine Leihe aus Sicht der eigenen Firma, egal ob sie verleiht oder leiht. */
export function LoanDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const client = useQueryClient(), { manage, write } = usePermissions()
  const [problem, setProblem] = useState('')
  const query = useQuery({ queryKey: loanKeys.loan(id), queryFn: () => loanService.get(id), refetchInterval: REFRESH })
  const loan = query.data, lends = loan?.role === 'lender'
  const staff = !!loan && isStaff(loan.wish ?? loan.terms), words = loanWords(staff)
  const checks = !!loan && !staff && lends && manage && loan.status === 'requested' && !!loan.wish && !loan.project_id
  const free = useQuery({ queryKey: loanKeys.check(id, loan?.revision ?? 0), queryFn: () => loanService.check(id), enabled: checks, retry: false })
  const change = useMutation({
    mutationFn: ({ action, input }: { action: LenderAction | BorrowerAction; input?: ActionInput }) => loanService.act(loan!, action, input),
    onMutate: () => setProblem(''),
    onSuccess: async saved => {
      client.setQueryData(loanKeys.loan(id), saved)
      toast.success(`${words.title}: ${loanStanding(saved).label}`, saved.partner_name)
      await client.invalidateQueries({ queryKey: ['federation'] })
      void client.invalidateQueries({ queryKey: ['project-equipment'] })
      if (staff) for (const key of ['crew', 'tasks']) void client.invalidateQueries({ queryKey: [key] })
    },
    onError: async error => {
      setProblem(wireError(error))
      // Ein Teil kann schon geschehen sein, etwa das Projekt: den Stand vom Server zeigen.
      await client.invalidateQueries({ queryKey: ['federation', 'loan', id] })
    },
  })
  const act = (action: LenderAction | BorrowerAction, input?: ActionInput) => change.mutate({ action, input })
  const state = loan && loanStanding(loan)
  // Bis zur Zusage sind Wunsch und Stand dasselbe; danach zeigt der Wunsch nur die Änderung.
  const asked = loan?.wish && loan.status !== 'requested' ? loan.wish : null

  return (
    <Modal isOpen onClose={change.isPending ? () => undefined : onClose} title={!loan ? 'Leihe' : (lends ? words.lent : words.borrowed)(loan.partner_name)} size="lg">
      <div className="module-ui loan-detail">
        {query.isPending && <SkeletonText lines={6} />}
        {query.error && !loan && <ErrorState compact title="Der Vorgang konnte nicht geladen werden" description={wireError(query.error)} onRetry={() => void query.refetch()} />}
        {loan && state && <>
          <div className="module-head">
            <StatusBadge status={state.badge} label={state.label} />
            {loan.project_id && <Link to={`/projects/${loan.project_id}?tab=${words.tab}`}>{loan.project_name ? `Projekt „${loan.project_name}“` : 'Projekt öffnen'}</Link>}
          </div>
          {loan.undelivered && <p className="module-hint" role="status">Der Partner ist gerade nicht erreichbar. CrateDesk sendet die letzte Nachricht automatisch, sobald er wieder da ist.</p>}
          {!loan.undelivered && loan.pending && <p className="module-hint" role="status">{loan.pending === 'withdraw' ? words.withdrawn : 'Ihre letzte Nachricht ist verschickt.'} Die Antwort des Partners steht noch aus.</p>}
          {loan.notes.length > 0 && <div className="module-alert"><strong>Bitte klären:</strong><ul>{loan.notes.map(note => <li key={note}>{note}</li>)}</ul></div>}
          {loan.message && <blockquote className="module-text">{loan.message}</blockquote>}
          {loan.brought_back_at && loan.status !== 'closed' && <p role="status">{lends ? `Der Partner meldet: zurückgebracht am ${momentText(loan.brought_back_at)}. Bitte die Rücknahme buchen.` : `Sie haben gemeldet: zurückgebracht am ${momentText(loan.brought_back_at)}. Der Verleiher bucht die Rücknahme.`}</p>}

          <LoanLines title={loan.status === 'requested' ? lends ? 'Angefragt' : 'Ihre Anfrage' : 'Vereinbart'} terms={loan.status === 'requested' && loan.wish ? loan.wish : loan.terms} free={checks ? free.data : undefined} />
          {checks && free.error && <p className="module-alert" role="alert">Die Verfügbarkeit ließ sich nicht prüfen. {wireError(free.error)}</p>}
          {asked && <LoanLines title={lends ? 'Gewünschte Änderung' : 'Ihre gewünschte Änderung'} terms={asked} before={loan.terms} />}
          {loan.proposal && <LoanLines title={lends ? 'Ihr Vorschlag' : words.proposal} terms={loan.proposal} before={loan.wish ?? loan.terms} />}
          {loan.answer && <p className="module-text"><strong>{lends ? 'Ihre letzte Nachricht: ' : words.answer}</strong>{loan.answer}</p>}

          {problem && <p className="module-alert" role="alert">{problem}</p>}
          {/* Der Schlüssel verwirft offene Eingaben, sobald sich der Stand geändert hat. */}
          {lends ? manage && <LenderActions key={loan.revision} loan={loan} busy={change.isPending} onAct={act} />
            : <BorrowerActions key={loan.revision} loan={loan} busy={change.isPending} manage={manage} write={write} onAct={act} />}
          <Devices loan={loan} />
          <h3>Verlauf</h3>
          <ol className="module-history" aria-label="Verlauf">
            {loan.events.map(event => <li key={event.created_at + event.text}><strong>{event.text}</strong>{event.note && <p className="module-text">{event.note}</p>}
              <span>{formatDateTime(event.created_at)}{event.actor_name && ` · ${event.actor_name}`}</span></li>)}
          </ol>
        </>}
      </div>
    </Modal>
  )
}
