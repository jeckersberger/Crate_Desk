import { getStatusLabel } from '../../utils/statusLabels'
import './StatusBadge.scss'

// =============================================================================
// Status config: label + color for every status
// =============================================================================

const STATUS_CONFIG: Record<string, { label: string; color: string }> = {
  // Project statuses
  inquiry:      { label: 'Anfrage',       color: 'info' },
  offer_sent:   { label: 'Angebot versendet', color: 'warning' },
  in_preparation: { label: 'In Vorbereitung', color: 'orange' },
  draft:        { label: 'Entwurf',       color: 'secondary' },
  confirmed:    { label: 'Bestätigt',     color: 'success' },
  active:       { label: 'Aktiv',         color: 'cyan' },
  in_progress:  { label: 'In Bearbeitung', color: 'cyan' },
  packed:       { label: 'Gepackt',       color: 'orange' },
  completed:    { label: 'Abgeschlossen', color: 'secondary' },
  overdue:      { label: 'Überfällig',  color: 'danger' },
  cancelled:    { label: 'Storniert',     color: 'danger' },
  canceled:     { label: 'Storniert',     color: 'danger' },
  planning:     { label: 'In Planung',    color: 'info' },
  quoted:       { label: 'Angebot',       color: 'warning' },
  invoiced:     { label: 'Abgerechnet',   color: 'info' },

  // Invoice statuses
  finalized:    { label: 'Finalisiert',   color: 'info' },
  sent:         { label: 'Versendet',     color: 'info' },
  paid:         { label: 'Bezahlt',       color: 'success' },
  partial:      { label: 'Teilbezahlt',   color: 'orange' },
  partially_paid: { label: 'Teilbezahlt', color: 'orange' },

  // Equipment statuses
  available:    { label: 'Verfügbar',    color: 'success' },
  reserved:     { label: 'Reserviert',    color: 'info' },
  checked_out:  { label: 'Ausgegeben',    color: 'orange' },
  rented:       { label: 'Vermietet',     color: 'info' },
  in_use:       { label: 'In Gebrauch',   color: 'info' },
  in_maintenance: { label: 'In Wartung',  color: 'warning' },
  maintenance:  { label: 'In Wartung',    color: 'warning' },
  damaged:      { label: 'Beschädigt',  color: 'danger' },
  retired:      { label: 'Ausgemustert',  color: 'secondary' },
  lost:         { label: 'Verloren',     color: 'danger' },

  // Transport / tour
  planned:      { label: 'Geplant',       color: 'warning' },
  loading:      { label: 'Beladung',      color: 'orange' },
  in_transit:   { label: 'Unterwegs',     color: 'info' },
  delivered:    { label: 'Geliefert',     color: 'success' },

  // Crew
  busy:         { label: 'Beschäftigt',  color: 'warning' },
  on_leave:     { label: 'Urlaub',        color: 'warning' },
  sick:         { label: 'Krank',         color: 'danger' },

  // General
  open:         { label: 'Offen',         color: 'info' },
  pending:      { label: 'Ausstehend',    color: 'warning' },
  done:         { label: 'Erledigt',     color: 'success' },
  archived:     { label: 'Archiviert',    color: 'secondary' },

  // User / Invitation
  invited:      { label: 'Einladung',     color: 'info' },
  inactive:     { label: 'Deaktiviert',   color: 'secondary' },
  disabled:     { label: 'Deaktiviert',   color: 'secondary' },

  // Quote
  accepted:     { label: 'Akzeptiert',    color: 'success' },
  rejected:     { label: 'Abgelehnt',     color: 'danger' },
  expired:      { label: 'Abgelaufen',    color: 'secondary' },
}

interface StatusBadgeProps {
  status: string
  label?: string
  size?: 'sm' | 'md' | 'lg'
}

export function StatusBadge({ status, label, size = 'md' }: StatusBadgeProps) {
  const safeStatus = status || 'draft'
  const config = STATUS_CONFIG[safeStatus.toLowerCase()]

  // Determine color
  const color = config?.color || getColorFallback(safeStatus)

  // Determine display label: explicit prop > config label > translated label > raw
  const displayLabel = label || getStatusLabel(safeStatus) || config?.label || safeStatus.replace(/_/g, ' ')

  return (
    <span className={`status-badge status-badge--${color} status-badge--${size}`}>
      <span className="status-badge__dot" aria-hidden="true" />
      <span className="status-badge__label">{displayLabel}</span>
    </span>
  )
}

/** Fallback color mapping for statuses not in STATUS_CONFIG */
function getColorFallback(status: string): string {
  switch (status) {
    case 'available':
    case 'confirmed':
    case 'paid':
    case 'completed':
      return 'success'
    case 'reserved':
    case 'draft':
    case 'quoted':
    case 'partial':
      return 'warning'
    case 'in_progress':
    case 'active':
      return 'cyan'
    case 'checked_out':
    case 'rented':
    case 'sent':
    case 'planning':
    case 'invoiced':
    case 'in_use':
    case 'in_transit':
    case 'busy':
      return 'info'
    case 'maintenance':
    case 'in_maintenance':
    case 'loading':
      return 'orange'
    case 'overdue':
    case 'damaged':
    case 'sick':
    case 'lost':
      return 'danger'
    case 'retired':
    case 'cancelled':
      return 'secondary'
    default:
      return 'secondary'
  }
}
