import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { formatMoney } from '../../services/finance'
import { dunningApi } from '../../services/invoices'
import { formatDateTime } from '../../services/moduleWire'
import { DUNNING_LEVEL_LABELS, DUNNING_STATUS_LABELS, type DunningDelivery, type DunningEntry } from '../../types/invoice'
import { Card, Loaded } from './financeViews'
import { useDownload, useFinanceAction } from './useFinanceAction'

/** Knöpfe zu einer einzelnen Mahnung: Schreiben laden, versenden oder verwerfen. */
export function DunningEntryActions({ entry, email, manage }: { entry: DunningEntry; email: string; manage: boolean }) {
  const download = useDownload('Mahnschreiben konnte nicht geladen werden')
  const send = useFinanceAction({ run: (delivery: DunningDelivery) => dunningApi.send(entry.id, delivery), done: sent => sent.delivery === 'email' ? `Mahnung an ${sent.sent_to} gesendet` : 'Mahnung als versendet vermerkt', failed: 'Mahnung konnte nicht versendet werden' })
  const cancel = useFinanceAction({ run: () => dunningApi.cancel(entry.id), done: 'Mahnung verworfen', failed: 'Mahnung konnte nicht verworfen werden' })
  const busy = send.isPending || cancel.isPending, pending = manage && entry.status === 'pending'
  return (
    <div className="module-actions">
      <button type="button" className="btn btn--secondary btn--sm" disabled={download.isPending} onClick={() => download.mutate({ load: () => dunningApi.pdf(entry.id), name: 'Mahnung.pdf' })}>PDF</button>
      {pending && email && <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={() => send.mutate('email')}>Per E-Mail senden</button>}
      {pending && <button type="button" className="btn btn--secondary btn--sm" disabled={busy} onClick={() => send.mutate('manual')}>Als versendet vermerken</button>}
      {pending && <button type="button" className="btn btn--secondary btn--sm" disabled={busy} onClick={() => cancel.mutate()}>Verwerfen</button>}
    </div>
  )
}

export function DunningDialog({ invoiceId, title, email, onClose }: { invoiceId: string; title: string; email: string; onClose: () => void }) {
  const [notes, setNotes] = useState('')
  const create = useFinanceAction({
    run: (delivery: DunningDelivery) => dunningApi.create(invoiceId, notes.trim(), delivery),
    done: entry => `${DUNNING_LEVEL_LABELS[entry.level]} ${entry.delivery === 'email' ? 'per E-Mail gesendet' : 'erstellt'}`, failed: 'Mahnung konnte nicht erstellt werden', after: onClose,
  })
  return (
    <Modal isOpen onClose={create.isPending ? () => undefined : onClose} title={`Mahnen: ${title}`}>
      <div className="module-ui">
        <p>Die nächste Mahnstufe und ihre Gebühr ergeben sich aus den bisherigen Mahnungen und den Mahneinstellungen. Das Schreiben liegt danach als PDF bei der Rechnung.</p>
        <TextArea id="dunning-notes" label="Zusätzlicher Text im Schreiben" rows={3} maxLength={500} value={notes} onChange={event => setNotes(event.target.value)} />
        {!email && <p className="module-hint">Beim Kunden ist keine E-Mail-Adresse hinterlegt. Das Schreiben kann als PDF gedruckt werden.</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={create.isPending} onClick={() => create.mutate('manual')}>Erstellen und selbst versenden</button>
          {email && <button type="button" className="btn btn--primary" disabled={create.isPending} onClick={() => create.mutate('email')}>An {email} senden</button>}
        </div>
      </div>
    </Modal>
  )
}

export function DunningSection({ invoiceId, title, email, overdue, manage }: { invoiceId: string; title: string; email: string; overdue: boolean; manage: boolean }) {
  const [open, setOpen] = useState(false)
  const entries = useQuery({ queryKey: ['finance', 'dunning', invoiceId], queryFn: () => dunningApi.entries(invoiceId) })
  return (
    <Card title="Mahnungen" actions={manage && overdue && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setOpen(true)}>Mahnen</button>}>
      <Loaded query={entries} failed="Mahnungen konnten nicht geladen werden">
        {data => data.length === 0 ? <p className="module-hint">{overdue ? 'Die Rechnung ist überfällig, aber noch nicht gemahnt.' : 'Keine Mahnungen.'}</p> : (
          <ul className="module-history">
            {data.map(entry => (
              <li key={entry.id}>
                <strong>{DUNNING_LEVEL_LABELS[entry.level]}{entry.fee_cents > 0 && `, Gebühr ${formatMoney(entry.fee_cents)}`}</strong>
                <span>{DUNNING_STATUS_LABELS[entry.status]}{entry.sent_at ? ` am ${formatDateTime(entry.sent_at)}${entry.sent_to ? ` an ${entry.sent_to}` : ''}` : `, erstellt ${formatDateTime(entry.created_at)}`}</span>
                {entry.notes && <span className="module-text">{entry.notes}</span>}
                <DunningEntryActions entry={entry} email={email} manage={manage} />
              </li>
            ))}
          </ul>
        )}
      </Loaded>
      {open && <DunningDialog invoiceId={invoiceId} title={title} email={email} onClose={() => setOpen(false)} />}
    </Card>
  )
}
