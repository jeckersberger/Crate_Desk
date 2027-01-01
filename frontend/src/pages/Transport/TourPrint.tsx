import { createPortal } from 'react-dom'
import { useQuery } from '@tanstack/react-query'
import { transportApi } from '../../services/transport'
import { TOUR_TYPE_LABELS, type Tour } from '../../types/transport'
import { tourStatusLabel } from '../../utils/statusLabels'
import { formatDateTime, formatKg, formatKm, formatM3 } from './transportFormat'
import { ProofData, useProof } from './TourProof'
import { useTourNames } from './useTransport'
import './TourPrint.scss'

/** Knopf und Druckseite der Tour. Gedruckt wird erst, wenn alle Angaben geladen sind. */
export function TourPrint({ tour }: { tour: Tour }) {
  const names = useTourNames([tour])
  const items = useQuery({ queryKey: ['transport', 'items', tour.id], queryFn: () => transportApi.listItems(tour.id) })
  const proof = useProof(tour)
  const ready = !names.isLoading && !!items.data && (!tour.has_delivery_proof || !!proof.data)
  const facts: [string, string][] = [
    ['Projekt', tour.project_id ? names.project(tour) : 'Ohne Projekt'], ['Status', tourStatusLabel(tour.status)],
    ['Fahrzeug', tour.vehicle_id ? names.vehicle(tour) : 'Noch offen'], ['Fahrer', tour.driver_id ? names.driver(tour) : 'Noch offen'],
    ['Abfahrt', formatDateTime(tour.departure_at)], ['Ankunft', formatDateTime(tour.arrival_at)],
    ['Abholadresse', tour.pickup_address || 'Nicht angegeben'], ['Lieferadresse', tour.delivery_address || 'Nicht angegeben'],
    ['Kilometerstand', `${formatKm(tour.km_start)} bis ${formatKm(tour.km_end)}`],
  ]
  return (
    <>
      <button type="button" className="btn btn--sm btn--secondary" disabled={!ready} onClick={() => window.print()}>Drucken</button>
      {ready && createPortal(
        <div className="tour-print">
          <h1>{TOUR_TYPE_LABELS[tour.type]} am {formatDateTime(tour.departure_at)}</h1>
          <table className="tour-print__facts"><tbody>{facts.map(([label, value]) => <tr key={label}><th scope="row">{label}</th><td>{value}</td></tr>)}</tbody></table>
          <h2>Ladung</h2>
          {items.data?.length ? (
            <table>
              <thead><tr><th>Menge</th><th>Gerät</th><th>Gewicht je Stück</th><th>Volumen je Stück</th></tr></thead>
              <tbody>{items.data.map(item => <tr key={item.id}><td>{item.quantity}</td><td>{item.equipment_name || 'Gerät ohne Namen'}</td><td>{formatKg(item.weight_kg)}</td><td>{formatM3(item.volume_m3)}</td></tr>)}</tbody>
            </table>
          ) : <p>Es ist keine Ladung erfasst.</p>}
          <section>
            <h2>Liefernachweis</h2>
            {proof.data
              ? <><ProofData proof={proof.data} /><p className="tour-print__hash">Prüfsumme der Unterschrift (SHA-256): {proof.data.signature_sha256}</p></>
              : <p>Es ist kein Liefernachweis erfasst.</p>}
          </section>
        </div>, document.body)}
    </>
  )
}
