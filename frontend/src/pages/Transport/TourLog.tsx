import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { TextArea } from '../../components/Form/TextArea'
import { transportApi } from '../../services/transport'
import type { Tour, TourEvent } from '../../types/transport'
import { tourStatusLabel } from '../../utils/statusLabels'
import { formatDateTime } from './transportFormat'
import { Card, QueryNotice } from './transportViews'
import { useTransportMutation } from './useTransport'

function title(event: TourEvent): string {
  switch (event.kind) {
    case 'created': return 'Tour angelegt'
    case 'mileage': return 'Kilometerstände korrigiert'
    case 'note': return 'Notiz'
    case 'proof': return 'Liefernachweis erfasst'
    case 'status': return `${tourStatusLabel(event.from_status)} → ${tourStatusLabel(event.to_status)}`
  }
}

export function TourLog({ tour, canRun }: { tour: Tour; canRun: boolean }) {
  const [note, setNote] = useState('')
  const events = useQuery({ queryKey: ['transport', 'events', tour.id], queryFn: () => transportApi.listEvents(tour.id) })
  const add = useTransportMutation(() => transportApi.addNote(tour.id, note), 'Notiz gespeichert', () => setNote(''))
  return (
    <Card title="Fahrtprotokoll">
      <QueryNotice query={events} loading="Protokoll wird geladen…" />
      {events.data && !events.data.length && <p className="transport-hint">Es gibt noch keine Einträge.</p>}
      {!!events.data?.length && (
        <ol className="tour-log" aria-label="Protokolleinträge">
          {events.data.map(event => (
            <li key={event.id} className="log-entry">
              <strong>{title(event)}</strong>
              <div className="transport-hint">{formatDateTime(event.created_at)}{event.actor_email && ` · ${event.actor_email}`}</div>
              {event.note && <div className="transport-text">{event.note}</div>}
            </li>
          ))}
        </ol>
      )}
      {canRun && (
        <form aria-label="Notiz erfassen" onSubmit={event => { event.preventDefault(); if (note.trim()) add.mutate() }}>
          <TextArea id="tour-note" label="Neue Notiz" maxLength={2000} rows={2} value={note} onChange={event => setNote(event.target.value)} />
          <button type="submit" className="btn btn--secondary" disabled={add.isPending || !note.trim()}>Notiz speichern</button>
        </form>
      )}
    </Card>
  )
}
