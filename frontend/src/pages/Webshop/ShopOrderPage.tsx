import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import { TextArea } from '../../components/Form/TextArea'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { formatMoney, formatPercent } from '../../services/finance'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { FULFILMENTS, SHOP_MODES } from '../../services/shop'
import { shopStaffApi, shopStaffKey, type ShopOrderDetail, type Shortage } from '../../services/shopStaff'
import { spanText } from '../../utils/berlinTime'
import { toast } from '../../utils/toasts'
import { Card, Fact, Loaded } from '../Invoices/financeViews'
import { contents } from '../Shop/shopText'
import { AcceptOrder } from './AcceptOrder'
import { OrderBadge } from './ShopOrdersPage'

const ongoing = (order: ShopOrderDetail) => order.status === 'open' || order.status === 'quoted' || order.status === 'confirming'

export function ShortageList({ shortages }: { shortages: Shortage[] }) {
  return <ul>{shortages.map((item, index) => <li key={index}>{item.missing} × {item.name}{item.message && ` – ${item.message}`}</li>)}</ul>
}

function Positions({ order }: { order: ShopOrderDetail }) {
  return (
    <Card title="Positionen">
      <div className="module-table-wrap"><table className="module-table">
        <thead><tr><th>Artikel</th><th className="is-number">Menge</th><th className="is-number">Einzelpreis netto</th>{ongoing(order) && <th>Im Zeitraum frei</th>}</tr></thead>
        <tbody>{order.items.map((item, index) => {
          const stock = order.stock[index]
          return <tr key={`${item.kind}:${item.id}`}>
            <td>{item.name}{item.included.length > 0 && <small>{`Enthalten je ${item.unit}:`} {contents(item.included)}</small>}</td>
            <td className="is-number">{item.quantity} {item.unit}</td>
            <td className="is-number">{item.unit_price_net === null ? 'Preis fehlt' : formatMoney(item.unit_price_net)}</td>
            {ongoing(order) && <td>{!stock ? '—' : stock.gone ? <span className="is-warning">gibt es nicht mehr</span> : stock.available >= stock.quantity ? 'alles frei' : <span className="is-warning">{stock.available} von {stock.quantity}{stock.missing.length > 0 && <small>Es fehlt: {contents(stock.missing)}</small>}</span>}</td>}
          </tr>
        })}
          {order.delivery_net !== null && <tr><td>Lieferung{order.delivery_km !== null && <small>{order.delivery_km} km einfache Strecke</small>}</td><td className="is-number">1</td><td className="is-number">{order.delivery_net ? formatMoney(order.delivery_net) : 'kostenlos'}</td>{ongoing(order) && <td>—</td>}</tr>}
        </tbody>
      </table></div>
      {ongoing(order) && order.stock_error && <p className="module-hint">{order.stock_error}</p>}
      {ongoing(order) && order.project_id && <p className="module-hint">Das Projekt ist schon angelegt; was frei ist, steht dort.</p>}
      <dl className="finance-totals" aria-label="Summen">
        <div><dt>Netto</dt><dd>{formatMoney(order.total_net)}</dd></div>
        {order.kleinunternehmer ? <div><dt>Keine USt. (§ 19 UStG)</dt><dd>—</dd></div> : <div><dt>USt. {formatPercent(order.vat_rate)}</dt><dd>{formatMoney(order.total_vat)}</dd></div>}
        <div className="is-sum"><dt>Gesamt</dt><dd>{formatMoney(order.total_gross)}</dd></div>
      </dl>
      {order.fulfilment === 'delivery' && order.delivery_net === null && <p className="module-hint">Die Lieferkosten sind noch offen. Wollen Sie welche berechnen, erstellen Sie zuerst ein Angebot und ergänzen Sie sie dort.</p>}
      {!order.prices_shown && <p className="module-hint">Der Kunde hat keine Preise gesehen.</p>}
    </Card>
  )
}

function Note({ order }: { order: ShopOrderDetail }) {
  const client = useQueryClient(), [note, setNote] = useState(order.internal_note)
  const save = useMutation({ mutationFn: () => shopStaffApi.saveNote(order.id, note), onSuccess: () => client.invalidateQueries({ queryKey: shopStaffKey }) })
  return (
    <Card title="Interne Notiz" actions={<button type="button" className="btn btn--secondary btn--sm" disabled={save.isPending || note === order.internal_note} onClick={() => save.mutate()}>{save.isPending ? 'Wird gespeichert…' : 'Notiz speichern'}</button>}>
      <TextArea label="Nur für Ihre Firma sichtbar" rows={3} maxLength={4000} value={note} onChange={event => setNote(event.target.value)} />
      {save.error && <p className="module-alert" role="alert">{wireError(save.error)}</p>}
    </Card>
  )
}

