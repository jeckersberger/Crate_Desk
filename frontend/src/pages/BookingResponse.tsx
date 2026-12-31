import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router-dom'
import axios from 'axios'
import { BOOKING_STATUS, bookingApi, type BookingAnswer, type BookingDetails } from '../services/crewBookings'
import { isConflict, wireError } from '../services/moduleWire'
import './BookingResponse.scss'

const answered = (status: BookingDetails['status']) => status === 'accepted' || status === 'declined' || status === 'alternative'

/** Endgültig: Ein erneuter Versuch ändert daran nichts. */
const isFinal = (error: unknown) => axios.isAxiosError(error) && (error.response?.status === 404 || error.response?.status === 410)

function Closed({ details }: { details: BookingDetails }) {
  return (
    <div className="booking-card__success">
      <h2>{answered(details.status) ? 'Antwort erfasst' : 'Anfrage nicht mehr offen'}</h2>
      <p>Status: <strong>{BOOKING_STATUS[details.status]}</strong></p>
      <p className="booking-card__success-detail">
        {answered(details.status) ? `Vielen Dank für Ihre Rückmeldung, ${details.freelancer_name}!` : 'Bei Fragen wenden Sie sich bitte direkt an Ihre Ansprechperson.'}
      </p>
    </div>
  )
}

function Request({ token, details, onChanged }: { token: string; details: BookingDetails; onChanged: () => void }) {
  const [alternative, setAlternative] = useState<string | null>(null)
  const respond = useMutation({
    mutationFn: (status: BookingAnswer) => bookingApi.respond(token, { status, message: status === 'alternative' ? (alternative ?? '').trim() : '' }),
    onSuccess: onChanged,
    // Bereits beantwortet, zurückgezogen oder abgelaufen: den tatsächlichen Stand zeigen.
    onError: error => { if (isConflict(error) || isFinal(error)) onChanged() },
  })
  const rows = [['Projekt', details.project_name], ['Zeitraum', details.project_dates], ['Rolle', details.role], ['Ort', details.location]].filter(([, value]) => value)
  return (
    <>
      {respond.error && <div className="booking-card__error" role="alert">{wireError(respond.error)}</div>}
      <div className="booking-card__greeting">Hallo {details.freelancer_name},</div>
      <p className="booking-card__intro">Sie haben eine Buchungsanfrage für folgendes Projekt erhalten:</p>
      <div className="booking-card__details">
        {rows.map(([label, value]) => (
          <div key={label} className="booking-card__detail-row">
            <span className="booking-card__detail-label">{label}</span>
            <span className="booking-card__detail-value">{value}</span>
          </div>
        ))}
      </div>
      {details.message && (
        <div className="booking-card__message"><span className="booking-card__message-label">Nachricht:</span><p>{details.message}</p></div>
      )}
      {alternative !== null ? (
        <div className="booking-card__alternative">
          <label className="booking-card__alt-label" htmlFor="alt-message">Ihr Alternativvorschlag:</label>
          <textarea id="alt-message" className="booking-card__alt-textarea" rows={4} maxLength={2000} value={alternative} onChange={event => setAlternative(event.target.value)}
            placeholder="Zum Beispiel ein anderer Zeitraum oder eine Vertretung" />
          <div className="booking-card__alt-actions">
            <button type="button" className="booking-btn booking-btn--cancel" onClick={() => setAlternative(null)} disabled={respond.isPending}>Abbrechen</button>
            <button type="button" className="booking-btn booking-btn--alternative" onClick={() => respond.mutate('alternative')} disabled={respond.isPending || !alternative.trim()}>
              {respond.isPending ? 'Wird gesendet…' : 'Vorschlag senden'}
            </button>
          </div>
        </div>
      ) : (
        <div className="booking-card__actions">
          <button type="button" className="booking-btn booking-btn--accept" onClick={() => respond.mutate('accepted')} disabled={respond.isPending}>Zusagen</button>
          <button type="button" className="booking-btn booking-btn--decline" onClick={() => respond.mutate('declined')} disabled={respond.isPending}>Absagen</button>
          <button type="button" className="booking-btn booking-btn--alt-toggle" onClick={() => setAlternative('')} disabled={respond.isPending}>Alternative vorschlagen</button>
        </div>
      )}
    </>
  )
}

function BookingResponse() {
  const { token = '' } = useParams<{ token: string }>()
  const query = useQuery({
    queryKey: ['booking', token], queryFn: () => bookingApi.getDetails(token), staleTime: 0, retry: (count, error) => count < 1 && !isFinal(error),
  })
  return (
    <div className="booking-page">
      <div className="booking-card">
        <div className="booking-card__header">
          <h1 className="booking-card__title">CrateDesk</h1>
          <p className="booking-card__subtitle">Buchungsanfrage</p>
        </div>
        <div className="booking-card__body">
          {query.error ? (
            <>
              <div className="booking-card__error" role="alert">{wireError(query.error)}</div>
              {!isFinal(query.error) && <button type="button" className="booking-btn booking-btn--cancel" disabled={query.isFetching} onClick={() => { void query.refetch() }}>Erneut laden</button>}
            </>
          ) : !query.data ? <div className="booking-card__loading" role="status">Wird geladen…</div>
            : query.data.status === 'pending' ? <Request token={token} details={query.data} onChanged={() => { void query.refetch() }} /> : <Closed details={query.data} />}
        </div>
      </div>
      <div className="booking-version">CrateDesk</div>
    </div>
  )
}

export default BookingResponse
