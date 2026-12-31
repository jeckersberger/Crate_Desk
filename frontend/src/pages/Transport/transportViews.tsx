import type { ReactNode } from 'react'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { transportError } from '../../services/transport'
import type { TourStatus, VehicleStatus } from '../../types/transport'
import { tourStatusLabel, vehicleStatusLabel } from '../../utils/statusLabels'

export const TourStatusBadge = ({ status }: { status: TourStatus }) => <StatusBadge status={status} label={tourStatusLabel(status)} size="sm" />
export const VehicleStatusBadge = ({ status }: { status: VehicleStatus }) => <StatusBadge status={status} label={vehicleStatusLabel(status)} size="sm" />

export function DetailRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="detail-card__row">
      <dt className="detail-card__row-label">{label}</dt>
      <dd className="detail-card__row-value">{children}</dd>
    </div>
  )
}

export function Card({ title, actions, children }: { title: string; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="detail-card" aria-label={title}>
      <div className="detail-card__head"><h2 className="detail-card__title">{title}</h2>{actions}</div>
      <div className="detail-card__content">{children}</div>
    </section>
  )
}

/** Lade- und Fehlerzustand innerhalb einer Karte. */
export function QueryNotice({ query, loading }: { query: { isLoading: boolean; error: unknown; refetch: () => unknown }; loading: string }) {
  if (query.isLoading) return <p role="status" className="transport-hint">{loading}</p>
  if (!query.error) return null
  return (
    <p role="alert" className="transport-notice transport-notice--danger">
      {transportError(query.error)}{' '}
      <button type="button" className="btn btn--sm btn--secondary" onClick={() => void query.refetch()}>Erneut laden</button>
    </p>
  )
}