function Reject({ order, onDone }: { order: ShopOrderDetail; onDone: (order: ShopOrderDetail) => void }) {
  const [open, setOpen] = useState(false), [message, setMessage] = useState('')
  const reject = useMutation({ mutationFn: () => shopStaffApi.reject(order.id, message), onSuccess: result => { setOpen(false); toast.success('Bestellung abgelehnt'); onDone(result) } })
  return <>
    <button type="button" className="btn btn--secondary" onClick={() => setOpen(true)}>Ablehnen</button>
    <ConfirmationDialog isOpen={open} title={`${order.number} ablehnen?`} confirmLabel="Ablehnen" danger busy={reject.isPending} onConfirm={() => reject.mutate()} onClose={() => setOpen(false)}>
      <p>Der Kunde sieht die Absage auf seiner Statusseite und bekommt eine E-Mail, falls Ihr Versand eingerichtet ist.</p>
      <TextArea label="Nachricht an den Kunden (freiwillig)" rows={4} maxLength={4000} value={message} onChange={event => setMessage(event.target.value)} />
      {reject.error && <p role="alert">{wireError(reject.error)}</p>}
    </ConfirmationDialog>
  </>
}

function OrderView({ order }: { order: ShopOrderDetail }) {
  const client = useQueryClient(), [shortages, setShortages] = useState<Shortage[]>([])
  const show = (next: ShopOrderDetail) => {
    client.setQueryData([...shopStaffKey, 'order', order.id], next)
    void client.invalidateQueries({ queryKey: [...shopStaffKey, 'orders'] })
  }
  const address = (street: string, zip: string, city: string) => [street, `${zip} ${city}`.trim()].filter(Boolean).join(', ')
  return <>
    <div className="module-head">
      <div><h2>{SHOP_MODES[order.mode]} {order.number} <OrderBadge status={order.status} /></h2><p className="module-hint">Eingegangen am {formatDateTime(order.created_at)}</p></div>
      <div className="module-actions">
        {order.quote_id && <Link className="btn btn--secondary" to={`/quotes/${order.quote_id}`}>Angebot {order.quote_number} öffnen</Link>}
        {order.project_id && <Link className="btn btn--primary" to={`/projects/${order.project_id}`}>Projekt öffnen</Link>}
      </div>
    </div>
    {shortages.length > 0 && <div className="module-alert" role="alert"><p>Das Projekt ist angelegt, aber nicht alles ließ sich reservieren:</p><ShortageList shortages={shortages} /></div>}
    {(order.status === 'rejected' || order.status === 'cancelled') && order.quote_id && <p className="module-alert">Zu dieser Bestellung gibt es noch das Angebot {order.quote_number}. Bitte löschen oder stornieren Sie es, falls es nicht mehr gebraucht wird.</p>}
    <div className="finance-columns">
      <div>
        <Positions order={order} />
        {ongoing(order) && <AcceptOrder order={order} onDone={(next, missing) => { show(next); setShortages(missing) }} reject={!order.project_id && <Reject order={order} onDone={show} />} />}
        {order.message && <Card title="Nachricht an den Kunden"><p className="module-text">{order.message}</p></Card>}
      </div>
      <div>
        <Card title="Kunde">
          {order.anonymized_at ? <p className="module-hint">Die Aufbewahrungsfrist ist abgelaufen. Name und Kontaktdaten wurden entfernt.</p> : <dl className="module-facts">
            <Fact label="Name">{order.name}</Fact>{order.company && <Fact label="Firma">{order.company}</Fact>}
            <Fact label="E-Mail"><a href={`mailto:${order.email}`}>{order.email}</a></Fact><Fact label="Telefon"><a href={`tel:${order.phone.replace(/[^\d+]/g, '')}`}>{order.phone}</a></Fact>
            <Fact label="Anschrift">{address(order.street, order.zip, order.city)}{order.country !== 'DE' && `, ${order.country}`}</Fact>
          </dl>}
          {order.customer_id && <Link to={`/contacts/${order.customer_id}`}>Kontakt öffnen</Link>}
        </Card>
        <Card title="Wunsch">
          <dl className="module-facts">
            <Fact label="Zeitraum">{spanText(order.starts_at, order.ends_at)}</Fact><Fact label="Miettage">{order.days}</Fact>
            <Fact label="Übergabe">{FULFILMENTS[order.fulfilment]}</Fact>{order.fulfilment === 'delivery' && !order.anonymized_at && <Fact label="Lieferadresse">{address(order.delivery_street, order.delivery_zip, order.delivery_city)}</Fact>}
          </dl>
          {order.remark && <div><strong>Bemerkung</strong><p className="module-text">{order.remark}</p></div>}
          {order.terms_accepted_at && <details><summary>Mietbedingungen zugestimmt am {formatDateTime(order.terms_accepted_at)}</summary><p className="module-text">{order.terms_text}</p></details>}
        </Card>
        <Note key={order.internal_note} order={order} />
      </div>
    </div>
  </>
}

export default function ShopOrderPage() {
  const { id = '' } = useParams()
  const order = useQuery({ queryKey: [...shopStaffKey, 'order', id], queryFn: () => shopStaffApi.order(id), staleTime: 0 })
  return <><Link to="/webshop">← Alle Bestellungen</Link><Loaded query={order} failed="Die Bestellung konnte nicht geladen werden">{data => <OrderView key={data.id} order={data} />}</Loaded></>
}
