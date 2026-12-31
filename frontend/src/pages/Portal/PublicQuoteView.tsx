import { Fragment, useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import axios from 'axios'
import { useParams } from 'react-router-dom'
import LanguageLinks from '../../components/LanguageLinks/LanguageLinks'
import { noLanguageChosen, rememberLanguage } from '../../i18n/runtime'
import { saveBlobResponse } from '../../services/download'
import { formatMoney, formatPercent, formatQuantity } from '../../services/finance'
import { publicQuotesApi } from '../../services/invoices'
import { isConflict, wireError } from '../../services/moduleWire'
import { displayCalendarDate } from '../../services/projectReads'
import type { PublicQuote, QuoteStatus } from '../../types/invoice'
import { LineDetails } from '../Invoices/LineDetails'
import { headings } from '../Invoices/lineSections'
import './PublicQuoteView.scss'

const statusLabels: Record<QuoteStatus, string> = { draft: 'Entwurf', sent: 'Offen', accepted: 'Angenommen', declined: 'Abgelehnt', expired: 'Abgelaufen', cancelled: 'Storniert' }
type Answer = 'accepted' | 'declined'

function loadError(error: unknown): string {
  if (axios.isAxiosError(error) && error.response?.status === 404) return 'Das Angebot wurde nicht gefunden oder der Link ist nicht mehr gültig.'
  if (axios.isAxiosError(error) && error.response?.status === 429) return 'Zu viele Anfragen. Bitte versuchen Sie es in einigen Minuten erneut.'
  return wireError(error)
}

function AnswerForm({ quote, token }: { quote: PublicQuote; token: string }) {
  const client = useQueryClient()
  const [message, setMessage] = useState(''), [choice, setChoice] = useState<Answer | null>(null)
  const respond = useMutation({
    mutationFn: (answer: Answer) => publicQuotesApi.respond(token, answer, message.trim()),
    onSuccess: view => client.setQueryData(['public-quote', token], view),
    // Bereits beantwortet oder abgelaufen: den gültigen Stand vom Server zeigen.
    onError: error => { if (isConflict(error)) void client.invalidateQueries({ queryKey: ['public-quote', token] }) },
  })
  return (
    <div className="portal-actions">
      {respond.error && <div className="portal-message" role="alert">{loadError(respond.error)}</div>}
      <label htmlFor="portal-message">Nachricht (freiwillig)</label>
      <textarea id="portal-message" value={message} maxLength={2000} rows={3} disabled={respond.isPending} onChange={event => setMessage(event.target.value)} />
      {choice ? (
        <div role="group" aria-label="Antwort bestätigen">
          <p>{choice === 'accepted' ? `Möchten Sie das Angebot über ${formatMoney(quote.total_gross)} verbindlich annehmen?` : 'Möchten Sie das Angebot ablehnen?'} Die Antwort kann nur einmal gegeben werden.</p>
          <div className="portal-buttons">
            <button type="button" className={`portal-btn portal-btn--${choice === 'accepted' ? 'accept' : 'decline'}`} disabled={respond.isPending} onClick={() => respond.mutate(choice)}>{respond.isPending ? 'Wird gesendet…' : choice === 'accepted' ? 'Ja, verbindlich annehmen' : 'Ja, ablehnen'}</button>
            <button type="button" className="portal-btn portal-btn--decline" disabled={respond.isPending} onClick={() => setChoice(null)}>Zurück</button>
          </div>
        </div>
      ) : (
        <div className="portal-buttons">
          <button type="button" className="portal-btn portal-btn--accept" onClick={() => setChoice('accepted')}>Angebot annehmen</button>
          <button type="button" className="portal-btn portal-btn--decline" onClick={() => setChoice('declined')}>Ablehnen</button>
        </div>
      )}
    </div>
  )
}

export default function PublicQuoteView() {
  const { token = '' } = useParams()
  const { data: quote, isPending, error, refetch } = useQuery({
    queryKey: ['public-quote', token], queryFn: () => publicQuotesApi.get(token), refetchOnWindowFocus: false,
    retry: (count, reason) => count < 2 && !(axios.isAxiosError(reason) && reason.response && reason.response.status < 500),
  })
  const download = useMutation({ mutationFn: async () => saveBlobResponse(await publicQuotesApi.pdf(token), 'Angebot.pdf') })

  // Wer hier noch keine Sprache gewählt hat, sieht die Seite in der Sprache des Angebots.
  const wanted = quote?.language
  useEffect(() => { if (wanted && noLanguageChosen() && rememberLanguage(wanted)) window.location.reload() }, [wanted])

  if (isPending) return <div className="portal-container"><div className="portal-loading" role="status">Angebot wird geladen…</div></div>
  if (error) return (
    <div className="portal-container"><div className="portal-error" role="alert"><p>{loadError(error)}</p><button type="button" className="portal-btn portal-btn--decline" onClick={() => void refetch()}>Erneut versuchen</button></div></div>
  )
  const { company } = quote
  const discounted = quote.items.some(item => item.discount_pct > 0), titles = headings(quote.items)
  return (
    <div className="portal-container">
      <main className="portal-card">
        <LanguageLinks />
        <div className="portal-header">
          <h1>Angebot {quote.quote_number}</h1>
          <span className={`portal-status portal-status--${quote.status}`}>{statusLabels[quote.status]}</span>
        </div>
        <p className="portal-company"><strong>{company.name}</strong><br />{[company.street, [company.zip, company.city].filter(Boolean).join(' '), company.phone, company.email].filter(Boolean).join(' · ')}</p>
        <div className="portal-meta">
          <div><strong>Für:</strong> {quote.customer_name}</div>
          {quote.subject && <div><strong>Betreff:</strong> {quote.subject}</div>}
          <div><strong>Datum:</strong> {displayCalendarDate(quote.quote_date)}</div>
          <div><strong>Gültig bis:</strong> {displayCalendarDate(quote.valid_until)}</div>
          <div><strong>Zahlungsziel:</strong> {quote.payment_terms_days === 0 ? 'sofort' : `${quote.payment_terms_days} Tage`}</div>
          {quote.cash_discount_pct > 0 && <div><strong>Skonto:</strong> {`${formatPercent(quote.cash_discount_pct)} bei Zahlung innerhalb von ${quote.cash_discount_days} Tagen`}</div>}
          {quote.deposit > 0 && <div><strong>Kaution:</strong> {`${formatMoney(quote.deposit)} zusätzlich zum Gesamtbetrag, nach der Rückgabe erstattet`}</div>}
        </div>
        {quote.intro_text && <p className="portal-intro">{quote.intro_text}</p>}
        <div className="portal-table-wrap">
          <table className="portal-table">
            <thead><tr><th>Beschreibung</th><th className="is-number">Menge</th><th className="is-number">Einzelpreis</th>{discounted && <th className="is-number">Rabatt</th>}<th className="is-number">Netto</th></tr></thead>
            <tbody>
              {quote.items.map((item, index) => (
                <Fragment key={index}>
                  {titles[index] && <tr className="portal-heading"><th colSpan={discounted ? 5 : 4} scope="colgroup">{titles[index]}</th></tr>}
                  <tr>
                    <td>{item.description}<LineDetails line={item} /></td><td className="is-number">{formatQuantity(item.quantity)} {item.unit}</td><td className="is-number">{formatMoney(item.unit_price)}</td>
                    {discounted && <td className="is-number">{item.discount_pct ? formatPercent(item.discount_pct) : '—'}</td>}<td className="is-number">{formatMoney(item.total_net)}</td>
                  </tr>
                </Fragment>
              ))}
            </tbody>
          </table>
        </div>
        <div className="portal-totals">
          {quote.discount_pct > 0 && <div>Gesamtrabatt: {formatPercent(quote.discount_pct)}</div>}
          <div>Netto: {formatMoney(quote.total_net)}</div>
          {quote.kleinunternehmer ? <div className="portal-note">Gemäß § 19 UStG wird keine Umsatzsteuer berechnet.</div>
            : quote.vat_groups.map(group => <div key={group.rate}>USt. {formatPercent(group.rate)}: {formatMoney(group.vat)}</div>)}
          <div className="portal-total-gross">Gesamt: {formatMoney(quote.total_gross)}</div>
        </div>
        {quote.outro_text && <p className="portal-outro">{quote.outro_text}</p>}
        {download.error && <div className="portal-message" role="alert">Das PDF konnte nicht geladen werden. {axios.isAxiosError(download.error) && download.error.response?.status === 429 ? 'Bitte in einigen Minuten erneut versuchen.' : ''}</div>}
        <button type="button" className="portal-btn portal-btn--decline" disabled={download.isPending} onClick={() => download.mutate()}>{download.isPending ? 'PDF wird geladen…' : 'Angebot als PDF herunterladen'}</button>
        {quote.can_respond ? <AnswerForm quote={quote} token={token} />
          : quote.status === 'expired' ? <div className="portal-expired" role="status">Dieses Angebot ist leider abgelaufen. Bitte wenden Sie sich an {company.name}.</div>
            : <div className="portal-responded" role="status">{quote.status === 'accepted' ? 'Vielen Dank! Dieses Angebot wurde angenommen.' : 'Dieses Angebot wurde abgelehnt.'}</div>}
      </main>
    </div>
  )
}
