import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { depositsApi } from '../../services/deposits'
import { formatMoney } from '../../services/finance'
import { quotesApi } from '../../services/invoices'
import { DEPOSIT_KIND_LABELS, type Deposit, type DepositKind, type DepositMovement } from '../../types/deposit'
import { PAYMENT_METHOD_LABELS } from '../../types/invoice'
import type { Project } from '../../types/project'
import { Card, Fact, Loaded, showDay } from '../Invoices/financeViews'
import { useDownload, useFinanceAction } from '../Invoices/useFinanceAction'
import { DepositBadge } from './DepositBadge'
import { AgreementDialog, MovementDialog, MovementReversalDialog } from './DepositDialogs'

/** Kaution des Projekts; ohne Vereinbarung der Betrag aus dem neuesten gültigen Angebot. */
async function load(projectId: string): Promise<{ deposit: Deposit | null; proposal: number }> {
  const deposit = await depositsApi.ofProject(projectId)
  if (deposit) return { deposit, proposal: 0 }
  const quotes = (await quotesApi.list({ project_id: projectId }, 1, 100)).items.filter(quote => quote.deposit > 0)
  const quote = quotes.find(row => row.status === 'accepted') ?? quotes.find(row => row.status === 'sent' || row.status === 'draft')
  return { deposit: null, proposal: quote?.deposit ?? 0 }
}

function Movements({ deposit }: { deposit: Deposit }) {
  const [reversing, setReversing] = useState<DepositMovement | null>(null)
  const receipt = useDownload('Quittung konnte nicht geladen werden')
  const plain = (movement: DepositMovement) => !movement.reversed && !movement.reverses_movement_id
  return (
    <>
      <ul className="module-history" aria-label="Buchungen der Kaution">{deposit.movements.map(movement => <li key={movement.id}>
        <strong>{`${DEPOSIT_KIND_LABELS[movement.kind]}: ${formatMoney(movement.amount)}`}</strong>
        <span>{showDay(movement.date)}{movement.method && `, ${PAYMENT_METHOD_LABELS[movement.method]}`}{movement.invoice_id && <>, <Link to={`/invoices/${movement.invoice_id}`}>{movement.invoice_number || 'Rechnung'}</Link></>}{movement.reverses_movement_id && ', Gegenbuchung'}{movement.reason && `, ${movement.reason}`}</span>
        {movement.reversed && <span>Storniert</span>}
        {plain(movement) && <div className="module-actions">
          <button type="button" className="btn btn--secondary btn--sm" disabled={receipt.isPending} onClick={() => receipt.mutate({ load: () => depositsApi.receipt(deposit.id, movement.id), name: 'Kautionsquittung.pdf' })}>Quittung</button>
          <button type="button" className="btn btn--secondary btn--sm" onClick={() => setReversing(movement)}>Stornieren</button>
        </div>}
      </li>)}</ul>
      {reversing && <MovementReversalDialog deposit={deposit} movement={reversing} onClose={() => setReversing(null)} />}
    </>
  )
}

type Dialog = DepositKind | 'agree' | 'remove' | null

function Agreed({ project, deposit, proposal }: { project: Project; deposit: Deposit | null; proposal: number }) {
  const [dialog, setDialog] = useState<Dialog>(null)
  const close = () => setDialog(null)
  const remove = useFinanceAction({ run: () => depositsApi.remove(deposit?.id ?? ''), done: 'Vereinbarung entfernt', failed: 'Vereinbarung konnte nicht entfernt werden', after: close, refresh: ['project-state'] })
  const button = (label: string, next: Dialog, style = 'secondary') => <button type="button" className={`btn btn--${style} btn--sm`} onClick={() => setDialog(next)}>{label}</button>
  return (
    <>
      {!deposit ? <>
        <p className="module-hint">{!project.customer_id ? 'Für eine Kaution braucht das Projekt zuerst einen Kunden.' : proposal > 0 ? `Im Angebot steht eine Kaution von ${formatMoney(proposal)}. Sie ist noch nicht vereinbart.` : 'Für dieses Projekt ist keine Kaution vereinbart.'}</p>
        {project.customer_id && <div className="module-actions">{button('Kaution vereinbaren', 'agree', proposal > 0 ? 'primary' : 'secondary')}</div>}
      </> : <>
        <dl className="module-facts">
          <Fact label="Status"><DepositBadge status={deposit.status} /></Fact>
          <Fact label="Vereinbart">{formatMoney(deposit.amount)}</Fact>
          {deposit.received > 0 && <Fact label="Verwahrt">{`${formatMoney(deposit.held)} von ${formatMoney(deposit.received)} erhalten`}</Fact>}
          {deposit.note && <Fact label="Vermerk">{deposit.note}</Fact>}
        </dl>
        {deposit.movements.length > 0 && <Movements deposit={deposit} />}
        {deposit.held > 0 && <p className="module-hint">Verwahrtes Geld gehört weiter dem Kunden. Erst ein Einbehalt oder eine Verrechnung macht daraus eine Einnahme.</p>}
        <div className="module-actions">
          {deposit.movements.length === 0 && button('Vereinbarung entfernen', 'remove')}
          {deposit.status !== 'settled' && button('Kaution ändern', 'agree')}
          {deposit.held > 0 && <>{button('Einbehalten', 'retained')}{button('Mit Rechnung verrechnen', 'offset')}{button('Zurückzahlen', 'returned', 'primary')}</>}
          {deposit.received < deposit.amount && deposit.status !== 'settled' && button('Eingang buchen', 'received', deposit.held > 0 ? 'secondary' : 'primary')}
        </div>
      </>}
      {dialog === 'agree' && <AgreementDialog projectId={project.id} deposit={deposit} proposal={proposal} onClose={close} />}
      {deposit && dialog && dialog !== 'agree' && dialog !== 'remove' && <MovementDialog deposit={deposit} kind={dialog} onClose={close} />}
      <ConfirmationDialog isOpen={dialog === 'remove'} title="Vereinbarung entfernen" confirmLabel="Vereinbarung entfernen" danger busy={remove.isPending} onClose={close} onConfirm={() => remove.mutate()}>
        Für dieses Projekt ist danach keine Kaution mehr vereinbart. Gebucht wurde noch nichts.
      </ConfirmationDialog>
    </>
  )
}

/** Kaution des Projekts: vereinbaren, Eingang, Rückgabe, Einbehalt und Verrechnung. */
export function DepositCard({ project }: { project: Project }) {
  const query = useQuery({ queryKey: ['finance', 'project-deposit', project.id], queryFn: () => load(project.id) })
  return <Card title="Kaution"><Loaded query={query} failed="Kaution konnte nicht geladen werden">{data => <Agreed project={project} deposit={data.deposit} proposal={data.proposal} />}</Loaded></Card>
}
