import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useLocation } from 'react-router-dom'
import { formatDateTime } from '../../services/moduleWire'
import { shopApi, shopError, shopFailure, FULFILMENTS, SHOP_STATES, type ShopInfo, type ShopStatus } from '../../services/shop'
import { copyText } from '../../utils/copyText'
import { spanText } from '../../utils/berlinTime'
import { openDelivery, retryShop, Summary, Totals } from './ShopParts'

function stateText(order: ShopStatus, company: string): string {
  switch (order.status) {
    case 'received': return order.mode === 'order' ? `Ihre Bestellung ist eingegangen. Der Mietvertrag kommt erst zustande, wenn ${company} sie bestätigt.` : `Ihre Anfrage ist eingegangen. ${company} meldet sich bei Ihnen. Noch ist nichts verbindlich vereinbart.`
    case 'confirmed': return `${company} hat ${order.mode === 'order' ? 'Ihre Bestellung' : 'Ihre Anfrage'} bestätigt.`
    case 'rejected': return `${company} kann Ihren Wunsch leider nicht erfüllen.`
    case 'cancelled': return 'Sie haben zurückgezogen. Es ist nichts mehr zu tun.'
  }
}

function StatusLink() {
  const [copied, setCopied] = useState('')
  return <div className="shop-link">
    <p>Speichern Sie den Link zu dieser Seite. Nur damit sehen Sie später, wie es weitergeht. Geben Sie ihn nicht weiter: Wer ihn hat, kann die Bestellung zurückziehen.</p>
    <button type="button" className="btn btn--secondary" onClick={async () => setCopied(await copyText(window.location.href) ? 'Der Link ist kopiert.' : 'Das Kopieren hat nicht geklappt. Bitte den Link aus der Adresszeile kopieren.')}>Link kopieren</button>
    <span role="status">{copied}</span>
  </div>
}

export default function ShopStatusPage({ info }: { info: ShopInfo }) {
  const { hash, state } = useLocation(), token = hash.slice(1), client = useQueryClient()
  const fresh = !!state && typeof state === 'object' && 'fresh' in state
  const [asking, setAsking] = useState(false)
  const { data: order, error, isPending, refetch } = useQuery({ queryKey: ['shop', 'order', token], queryFn: () => shopApi.status(token), enabled: !!token, staleTime: 0, refetchOnWindowFocus: true, retry: retryShop })
  const withdraw = useMutation({
    mutationFn: () => shopApi.withdraw(token),
    onSuccess: status => { client.setQueryData(['shop', 'order', token], status); setAsking(false) },
    onError: () => void refetch(),
  })
  if (!token || shopFailure(error).status === 404) return <div className="shop-card"><h1>Bestellung nicht gefunden</h1><p>Der Link ist unvollständig oder nicht mehr gültig. Bitte öffnen Sie ihn noch einmal vollständig oder melden Sie sich bei uns: {[info.company.phone, info.company.email].filter(Boolean).join(', ')}</p></div>
  if (isPending) return <p role="status">Wird geladen…</p>
  if (!order) return <div className="shop-alert" role="alert">{shopError(error)} <button type="button" onClick={() => void refetch()}>Erneut versuchen</button></div>
  const ordered = order.mode === 'order'
  return (
    <article className="shop-card">
      {fresh && order.status === 'received' && <p className="shop-done" role="status">{ordered ? 'Vielen Dank! Ihre Bestellung wurde übermittelt.' : 'Vielen Dank! Ihre Anfrage wurde übermittelt.'}</p>}
      <div className="shop-status-head"><h1>{ordered ? `Bestellung ${order.number}` : `Anfrage ${order.number}`}</h1><span className={`shop-state shop-state--${order.status}`}>{SHOP_STATES[order.status]}</span></div>
      <p>{stateText(order, info.company.name)}</p>
      {order.message && <div className="shop-message"><h2>Nachricht von {info.company.name}</h2><p>{order.message}</p></div>}
      {fresh && <StatusLink />}
      <p><strong>Zeitraum:</strong> {spanText(order.starts_at, order.ends_at, ' bis ')}<br /><strong>{FULFILMENTS[order.fulfilment]}</strong><br />Gesendet am {formatDateTime(order.created_at)}</p>
      <Summary lines={order.lines} prices={order.prices_shown} delivery={order.delivery} />
      <Totals total={order.total} complete={order.complete} tax={order} delivery={openDelivery(order.delivery)} />
      {withdraw.error && <p className="shop-alert" role="alert">{shopError(withdraw.error)}</p>}
      {order.can_withdraw && (asking ? <div role="group" aria-label="Zurückziehen bestätigen">
        <p>{ordered ? 'Möchten Sie Ihre Bestellung wirklich zurückziehen?' : 'Möchten Sie Ihre Anfrage wirklich zurückziehen?'} Das lässt sich nicht rückgängig machen.</p>
        <div className="shop-buttons">
          <button type="button" className="btn btn--danger" disabled={withdraw.isPending} onClick={() => withdraw.mutate()}>{withdraw.isPending ? 'Wird zurückgezogen…' : 'Ja, zurückziehen'}</button>
          <button type="button" className="btn btn--secondary" autoFocus disabled={withdraw.isPending} onClick={() => setAsking(false)}>Nein, behalten</button>
        </div>
      </div> : <button type="button" className="btn btn--secondary" onClick={() => setAsking(true)}>{ordered ? 'Bestellung zurückziehen' : 'Anfrage zurückziehen'}</button>)}
      <p className="shop-hint">Fragen? {[info.company.phone, info.company.email].filter(Boolean).join(', ')} · <Link to="/shop">Zum Shop</Link></p>
    </article>
  )
}
