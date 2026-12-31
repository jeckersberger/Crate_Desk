import { Link } from 'react-router-dom'
import { usePermissions } from '../../services/roles'
import { useAuthStore } from '../../stores/authStore'
import type { Tour } from '../../types/transport'
import { useDrivers } from './useTransport'

interface DriverAccountNoticeProps { tour: Tour; canManage: boolean; busy: boolean; onSave: () => void }

/** Vergleicht das Konto an der Tour mit der aktuellen Zuordnung in der Crew und sagt, was zu tun ist. */
export function DriverAccountNotice({ tour, canManage, busy, onSave }: DriverAccountNoticeProps) {
  const { admin } = usePermissions()
  const userId = useAuthStore(state => state.user?.id)
  const driver = useDrivers().data?.find(entry => entry.id === tour.driver_id)
  if (!driver || tour.status === 'completed' || tour.status === 'cancelled') return null
  const changed = driver.user_id !== tour.driver_user_id

  if (!canManage) {
    return changed && driver.user_id === userId
      ? <p role="status" className="transport-notice">Diese Tour ist Ihrem Benutzerkonto noch nicht zugeordnet. Bitte die Disposition, die Tour einmal neu zu speichern.</p>
      : null
  }
  if (!changed) {
    return driver.user_id ? null : (
      <p className="transport-hint">
        {driver.name} hat kein Benutzerkonto und kann die Tour nicht selbst bedienen.{' '}
        {admin && <Link to={`/crew/${driver.id}`}>Konto verknüpfen</Link>}
      </p>
    )
  }
  if (tour.status !== 'planned' && tour.status !== 'loading') {
    return (
      <p role="status" className="transport-notice">
        Das Benutzerkonto von {driver.name} wurde nach der Abfahrt geändert. Für diese Tour gilt die Zuordnung vom letzten Speichern;
        Status, Kilometer und Liefernachweis kann auch die Disposition erfassen.
      </p>
    )
  }
  return (
    <div role="status" className="transport-notice">
      <p className="transport-text">Das Benutzerkonto von {driver.name} wurde in der Crew geändert. Die neue Zuordnung gilt erst, wenn die Tour neu gespeichert wird.</p>
      <button type="button" className="btn btn--sm btn--secondary" disabled={busy} onClick={onSave}>Tour neu speichern</button>
    </div>
  )
}
