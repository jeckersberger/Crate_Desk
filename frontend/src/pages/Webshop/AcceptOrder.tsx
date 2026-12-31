import { useState, type ReactNode } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { SearchPicker } from '../../components/SearchPicker/SearchPicker'
import { TextArea } from '../../components/Form/TextArea'
import { wireError } from '../../services/moduleWire'
import { searchCustomers } from '../../services/projects'
import { shopStaffApi, shopStaffKey, shortageOf, type AcceptRequest, type ShopOrderDetail, type Shortage } from '../../services/shopStaff'
import type { CustomerRef } from '../../types/projectCreation'
import { toast } from '../../utils/toasts'
import { Card } from '../Invoices/financeViews'
import { ShortageList } from './ShopOrderPage'

interface AcceptOrderProps { order: ShopOrderDetail; onDone: (order: ShopOrderDetail, shortages: Shortage[]) => void; reject: ReactNode }

/** Aus der Bestellung wird ein Angebot oder gleich ein Projekt. Jeder Klick macht dort weiter, wo der letzte aufhörte. */
export function AcceptOrder({ order, onDone, reject }: AcceptOrderProps) {
  const client = useQueryClient()
  // Gleiche E-Mail heißt nicht gleicher Kunde: Die Auswahl bleibt beim Menschen.
  const [choice, setChoice] = useState(''), [other, setOther] = useState<CustomerRef | null>(null), [message, setMessage] = useState('')
  const known = !!order.customer_id, quoted = !!order.quote_id, priced = quoted || order.items.every(item => item.unit_price_net !== null)
  const customer = known ? {} : choice === 'new' ? { new_customer: true } : choice === 'other' ? other && { customer_id: other.id } : choice ? { customer_id: choice } : null
  const accept = useMutation({
    mutationFn: (request: Pick<AcceptRequest, 'action' | 'allow_shortage'>) => shopStaffApi.accept(order.id, { ...request, ...customer, message: request.action === 'confirm' ? message : '' }),
    onSuccess: ({ order: next, shortages }, { action }) => { toast.success(action === 'quote' ? `Angebot ${next.quote_number} ist angelegt` : 'Bestellung bestätigt'); onDone(next, shortages) },
    // Ein Teil kann schon geschehen sein: den Stand vom Server zeigen.
    onError: () => { void client.invalidateQueries({ queryKey: shopStaffKey }) },
  })
  const missing = shortageOf(accept.error), busy = accept.isPending
  return (
    <Card title="Annehmen oder ablehnen">
      {order.status === 'confirming' && <p className="module-alert">Die Bestätigung wurde unterbrochen. Bitte noch einmal auf „Direkt bestätigen“ klicken; es entsteht nichts doppelt.</p>}
      {!known && <fieldset className="webshop-choice" disabled={busy}>
        <legend>Welcher Kunde ist das?</legend>
        {order.matches.map(match => <label key={match.id}><input type="radio" name="customer" checked={choice === match.id} onChange={() => setChoice(match.id)} /><span>{match.company_name}<small>Gleiche E-Mail-Adresse{[match.customer_number, `${match.zip} ${match.city}`.trim()].filter(Boolean).map(part => ` · ${part}`)}</small></span></label>)}
        <label><input type="radio" name="customer" checked={choice === 'new'} onChange={() => setChoice('new')} /><span>Neuen Kunden anlegen<small>mit den Angaben aus der Bestellung</small></span></label>
        <label><input type="radio" name="customer" checked={choice === 'other'} onChange={() => setChoice('other')} /><span>Anderer Kunde aus den Kontakten<small>Seine Stammdaten bleiben, wie sie sind.</small></span></label>
        {choice === 'other' && <SearchPicker id="shop-customer" label="Kunde" value={other} onChange={setOther} source={['customer-select', 'webshop']} search={searchCustomers} />}
      </fieldset>}
      <TextArea label="Nachricht zur Bestätigung (freiwillig)" rows={2} maxLength={4000} value={message} disabled={busy} onChange={event => setMessage(event.target.value)} helperText="Der Kunde sieht sie auf seiner Statusseite und in der E-Mail." />
      {missing ? <div className="module-alert" role="alert">
        <p>Im gewünschten Zeitraum fehlt:</p><ShortageList shortages={missing} />
        <p>Sie können trotzdem bestätigen und das Fehlende selbst beschaffen.</p>
        <button type="button" className="btn btn--danger" disabled={busy || !customer} onClick={() => accept.mutate({ action: 'confirm', allow_shortage: true })}>Trotzdem bestätigen</button>
      </div> : accept.error && <p className="module-alert" role="alert">{wireError(accept.error)}</p>}
      <p className="module-hint">{quoted ? `Das Angebot ${order.quote_number} ist angelegt. Prüfen und verschicken Sie es dort. Sobald der Kunde zusagt, klicken Sie hier auf „Direkt bestätigen“: Dann gilt es als angenommen, und das Projekt mit den Reservierungen entsteht. Projekte, die schon aus dem Angebot angelegt sind, werden übernommen.`
        : priced ? '„Angebot erstellen“ legt einen Entwurf an, den Sie prüfen und verschicken. „Direkt bestätigen“ sagt dem Kunden sofort zu und legt das Projekt mit den Reservierungen an.' : 'Für mindestens eine Position fehlt der Preis. Erstellen Sie zuerst das Angebot und tragen Sie ihn dort ein.'}</p>
      <div className="module-actions">
        {reject}
        {!quoted && <button type="button" className="btn btn--secondary" disabled={busy || !customer} onClick={() => accept.mutate({ action: 'quote' })}>Angebot erstellen</button>}
        <button type="button" className="btn btn--primary" disabled={busy || !customer || !priced} onClick={() => accept.mutate({ action: 'confirm' })}>{busy ? 'Wird bearbeitet…' : 'Direkt bestätigen'}</button>
      </div>
    </Card>
  )
}
